package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
)

type sample struct {
	totalMs float64
	dbMs    float64
	queries int64
}

type opSummary struct {
	name    string
	p50     float64
	p95     float64
	max     float64
	dbP50   float64
	appP50  float64
	queries int64
}

func computeStats(samples []sample) opSummary {
	if len(samples) == 0 {
		return opSummary{}
	}

	totals := make([]float64, len(samples))
	dbs := make([]float64, len(samples))
	apps := make([]float64, len(samples))
	queries := make([]int64, len(samples))

	for i, s := range samples {
		totals[i] = s.totalMs
		dbs[i] = s.dbMs
		app := s.totalMs - s.dbMs
		if app < 0 {
			app = 0
		}
		apps[i] = app
		queries[i] = s.queries
	}

	sort.Float64s(totals)
	sort.Float64s(dbs)
	sort.Float64s(apps)
	sort.Slice(queries, func(i, j int) bool { return queries[i] < queries[j] })

	return opSummary{
		p50:     percentileFloat(totals, 0.50),
		p95:     percentileFloat(totals, 0.95),
		max:     totals[len(totals)-1],
		dbP50:   percentileFloat(dbs, 0.50),
		appP50:  percentileFloat(apps, 0.50),
		queries: percentileInt64(queries, 0.50),
	}
}

func percentileFloat(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := percentileIndex(len(sorted), p)
	return sorted[idx]
}

func percentileInt64(sorted []int64, p float64) int64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := percentileIndex(len(sorted), p)
	return sorted[idx]
}

func percentileIndex(n int, p float64) int {
	if p <= 0 {
		return 0
	}
	if p >= 1 {
		return n - 1
	}
	idx := int(math.Ceil(p*float64(n))) - 1
	if idx < 0 {
		return 0
	}
	if idx >= n {
		return n - 1
	}
	return idx
}

func main() {
	baseURL := flag.String("base-url", "http://127.0.0.1:8080", "base URL of the running server")
	user := flag.String("user", "demo_agent@matvey.local", "Basic Auth email")
	pass := flag.String("pass", "demo123", "Basic Auth password")
	warmup := flag.Int("warmup", 5, "warmup iterations per operation")
	runs := flag.Int("runs", 30, "measured iterations per operation")
	flag.Parse()

	trimmedURL := strings.TrimRight(*baseURL, "/")
	if trimmedURL == "" || *warmup < 0 || *runs < 1 {
		log.Fatal("invalid flags: base-url must be non-empty, warmup >= 0, runs >= 1")
	}

	client := &http.Client{Timeout: 30 * time.Second}

	inProgressID, err := discoverInProgressTicket(client, trimmedURL, *user, *pass)
	if err != nil {
		log.Fatalf("discover in_progress ticket: %v", err)
	}

	summaries := make([]opSummary, 0, 9)

	// 6 read operations first.
	readOps := []struct {
		name string
		path string
	}{
		{"GET /api/me", "/api/me"},
		{"GET /api/categories", "/api/categories"},
		{"GET /api/tickets (list)", "/api/tickets?page=1&size=20"},
		{"GET /api/tickets (filtered)", "/api/tickets?page=1&size=20&status=in_progress&category_id=1"},
		{"GET /api/tickets/{id}", fmt.Sprintf("/api/tickets/%d", inProgressID)},
		{"GET /api/summary", "/api/summary"},
	}

	for _, op := range readOps {
		s, err := runOp(op.name, *warmup, *runs, func(_ int) (sample, error) {
			sm, _, err := sendRequest(client, http.MethodGet, trimmedURL+op.path, *user, *pass, nil)
			return sm, err
		})
		if err != nil {
			log.Fatalf("%s failed: %v", op.name, err)
		}
		summaries = append(summaries, s)
	}

	// 3 write operations next.
	totalWriteIters := *warmup + *runs
	createdIDs := make([]int64, 0, totalWriteIters)

	createPayload := []byte(`{"title":"Bench ticket","description":"Benchmark payload","category_id":1}`)
	sCreate, err := runOp("POST /api/tickets", *warmup, *runs, func(_ int) (sample, error) {
		sm, body, err := sendRequest(client, http.MethodPost, trimmedURL+"/api/tickets", *user, *pass, createPayload)
		if err != nil {
			return sample{}, err
		}
		var created struct {
			ID int64 `json:"id"`
		}
		if err := json.Unmarshal(body, &created); err != nil || created.ID <= 0 {
			return sample{}, fmt.Errorf("unexpected create ticket response: %s", string(body))
		}
		createdIDs = append(createdIDs, created.ID)
		return sm, nil
	})
	if err != nil {
		log.Fatalf("POST /api/tickets failed: %v", err)
	}
	summaries = append(summaries, sCreate)

	commentPayload := []byte(`{"body":"Benchmark comment"}`)
	commentPath := fmt.Sprintf("/api/tickets/%d/comments", inProgressID)
	sComment, err := runOp("POST /api/tickets/{id}/comments", *warmup, *runs, func(_ int) (sample, error) {
		sm, _, err := sendRequest(client, http.MethodPost, trimmedURL+commentPath, *user, *pass, commentPayload)
		return sm, err
	})
	if err != nil {
		log.Fatalf("POST /api/tickets/{id}/comments failed: %v", err)
	}
	summaries = append(summaries, sComment)

	patchPayload := []byte(`{"status":"in_progress"}`)
	sPatch, err := runOp("PATCH /api/tickets/{id}/status", *warmup, *runs, func(iter int) (sample, error) {
		path := fmt.Sprintf("/api/tickets/%d/status", createdIDs[iter])
		sm, _, err := sendRequest(client, http.MethodPatch, trimmedURL+path, *user, *pass, patchPayload)
		return sm, err
	})
	if err != nil {
		log.Fatalf("PATCH /api/tickets/{id}/status failed: %v", err)
	}
	summaries = append(summaries, sPatch)

	printReport(summaries, totalWriteIters, totalWriteIters)
}

func discoverInProgressTicket(client *http.Client, baseURL, user, pass string) (int64, error) {
	_, body, err := sendRequest(client, http.MethodGet, baseURL+"/api/tickets?page=1&size=1&status=in_progress", user, pass, nil)
	if err != nil {
		return 0, err
	}
	var listResp struct {
		Items []struct {
			ID int64 `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(body, &listResp); err != nil {
		return 0, fmt.Errorf("decode ticket list: %w", err)
	}
	if len(listResp.Items) == 0 || listResp.Items[0].ID <= 0 {
		return 0, fmt.Errorf("no in_progress tickets found")
	}
	return listResp.Items[0].ID, nil
}

func runOp(name string, warmup, runs int, fn func(iter int) (sample, error)) (opSummary, error) {
	total := warmup + runs
	samples := make([]sample, 0, runs)
	for i := 0; i < total; i++ {
		sm, err := fn(i)
		if err != nil {
			return opSummary{}, err
		}
		if i >= warmup {
			samples = append(samples, sm)
		}
	}
	summary := computeStats(samples)
	summary.name = name
	return summary, nil
}

func sendRequest(
	client *http.Client,
	method string,
	url string,
	user string,
	pass string,
	payload []byte,
) (sample, []byte, error) {
	var bodyReader io.Reader
	if payload != nil {
		bodyReader = bytes.NewReader(payload)
	}
	req, err := http.NewRequest(method, url, bodyReader)
	if err != nil {
		return sample{}, nil, err
	}
	req.SetBasicAuth(user, pass)
	req.Header.Set("X-Bench-Metrics", "1")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	start := time.Now()
	resp, err := client.Do(req)
	if err != nil {
		return sample{}, nil, err
	}
	respBody, readErr := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	elapsedMs := float64(time.Since(start).Nanoseconds()) / float64(time.Millisecond)

	if readErr != nil {
		return sample{}, nil, readErr
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return sample{}, nil, fmt.Errorf("%s %s returned HTTP %d: %s", method, url, resp.StatusCode, string(respBody))
	}

	dbTimeHeader := resp.Header.Get("X-DB-Time-Ms")
	dbQueriesHeader := resp.Header.Get("X-DB-Queries")
	dbMs, err := strconv.ParseFloat(dbTimeHeader, 64)
	if err != nil {
		return sample{}, nil, fmt.Errorf("invalid X-DB-Time-Ms header %q: %w", dbTimeHeader, err)
	}
	queries, err := strconv.ParseInt(dbQueriesHeader, 10, 64)
	if err != nil {
		return sample{}, nil, fmt.Errorf("invalid X-DB-Queries header %q: %w", dbQueriesHeader, err)
	}

	return sample{
		totalMs: elapsedMs,
		dbMs:    dbMs,
		queries: queries,
	}, respBody, nil
}

func printReport(summaries []opSummary, addedTickets, addedComments int) {
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "Операция\tp50\tp95\tmax\tБД p50\tКод p50\tЗапросов")
	for _, s := range summaries {
		_, _ = fmt.Fprintf(
			w,
			"%s\t%.3f мс\t%.3f мс\t%.3f мс\t%.3f мс\t%.3f мс\t%d\n",
			s.name, s.p50, s.p95, s.max, s.dbP50, s.appP50, s.queries,
		)
	}
	_ = w.Flush()
	fmt.Printf("Добавлено строк: tickets=%d, comments=%d\n", addedTickets, addedComments)
}
