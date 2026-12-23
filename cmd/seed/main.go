package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"matvey_zherebtsov/internal/auth"
	"matvey_zherebtsov/internal/domain"
)

type datasetConfig struct {
	users      int
	categories int
	tickets    int
	comments   int
}

type seedUser struct {
	id           int64
	email        string
	passwordHash string
	fullName     string
	role         domain.Role
	createdAt    time.Time
}

type seedCategory struct {
	id         int64
	name       string
	slaMinutes int
}

type seedTicket struct {
	id          int64
	title       string
	description string
	status      domain.TicketStatus
	categoryID  int64
	authorID    int64
	createdAt   time.Time
	updatedAt   time.Time
	closedAt    *time.Time
}

type seedComment struct {
	id        int64
	ticketID  int64
	authorID  int64
	body      string
	createdAt time.Time
}

var categoryTemplates = []struct {
	name       string
	slaMinutes int
}{
	{"Доступ и учётные записи", 30},
	{"Сеть и VPN", 60},
	{"Рабочее место и ПО", 120},
	{"Корпоративная почта", 240},
	{"Оборудование и печать", 480},
	{"Базы данных и отчёты", 90},
	{"Телефония и ВКС", 60},
	{"Информационная безопасность", 30},
	{"Платежи и биллинг", 180},
	{"Прочие обращения", 360},
}

func main() {
	_ = godotenv.Load()

	databaseURLFlag := flag.String("database-url", "", "PostgreSQL connection string (fallback: DATABASE_URL)")
	mode := flag.String("mode", "small", "dataset size: small or work")
	seedVal := flag.Int64("seed", 42, "PRNG seed for reproducible generation")
	refTimeStr := flag.String("ref-time", "2026-12-22T21:00:00Z", "reference timestamp in RFC3339")
	flag.Parse()

	databaseURL := *databaseURLFlag
	if databaseURL == "" {
		databaseURL = os.Getenv("DATABASE_URL")
	}
	if databaseURL == "" {
		log.Fatal("database URL is required via -database-url or DATABASE_URL")
	}

	var ds datasetConfig
	switch *mode {
	case "small":
		ds = datasetConfig{users: 50, categories: 5, tickets: 300, comments: 900}
	case "work":
		ds = datasetConfig{users: 3000, categories: 10, tickets: 60000, comments: 180000}
	default:
		log.Fatalf("invalid -mode %q: must be small or work", *mode)
	}

	refTime, err := time.Parse(time.RFC3339, *refTimeStr)
	if err != nil {
		log.Fatalf("invalid -ref-time %q: %v", *refTimeStr, err)
	}
	refTime = refTime.UTC()

	rng := rand.New(rand.NewPCG(uint64(*seedVal), uint64(*seedVal)^0x9e3779b97f4a7c15))

	users, clientIDs, agentIDs := generateUsers(rng, ds.users, *seedVal, refTime)
	categories := generateCategories(ds.categories)
	tickets, comments := generateTicketsAndComments(rng, ds.tickets, ds.comments, categories, clientIDs, agentIDs, refTime)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()

	pool, err := pgxpool.New(ctx, databaseURL)
	if err != nil {
		log.Fatalf("connect postgres: %v", err)
	}
	defer pool.Close()

	if err := loadData(ctx, pool, users, categories, tickets, comments); err != nil {
		log.Fatalf("seed database: %v", err)
	}

	if err := printCounts(ctx, pool); err != nil {
		log.Fatalf("verify row counts: %v", err)
	}
}

func generateUsers(rng *rand.Rand, count int, seedVal int64, refTime time.Time) ([]seedUser, []int64, []int64) {
	users := make([]seedUser, 0, count)
	clientIDs := make([]int64, 0, count)
	agentIDs := make([]int64, 0, count/4+1)

	baseCreated := refTime.Add(-30 * 24 * time.Hour)

	users = append(users, seedUser{
		id:           1,
		email:        "demo_agent@matvey.local",
		passwordHash: auth.HashPassword("demo123", fmt.Sprintf("seed-%d-u1", seedVal)),
		fullName:     "Demo Agent",
		role:         domain.RoleAgent,
		createdAt:    baseCreated,
	})
	agentIDs = append(agentIDs, 1)

	users = append(users, seedUser{
		id:           2,
		email:        "demo_client@matvey.local",
		passwordHash: auth.HashPassword("demo123", fmt.Sprintf("seed-%d-u2", seedVal)),
		fullName:     "Demo Client",
		role:         domain.RoleClient,
		createdAt:    baseCreated,
	})
	clientIDs = append(clientIDs, 2)

	for i := 3; i <= count; i++ {
		id := int64(i)
		role := domain.RoleClient
		if rng.IntN(5) == 0 {
			role = domain.RoleAgent
			agentIDs = append(agentIDs, id)
		} else {
			clientIDs = append(clientIDs, id)
		}

		users = append(users, seedUser{
			id:           id,
			email:        fmt.Sprintf("user_%d@matvey.local", id),
			passwordHash: auth.HashPassword("demo123", fmt.Sprintf("seed-%d-u%d", seedVal, id)),
			fullName:     fmt.Sprintf("User %d", id),
			role:         role,
			createdAt:    baseCreated.Add(time.Duration(rng.IntN(3600)) * time.Second),
		})
	}

	return users, clientIDs, agentIDs
}

func generateCategories(count int) []seedCategory {
	cats := make([]seedCategory, 0, count)
	for i := 0; i < count; i++ {
		tpl := categoryTemplates[i%len(categoryTemplates)]
		cats = append(cats, seedCategory{
			id:         int64(i + 1),
			name:       tpl.name,
			slaMinutes: tpl.slaMinutes,
		})
	}
	return cats
}

func generateTicketsAndComments(
	rng *rand.Rand,
	ticketCount int,
	commentCount int,
	categories []seedCategory,
	clientIDs []int64,
	agentIDs []int64,
	refTime time.Time,
) ([]seedTicket, []seedComment) {
	tickets := make([]seedTicket, ticketCount)
	nonNewIndices := make([]int, 0, ticketCount)
	inProgressIndices := make([]int, 0, ticketCount/2)

	const thirtyDaysSec = 30 * 24 * 3600
	const twelveHoursSec = 12 * 3600

	for i := 0; i < ticketCount; i++ {
		r := rng.IntN(100)
		var status domain.TicketStatus
		switch {
		case r < 25:
			status = domain.StatusNew
		case r < 60:
			status = domain.StatusInProgress
		default:
			status = domain.StatusClosed
		}

		cat := categories[rng.IntN(len(categories))]
		authorID := clientIDs[rng.IntN(len(clientIDs))]

		// Keep non-new tickets at least 12h before refTime so SLA breaches up to 8h+2h fit before refTime.
		minAgeSec := 60
		if status != domain.StatusNew {
			minAgeSec = twelveHoursSec
		}
		ageSec := minAgeSec + rng.IntN(thirtyDaysSec-minAgeSec)
		createdAt := refTime.Add(-time.Duration(ageSec) * time.Second)

		tickets[i] = seedTicket{
			id:          int64(i + 1),
			title:       fmt.Sprintf("Заявка #%d: %s", i+1, cat.name),
			description: fmt.Sprintf("Описание проблемы для обращения #%d в категории %s.", i+1, cat.name),
			status:      status,
			categoryID:  cat.id,
			authorID:    authorID,
			createdAt:   createdAt,
			updatedAt:   createdAt,
		}

		if status != domain.StatusNew {
			nonNewIndices = append(nonNewIndices, i)
			if status == domain.StatusInProgress {
				inProgressIndices = append(inProgressIndices, i)
			}
		}
	}

	// Ensure at least one in_progress ticket exists so benchmarks and UI always have active work.
	if len(inProgressIndices) == 0 && ticketCount > 0 {
		tickets[0].status = domain.StatusInProgress
		if tickets[0].createdAt.After(refTime.Add(-twelveHoursSec * time.Second)) {
			tickets[0].createdAt = refTime.Add(-twelveHoursSec * time.Second)
			tickets[0].updatedAt = tickets[0].createdAt
		}
		inProgressIndices = append(inProgressIndices, 0)
		found := false
		for _, idx := range nonNewIndices {
			if idx == 0 {
				found = true
				break
			}
		}
		if !found {
			nonNewIndices = append(nonNewIndices, 0)
		}
	}

	// Mark ~15% of in_progress tickets as having no agent reply (at least 1 when possible).
	noAgentReply := make(map[int]bool, len(inProgressIndices)/6+1)
	for n, idx := range inProgressIndices {
		if n == 0 || rng.IntN(100) < 15 {
			noAgentReply[idx] = true
		}
	}

	// Allocate exact commentCount across non-new tickets; zero comments on new tickets.
	commentQuota := make([]int, ticketCount)
	remaining := commentCount
	for _, idx := range nonNewIndices {
		if !noAgentReply[idx] && remaining > 0 {
			commentQuota[idx] = 1
			remaining--
		}
	}
	for remaining > 0 {
		idx := nonNewIndices[rng.IntN(len(nonNewIndices))]
		commentQuota[idx]++
		remaining--
	}

	catSLAByID := make(map[int64]time.Duration, len(categories))
	for _, c := range categories {
		catSLAByID[c.id] = time.Duration(c.slaMinutes) * time.Minute
	}

	comments := make([]seedComment, 0, commentCount)
	var nextCommentID int64 = 1

	for _, idx := range nonNewIndices {
		t := &tickets[idx]
		k := commentQuota[idx]
		sla := catSLAByID[t.categoryID]

		if k == 0 {
			if t.status == domain.StatusClosed {
				closedAt := clampTime(t.createdAt.Add(time.Duration(10+rng.IntN(300))*time.Minute), t.createdAt, refTime)
				t.closedAt = &closedAt
				t.updatedAt = closedAt
			}
			continue
		}

		if noAgentReply[idx] {
			cur := t.createdAt
			for c := 0; c < k; c++ {
				step := time.Duration(1+rng.IntN(30)) * time.Minute
				cur = clampTime(cur.Add(step), t.createdAt, refTime)
				comments = append(comments, seedComment{
					id:        nextCommentID,
					ticketID:  t.id,
					authorID:  t.authorID,
					body:      fmt.Sprintf("Уточнение от клиента #%d по заявке #%d.", c+1, t.id),
					createdAt: cur,
				})
				nextCommentID++
			}
			t.updatedAt = cur
			continue
		}

		// Ticket has at least 1 agent reply: target ~30% SLA breach.
		breach := rng.IntN(100) < 30
		var firstOffset time.Duration
		if breach {
			firstOffset = sla + time.Duration(1+rng.IntN(120))*time.Minute
		} else {
			maxOk := sla
			if maxOk < time.Minute {
				maxOk = time.Minute
			}
			firstOffset = time.Duration(1+rng.IntN(int(maxOk/time.Second))) * time.Second
		}

		firstAgentAt := clampTime(t.createdAt.Add(firstOffset), t.createdAt, refTime)
		agentID := agentIDs[rng.IntN(len(agentIDs))]
		comments = append(comments, seedComment{
			id:        nextCommentID,
			ticketID:  t.id,
			authorID:  agentID,
			body:      fmt.Sprintf("Первичный ответ поддержки по заявке #%d.", t.id),
			createdAt: firstAgentAt,
		})
		nextCommentID++

		cur := firstAgentAt
		for c := 1; c < k; c++ {
			step := time.Duration(1+rng.IntN(20)) * time.Minute
			cur = clampTime(cur.Add(step), cur, refTime)
			var authorID int64
			var body string
			if c%2 == 1 {
				authorID = t.authorID
				body = fmt.Sprintf("Дополнение клиента по заявке #%d (сообщение %d).", t.id, c+1)
			} else {
				authorID = agentIDs[rng.IntN(len(agentIDs))]
				body = fmt.Sprintf("Комментарий инженера поддержки по заявке #%d (сообщение %d).", t.id, c+1)
			}
			comments = append(comments, seedComment{
				id:        nextCommentID,
				ticketID:  t.id,
				authorID:  authorID,
				body:      body,
				createdAt: cur,
			})
			nextCommentID++
		}

		if t.status == domain.StatusClosed {
			closedAt := clampTime(cur.Add(time.Duration(rng.IntN(30))*time.Minute), cur, refTime)
			t.closedAt = &closedAt
			t.updatedAt = closedAt
		} else {
			t.updatedAt = cur
		}
	}

	return tickets, comments
}

func clampTime(ts, minTs, maxTs time.Time) time.Time {
	if ts.Before(minTs) {
		return minTs
	}
	if ts.After(maxTs) {
		return maxTs
	}
	return ts
}

func loadData(
	ctx context.Context,
	pool *pgxpool.Pool,
	users []seedUser,
	categories []seedCategory,
	tickets []seedTicket,
	comments []seedComment,
) error {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `TRUNCATE matvey_zherebtsov.comments, matvey_zherebtsov.tickets, matvey_zherebtsov.categories, matvey_zherebtsov.users RESTART IDENTITY CASCADE`); err != nil {
		return fmt.Errorf("truncate tables: %w", err)
	}

	if _, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"matvey_zherebtsov", "users"},
		[]string{"id", "email", "password_hash", "full_name", "role", "created_at"},
		pgx.CopyFromSlice(len(users), func(i int) ([]any, error) {
			u := users[i]
			return []any{u.id, u.email, u.passwordHash, u.fullName, string(u.role), u.createdAt}, nil
		}),
	); err != nil {
		return fmt.Errorf("copy users: %w", err)
	}

	if _, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"matvey_zherebtsov", "categories"},
		[]string{"id", "name", "sla_minutes"},
		pgx.CopyFromSlice(len(categories), func(i int) ([]any, error) {
			c := categories[i]
			return []any{c.id, c.name, c.slaMinutes}, nil
		}),
	); err != nil {
		return fmt.Errorf("copy categories: %w", err)
	}

	if _, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"matvey_zherebtsov", "tickets"},
		[]string{"id", "title", "description", "status", "category_id", "author_id", "created_at", "updated_at", "closed_at"},
		pgx.CopyFromSlice(len(tickets), func(i int) ([]any, error) {
			t := tickets[i]
			return []any{t.id, t.title, t.description, string(t.status), t.categoryID, t.authorID, t.createdAt, t.updatedAt, t.closedAt}, nil
		}),
	); err != nil {
		return fmt.Errorf("copy tickets: %w", err)
	}

	if _, err := tx.CopyFrom(
		ctx,
		pgx.Identifier{"matvey_zherebtsov", "comments"},
		[]string{"id", "ticket_id", "author_id", "body", "created_at"},
		pgx.CopyFromSlice(len(comments), func(i int) ([]any, error) {
			c := comments[i]
			return []any{c.id, c.ticketID, c.authorID, c.body, c.createdAt}, nil
		}),
	); err != nil {
		return fmt.Errorf("copy comments: %w", err)
	}

	syncQueries := []string{
		`SELECT setval(pg_get_serial_sequence('matvey_zherebtsov.users', 'id'), (SELECT COALESCE(MAX(id), 1) FROM matvey_zherebtsov.users))`,
		`SELECT setval(pg_get_serial_sequence('matvey_zherebtsov.categories', 'id'), (SELECT COALESCE(MAX(id), 1) FROM matvey_zherebtsov.categories))`,
		`SELECT setval(pg_get_serial_sequence('matvey_zherebtsov.tickets', 'id'), (SELECT COALESCE(MAX(id), 1) FROM matvey_zherebtsov.tickets))`,
		`SELECT setval(pg_get_serial_sequence('matvey_zherebtsov.comments', 'id'), (SELECT COALESCE(MAX(id), 1) FROM matvey_zherebtsov.comments))`,
	}
	for _, q := range syncQueries {
		if _, err := tx.Exec(ctx, q); err != nil {
			return fmt.Errorf("sync sequence: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	return nil
}

func printCounts(ctx context.Context, pool *pgxpool.Pool) error {
	tables := []string{"users", "categories", "tickets", "comments"}
	for _, tbl := range tables {
		var count int64
		query := fmt.Sprintf("SELECT count(*) FROM matvey_zherebtsov.%s", tbl)
		if err := pool.QueryRow(ctx, query).Scan(&count); err != nil {
			return fmt.Errorf("count %s: %w", tbl, err)
		}
		fmt.Printf("%s: %d\n", tbl, count)
	}
	return nil
}
