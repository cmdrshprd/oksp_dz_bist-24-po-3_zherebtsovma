package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"matvey_zherebtsov/internal/auth"
	"matvey_zherebtsov/internal/domain"
	"matvey_zherebtsov/internal/metrics"
	"matvey_zherebtsov/internal/repo"
)

type memStore struct {
	mu           sync.Mutex
	users        map[string]domain.User
	usersByID    map[int64]domain.User
	categories   []domain.Category
	tickets      map[int64]domain.Ticket
	comments     map[int64][]domain.Comment
	nextTicketID int64
	nextComment  int64
}

func newSeededMemStore(baseTime time.Time) *memStore {
	agent := domain.User{
		ID:           1,
		Email:        "demo_agent@matvey.local",
		PasswordHash: auth.HashPassword("demo123", "salt-agent"),
		FullName:     "Demo Agent",
		Role:         domain.RoleAgent,
		CreatedAt:    baseTime.Add(-48 * time.Hour),
	}
	client := domain.User{
		ID:           2,
		Email:        "demo_client@matvey.local",
		PasswordHash: auth.HashPassword("demo123", "salt-client"),
		FullName:     "Demo Client",
		Role:         domain.RoleClient,
		CreatedAt:    baseTime.Add(-48 * time.Hour),
	}

	categories := []domain.Category{
		{ID: 1, Name: "Access", SLAMinutes: 60},
		{ID: 2, Name: "Billing", SLAMinutes: 120},
	}

	closedAt := baseTime.Add(-1 * time.Hour)
	tickets := map[int64]domain.Ticket{
		1: {
			ID:          1,
			Title:       "VPN issue",
			Description: "Cannot connect to VPN",
			Status:      domain.StatusNew,
			CategoryID:  1,
			AuthorID:    client.ID,
			CreatedAt:   baseTime.Add(-30 * time.Minute),
			UpdatedAt:   baseTime.Add(-30 * time.Minute),
		},
		2: {
			ID:          2,
			Title:       "Slow workstation",
			Description: "High CPU usage",
			Status:      domain.StatusInProgress,
			CategoryID:  1,
			AuthorID:    client.ID,
			CreatedAt:   baseTime.Add(-90 * time.Minute),
			UpdatedAt:   baseTime.Add(-60 * time.Minute),
		},
		3: {
			ID:          3,
			Title:       "Invoice question",
			Description: "Need copy of invoice",
			Status:      domain.StatusClosed,
			CategoryID:  2,
			AuthorID:    client.ID,
			CreatedAt:   baseTime.Add(-180 * time.Minute),
			UpdatedAt:   closedAt,
			ClosedAt:    &closedAt,
		},
	}

	comments := map[int64][]domain.Comment{
		2: {
			{
				ID:         1,
				TicketID:   2,
				AuthorID:   client.ID,
				AuthorName: client.FullName,
				AuthorRole: client.Role,
				Body:       "Still slow",
				CreatedAt:  baseTime.Add(-80 * time.Minute),
			},
			{
				ID:         2,
				TicketID:   2,
				AuthorID:   agent.ID,
				AuthorName: agent.FullName,
				AuthorRole: agent.Role,
				Body:       "Investigating",
				CreatedAt:  baseTime.Add(-20 * time.Minute),
			},
		},
		3: {
			{
				ID:         3,
				TicketID:   3,
				AuthorID:   agent.ID,
				AuthorName: agent.FullName,
				AuthorRole: agent.Role,
				Body:       "Sent invoice",
				CreatedAt:  baseTime.Add(-150 * time.Minute),
			},
		},
	}

	return &memStore{
		users: map[string]domain.User{
			agent.Email:  agent,
			client.Email: client,
		},
		usersByID: map[int64]domain.User{
			agent.ID:  agent,
			client.ID: client,
		},
		categories:   categories,
		tickets:      tickets,
		comments:     comments,
		nextTicketID: 4,
		nextComment:  4,
	}
}

func recordMemQuery(ctx context.Context) {
	if stats := metrics.StatsFromContext(ctx); stats != nil {
		stats.Count.Add(1)
		stats.DurationNs.Add(int64(250 * time.Microsecond))
	}
}

func (m *memStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	u, ok := m.users[email]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return u, nil
}

func (m *memStore) ListCategories(ctx context.Context) ([]domain.Category, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	out := make([]domain.Category, len(m.categories))
	copy(out, m.categories)
	return out, nil
}

func (m *memStore) CategoryExists(ctx context.Context, id int64) (bool, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	for _, c := range m.categories {
		if c.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func (m *memStore) ListTickets(ctx context.Context, filter repo.TicketFilter) ([]domain.TicketListItem, int, error) {
	recordMemQuery(ctx)
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	catNames := make(map[int64]string, len(m.categories))
	for _, c := range m.categories {
		catNames[c.ID] = c.Name
	}

	matched := make([]domain.TicketListItem, 0)
	for _, t := range m.tickets {
		if filter.Status != nil && t.Status != *filter.Status {
			continue
		}
		if filter.CategoryID != nil && t.CategoryID != *filter.CategoryID {
			continue
		}
		matched = append(matched, domain.TicketListItem{
			ID:           t.ID,
			Title:        t.Title,
			Status:       t.Status,
			CategoryID:   t.CategoryID,
			CategoryName: catNames[t.CategoryID],
			AuthorID:     t.AuthorID,
			CreatedAt:    t.CreatedAt,
			UpdatedAt:    t.UpdatedAt,
			ClosedAt:     t.ClosedAt,
		})
	}

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].CreatedAt.Equal(matched[j].CreatedAt) {
			return matched[i].CreatedAt.After(matched[j].CreatedAt)
		}
		return matched[i].ID > matched[j].ID
	})

	total := len(matched)
	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.Size
	if size < 1 {
		size = 20
	}
	offset := (page - 1) * size
	if offset >= total {
		return []domain.TicketListItem{}, total, nil
	}
	end := offset + size
	if end > total {
		end = total
	}
	return matched[offset:end], total, nil
}

func (m *memStore) CreateTicket(ctx context.Context, title, description string, categoryID, authorID int64, now time.Time) (domain.Ticket, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	t := domain.Ticket{
		ID:          m.nextTicketID,
		Title:       title,
		Description: description,
		Status:      domain.StatusNew,
		CategoryID:  categoryID,
		AuthorID:    authorID,
		CreatedAt:   now,
		UpdatedAt:   now,
		ClosedAt:    nil,
	}
	m.nextTicketID++
	m.tickets[t.ID] = t
	return t, nil
}

func (m *memStore) GetTicketCardData(ctx context.Context, ticketID int64) (repo.TicketCardData, error) {
	recordMemQuery(ctx)
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	t, ok := m.tickets[ticketID]
	if !ok {
		return repo.TicketCardData{}, domain.ErrNotFound
	}

	var cat domain.Category
	for _, c := range m.categories {
		if c.ID == t.CategoryID {
			cat = c
			break
		}
	}

	u := m.usersByID[t.AuthorID]
	comments := make([]domain.Comment, len(m.comments[ticketID]))
	copy(comments, m.comments[ticketID])

	return repo.TicketCardData{
		Ticket: t,
		Category: cat,
		Author: domain.TicketAuthor{
			ID:       u.ID,
			FullName: u.FullName,
			Role:     u.Role,
		},
		Comments: comments,
	}, nil
}

func (m *memStore) UpdateTicketStatus(ctx context.Context, ticketID int64, toStatus domain.TicketStatus, now time.Time) (domain.Ticket, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Ticket{}, domain.ErrNotFound
	}
	if err := domain.ValidateStatusTransition(t.Status, toStatus); err != nil {
		return domain.Ticket{}, err
	}
	t.Status = toStatus
	t.UpdatedAt = now
	if toStatus == domain.StatusClosed {
		closed := now
		t.ClosedAt = &closed
	}
	m.tickets[ticketID] = t
	return t, nil
}

func (m *memStore) CreateComment(ctx context.Context, ticketID, authorID int64, body string, now time.Time) (domain.Comment, error) {
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	t, ok := m.tickets[ticketID]
	if !ok {
		return domain.Comment{}, domain.ErrNotFound
	}
	if err := domain.CanAddComment(t.Status); err != nil {
		return domain.Comment{}, err
	}

	u := m.usersByID[authorID]
	cm := domain.Comment{
		ID:         m.nextComment,
		TicketID:   ticketID,
		AuthorID:   authorID,
		AuthorName: u.FullName,
		AuthorRole: u.Role,
		Body:       body,
		CreatedAt:  now,
	}
	m.nextComment++
	m.comments[ticketID] = append(m.comments[ticketID], cm)
	return cm, nil
}

func (m *memStore) LoadSummaryData(ctx context.Context) (repo.SummaryData, error) {
	recordMemQuery(ctx)
	recordMemQuery(ctx)
	recordMemQuery(ctx)
	m.mu.Lock()
	defer m.mu.Unlock()

	cats := make([]domain.Category, len(m.categories))
	copy(cats, m.categories)

	tickets := make([]domain.SummaryTicketInput, 0, len(m.tickets))
	for _, t := range m.tickets {
		firstAgentAt := domain.FindFirstAgentCommentTime(m.comments[t.ID])
		tickets = append(tickets, domain.SummaryTicketInput{
			CategoryID:          t.CategoryID,
			Status:              t.Status,
			CreatedAt:           t.CreatedAt,
			FirstAgentCommentAt: firstAgentAt,
		})
	}
	return repo.SummaryData{
		Categories: cats,
		Tickets:    tickets,
	}, nil
}

func (m *memStore) ApplySchema(_ context.Context, _ string) error {
	return nil
}

func newTestServer() (http.Handler, *memStore, time.Time) {
	fixedNow := time.Date(2026, 12, 22, 21, 0, 0, 0, time.UTC)
	store := newSeededMemStore(fixedNow)
	handler := NewHandler(store, func() time.Time { return fixedNow })
	return handler, store, fixedNow
}

func doRequest(h http.Handler, method, target, email, pass string, body any, extraHeaders map[string]string) *httptest.ResponseRecorder {
	var reqBody *bytes.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reqBody = bytes.NewReader([]byte(v))
		default:
			b, _ := json.Marshal(v)
			reqBody = bytes.NewReader(b)
		}
	} else {
		reqBody = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, target, reqBody)
	if email != "" || pass != "" {
		req.SetBasicAuth(email, pass)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range extraHeaders {
		req.Header.Set(k, v)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func assertAPIHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "application/json; charset=utf-8" {
		t.Fatalf("expected Content-Type application/json; charset=utf-8, got %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("expected Cache-Control no-store, got %q", got)
	}
}

func TestAuth_UnauthorizedResponses(t *testing.T) {
	h, _, _ := newTestServer()

	cases := []struct {
		name  string
		email string
		pass  string
	}{
		{name: "missing_auth", email: "", pass: ""},
		{name: "wrong_password", email: "demo_agent@matvey.local", pass: "wrong"},
		{name: "unknown_user", email: "nobody@matvey.local", pass: "demo123"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(h, http.MethodGet, "/api/me", tc.email, tc.pass, nil, nil)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("expected 401, got %d (%s)", rec.Code, rec.Body.String())
			}
			assertAPIHeaders(t, rec)
			if got := rec.Header().Get("WWW-Authenticate"); got != "" {
				t.Fatalf("expected no WWW-Authenticate header, got %q", got)
			}
			var payload map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
				t.Fatalf("invalid json error body: %v", err)
			}
			if payload["error"] == "" {
				t.Fatal("expected non-empty error field")
			}
		})
	}
}

func TestMe_And_Categories(t *testing.T) {
	h, _, _ := newTestServer()

	rec := doRequest(h, http.MethodGet, "/api/me", "demo_agent@matvey.local", "demo123", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	assertAPIHeaders(t, rec)
	raw := rec.Body.String()
	if strings.Contains(raw, "password_hash") {
		t.Fatalf("password_hash leaked in /api/me response: %s", raw)
	}
	var user domain.User
	if err := json.Unmarshal(rec.Body.Bytes(), &user); err != nil {
		t.Fatalf("unmarshal user: %v", err)
	}
	if user.Email != "demo_agent@matvey.local" || user.Role != domain.RoleAgent {
		t.Fatalf("unexpected user: %+v", user)
	}

	for _, creds := range [][2]string{
		{"demo_agent@matvey.local", "demo123"},
		{"demo_client@matvey.local", "demo123"},
	} {
		catRec := doRequest(h, http.MethodGet, "/api/categories", creds[0], creds[1], nil, nil)
		if catRec.Code != http.StatusOK {
			t.Fatalf("expected 200 for %s, got %d", creds[0], catRec.Code)
		}
		assertAPIHeaders(t, catRec)
		var catResp struct {
			Items []domain.Category `json:"items"`
		}
		if err := json.Unmarshal(catRec.Body.Bytes(), &catResp); err != nil {
			t.Fatalf("unmarshal categories: %v", err)
		}
		if len(catResp.Items) != 2 {
			t.Fatalf("expected 2 categories, got %d", len(catResp.Items))
		}
	}
}

func TestTicketsList_FiltersPaginationAndValidation(t *testing.T) {
	h, _, _ := newTestServer()

	rec := doRequest(h, http.MethodGet, "/api/tickets?page=1&size=20&status=new&category_id=1", "demo_client@matvey.local", "demo123", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	assertAPIHeaders(t, rec)

	var listResp struct {
		Items []domain.TicketListItem `json:"items"`
		Total int                     `json:"total"`
		Page  int                     `json:"page"`
		Size  int                     `json:"size"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil {
		t.Fatalf("unmarshal list: %v", err)
	}
	if listResp.Total != 1 || len(listResp.Items) != 1 || listResp.Page != 1 || listResp.Size != 20 {
		t.Fatalf("unexpected list response: %+v", listResp)
	}

	emptyRec := doRequest(h, http.MethodGet, "/api/tickets?category_id=999", "demo_client@matvey.local", "demo123", nil, nil)
	if emptyRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for empty category, got %d", emptyRec.Code)
	}
	if !strings.Contains(emptyRec.Body.String(), `"items":[]`) {
		t.Fatalf("expected raw JSON to contain \"items\":[], got %s", emptyRec.Body.String())
	}

	badQueries := []string{
		"/api/tickets?page=0",
		"/api/tickets?size=101",
		"/api/tickets?size=0",
		"/api/tickets?status=bad",
		"/api/tickets?category_id=abc",
		"/api/tickets?category_id=0",
	}
	for _, q := range badQueries {
		badRec := doRequest(h, http.MethodGet, q, "demo_client@matvey.local", "demo123", nil, nil)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for %s, got %d (%s)", q, badRec.Code, badRec.Body.String())
		}
		assertAPIHeaders(t, badRec)
	}
}

func TestCreateTicket_SuccessAndErrors(t *testing.T) {
	h, _, _ := newTestServer()

	rec := doRequest(h, http.MethodPost, "/api/tickets", "demo_client@matvey.local", "demo123", map[string]any{
		"title":       "Printer broken",
		"description": "Paper jam on floor 2",
		"category_id": 1,
	}, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d (%s)", rec.Code, rec.Body.String())
	}
	assertAPIHeaders(t, rec)
	if !strings.Contains(rec.Body.String(), `"closed_at":null`) {
		t.Fatalf("expected closed_at:null in response: %s", rec.Body.String())
	}
	var created domain.Ticket
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("unmarshal created ticket: %v", err)
	}
	if created.Status != domain.StatusNew || created.ClosedAt != nil || created.ID <= 0 {
		t.Fatalf("unexpected created ticket: %+v", created)
	}

	invalidPayloads := []any{
		`{"title":`,
		map[string]any{"title": "   ", "description": "Valid", "category_id": 1},
		map[string]any{"title": "Valid", "description": "\t\n ", "category_id": 1},
		map[string]any{"title": "Valid", "description": "Valid", "category_id": 0},
	}
	for _, p := range invalidPayloads {
		badRec := doRequest(h, http.MethodPost, "/api/tickets", "demo_client@matvey.local", "demo123", p, nil)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422, got %d (%s)", badRec.Code, badRec.Body.String())
		}
		assertAPIHeaders(t, badRec)
	}

	notFoundRec := doRequest(h, http.MethodPost, "/api/tickets", "demo_client@matvey.local", "demo123", map[string]any{
		"title":       "Valid",
		"description": "Valid",
		"category_id": 999,
	}, nil)
	if notFoundRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for unknown category_id, got %d (%s)", notFoundRec.Code, notFoundRec.Body.String())
	}
	assertAPIHeaders(t, notFoundRec)
}

func TestGetTicketCard_SuccessReactionAndErrors(t *testing.T) {
	h, _, _ := newTestServer()

	// Ticket 2: created -90m, first agent comment -20m -> delta 70m > SLA 60m -> breached
	rec := doRequest(h, http.MethodGet, "/api/tickets/2", "demo_client@matvey.local", "demo123", nil, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d (%s)", rec.Code, rec.Body.String())
	}
	assertAPIHeaders(t, rec)
	if strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatalf("password_hash leaked in ticket card: %s", rec.Body.String())
	}

	var card domain.TicketCard
	if err := json.Unmarshal(rec.Body.Bytes(), &card); err != nil {
		t.Fatalf("unmarshal card: %v", err)
	}
	if card.Category.ID != 1 || card.Author.ID != 2 || len(card.Comments) != 2 {
		t.Fatalf("unexpected card fields: %+v", card)
	}
	if card.ReactionMinutes == nil || *card.ReactionMinutes != 70.0 || !card.SLABreached {
		t.Fatalf("unexpected reaction/sla: %v, %v", card.ReactionMinutes, card.SLABreached)
	}

	if missing := doRequest(h, http.MethodGet, "/api/tickets/999", "demo_client@matvey.local", "demo123", nil, nil); missing.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", missing.Code)
	}
	for _, badPath := range []string{"/api/tickets/abc", "/api/tickets/0", "/api/tickets/-5"} {
		bad := doRequest(h, http.MethodGet, badPath, "demo_client@matvey.local", "demo123", nil, nil)
		if bad.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 for %s, got %d", badPath, bad.Code)
		}
	}
}

func TestUpdateTicketStatus_RoleTransitionsAndErrors(t *testing.T) {
	h, _, _ := newTestServer()

	// Client forbidden
	clientRec := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_client@matvey.local", "demo123", map[string]string{"status": "in_progress"}, nil)
	if clientRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for client, got %d", clientRec.Code)
	}
	assertAPIHeaders(t, clientRec)

	// Forbidden transition new -> closed
	badTrans := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "closed"}, nil)
	if badTrans.Code != http.StatusConflict {
		t.Fatalf("expected 409 for new->closed, got %d", badTrans.Code)
	}

	// Valid transition new -> in_progress
	toProg := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "in_progress"}, nil)
	if toProg.Code != http.StatusOK {
		t.Fatalf("expected 200 for new->in_progress, got %d (%s)", toProg.Code, toProg.Body.String())
	}

	// Forbidden transition in_progress -> new
	backToNew := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "new"}, nil)
	if backToNew.Code != http.StatusConflict {
		t.Fatalf("expected 409 for in_progress->new, got %d", backToNew.Code)
	}

	// Valid transition in_progress -> closed
	toClosed := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "closed"}, nil)
	if toClosed.Code != http.StatusOK {
		t.Fatalf("expected 200 for in_progress->closed, got %d", toClosed.Code)
	}
	var closedTicket domain.Ticket
	if err := json.Unmarshal(toClosed.Body.Bytes(), &closedTicket); err != nil {
		t.Fatalf("unmarshal closed ticket: %v", err)
	}
	if closedTicket.ClosedAt == nil || closedTicket.Status != domain.StatusClosed {
		t.Fatalf("expected closed status and non-nil closed_at, got %+v", closedTicket)
	}

	// Forbidden transition closed -> in_progress
	reopen := doRequest(h, http.MethodPatch, "/api/tickets/1/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "in_progress"}, nil)
	if reopen.Code != http.StatusConflict {
		t.Fatalf("expected 409 for closed->in_progress, got %d", reopen.Code)
	}

	// Missing ticket -> 404
	missing := doRequest(h, http.MethodPatch, "/api/tickets/999/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "in_progress"}, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for missing ticket, got %d", missing.Code)
	}

	// Invalid status string -> 422
	invalid := doRequest(h, http.MethodPatch, "/api/tickets/2/status", "demo_agent@matvey.local", "demo123", map[string]string{"status": "invalid_status"}, nil)
	if invalid.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for invalid status, got %d", invalid.Code)
	}
}

func TestCreateComment_LifecycleAndValidation(t *testing.T) {
	h, _, _ := newTestServer()

	// Allowed in in_progress (ticket 2) for both client and agent
	for _, creds := range [][2]string{
		{"demo_client@matvey.local", "demo123"},
		{"demo_agent@matvey.local", "demo123"},
	} {
		rec := doRequest(h, http.MethodPost, "/api/tickets/2/comments", creds[0], creds[1], map[string]string{"body": "Follow up"}, nil)
		if rec.Code != http.StatusCreated {
			t.Fatalf("expected 201 for %s, got %d (%s)", creds[0], rec.Code, rec.Body.String())
		}
		assertAPIHeaders(t, rec)
	}

	// Forbidden in new (ticket 1) and closed (ticket 3)
	for _, tid := range []string{"1", "3"} {
		rec := doRequest(h, http.MethodPost, "/api/tickets/"+tid+"/comments", "demo_agent@matvey.local", "demo123", map[string]string{"body": "Note"}, nil)
		if rec.Code != http.StatusConflict {
			t.Fatalf("expected 409 for ticket %s, got %d", tid, rec.Code)
		}
	}

	// Missing ticket -> 404
	missing := doRequest(h, http.MethodPost, "/api/tickets/999/comments", "demo_agent@matvey.local", "demo123", map[string]string{"body": "Note"}, nil)
	if missing.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", missing.Code)
	}

	// Whitespace-only body -> 422
	bad := doRequest(h, http.MethodPost, "/api/tickets/2/comments", "demo_agent@matvey.local", "demo123", map[string]string{"body": "   \n "}, nil)
	if bad.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for whitespace body, got %d", bad.Code)
	}
}

func TestSummary_RoleHeadersAndShape(t *testing.T) {
	h, _, _ := newTestServer()

	clientRec := doRequest(h, http.MethodGet, "/api/summary", "demo_client@matvey.local", "demo123", nil, nil)
	if clientRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for client, got %d", clientRec.Code)
	}
	assertAPIHeaders(t, clientRec)

	agentRec := doRequest(h, http.MethodGet, "/api/summary", "demo_agent@matvey.local", "demo123", nil, nil)
	if agentRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for agent, got %d (%s)", agentRec.Code, agentRec.Body.String())
	}
	assertAPIHeaders(t, agentRec)

	var summary domain.Summary
	if err := json.Unmarshal(agentRec.Body.Bytes(), &summary); err != nil {
		t.Fatalf("unmarshal summary: %v", err)
	}
	if len(summary.Categories) != 2 || summary.TotalTickets != 3 || summary.TotalOpenCount != 2 || summary.TotalBreachedCount != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.TotalBreachRate <= 0 {
		t.Fatalf("expected positive breach rate, got %v", summary.TotalBreachRate)
	}
}

func TestBenchMetricsHeaders_And_StaticAndUnknownAPI(t *testing.T) {
	h, _, _ := newTestServer()

	withMetrics := doRequest(h, http.MethodGet, "/api/categories", "demo_agent@matvey.local", "demo123", nil, map[string]string{
		"X-Bench-Metrics": "1",
	})
	if withMetrics.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", withMetrics.Code)
	}
	dbTime := withMetrics.Header().Get("X-DB-Time-Ms")
	dbQueries := withMetrics.Header().Get("X-DB-Queries")
	if dbTime == "" || dbQueries == "" {
		t.Fatalf("expected X-DB-Time-Ms and X-DB-Queries headers, got %q / %q", dbTime, dbQueries)
	}
	if qCount, err := strconv.Atoi(dbQueries); err != nil || qCount <= 0 {
		t.Fatalf("expected positive X-DB-Queries, got %q (%v)", dbQueries, err)
	}
	if ms, err := strconv.ParseFloat(dbTime, 64); err != nil || ms <= 0 {
		t.Fatalf("expected positive X-DB-Time-Ms, got %q (%v)", dbTime, err)
	}

	withoutMetrics := doRequest(h, http.MethodGet, "/api/categories", "demo_agent@matvey.local", "demo123", nil, nil)
	if withoutMetrics.Header().Get("X-DB-Time-Ms") != "" || withoutMetrics.Header().Get("X-DB-Queries") != "" {
		t.Fatalf("expected no bench headers without X-Bench-Metrics: 1, got %q / %q",
			withoutMetrics.Header().Get("X-DB-Time-Ms"),
			withoutMetrics.Header().Get("X-DB-Queries"))
	}

	indexRec := doRequest(h, http.MethodGet, "/", "", "", nil, nil)
	if indexRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /, got %d", indexRec.Code)
	}
	if ct := indexRec.Header().Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("expected text/html for /, got %q", ct)
	}

	jsRec := doRequest(h, http.MethodGet, "/app.js", "", "", nil, nil)
	if jsRec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /app.js, got %d", jsRec.Code)
	}
	if ct := jsRec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Fatalf("expected javascript content-type for /app.js, got %q", ct)
	}

	unknownRec := doRequest(h, http.MethodGet, "/api/unknown", "demo_agent@matvey.local", "demo123", nil, nil)
	if unknownRec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for /api/unknown, got %d", unknownRec.Code)
	}
	assertAPIHeaders(t, unknownRec)
}
