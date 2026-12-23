package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"matvey_zherebtsov/internal/auth"
	"matvey_zherebtsov/internal/domain"
	"matvey_zherebtsov/internal/metrics"
	"matvey_zherebtsov/internal/repo"
	"matvey_zherebtsov/web"
)

type userContextKey struct{}

type server struct {
	store repo.Store
	clock func() time.Time
}

type errorResponse struct {
	Error string `json:"error"`
}

// NewHandler builds the HTTP handler serving the support ticket API and embedded static UI.
func NewHandler(store repo.Store, clock func() time.Time) http.Handler {
	if clock == nil {
		clock = time.Now
	}

	s := &server{
		store: store,
		clock: clock,
	}

	apiMux := http.NewServeMux()
	apiMux.HandleFunc("GET /api/me", s.handleMe)
	apiMux.HandleFunc("GET /api/categories", s.handleListCategories)
	apiMux.HandleFunc("GET /api/tickets", s.handleListTickets)
	apiMux.HandleFunc("POST /api/tickets", s.handleCreateTicket)
	apiMux.HandleFunc("GET /api/tickets/{id}", s.handleGetTicketCard)
	apiMux.Handle("PATCH /api/tickets/{id}/status", s.requireAgent(http.HandlerFunc(s.handleUpdateTicketStatus)))
	apiMux.HandleFunc("POST /api/tickets/{id}/comments", s.handleCreateComment)
	apiMux.Handle("GET /api/summary", s.requireAgent(http.HandlerFunc(s.handleSummary)))
	apiMux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, r, http.StatusNotFound, "not found")
	})

	rootMux := http.NewServeMux()
	rootMux.HandleFunc("GET /{$}", s.serveEmbedded("index.html", "text/html; charset=utf-8"))
	rootMux.HandleFunc("GET /app.js", s.serveEmbedded("app.js", "application/javascript; charset=utf-8"))
	rootMux.Handle("/api/", s.basicAuthMiddleware(apiMux))

	return metricsMiddleware(rootMux)
}

func metricsMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, _ := metrics.WithQueryStats(r.Context())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *server) basicAuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		email, password, ok := r.BasicAuth()
		if !ok || strings.TrimSpace(email) == "" || password == "" {
			writeError(w, r, http.StatusUnauthorized, "unauthorized")
			return
		}

		user, err := s.store.GetUserByEmail(r.Context(), email)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				writeError(w, r, http.StatusUnauthorized, "invalid credentials")
				return
			}
			writeError(w, r, http.StatusInternalServerError, "internal server error")
			return
		}

		if !auth.VerifyPassword(user.PasswordHash, password) {
			writeError(w, r, http.StatusUnauthorized, "invalid credentials")
			return
		}

		ctx := contextWithUser(r.Context(), user)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (s *server) requireAgent(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := userFromContext(r.Context())
		if !ok || user.Role != domain.RoleAgent {
			writeError(w, r, http.StatusForbidden, "forbidden")
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (s *server) serveEmbedded(name, contentType string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		data, err := web.Files.ReadFile(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(data)
	}
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, r, http.StatusOK, user)
}

func (s *server) handleListCategories(w http.ResponseWriter, r *http.Request) {
	categories, err := s.store.ListCategories(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "failed to list categories")
		return
	}
	if categories == nil {
		categories = make([]domain.Category, 0)
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"items": categories,
	})
}

func (s *server) handleListTickets(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()

	page := 1
	if rawPage := q.Get("page"); rawPage != "" {
		v, err := strconv.Atoi(rawPage)
		if err != nil || v < 1 {
			writeError(w, r, http.StatusUnprocessableEntity, "invalid page parameter")
			return
		}
		page = v
	}

	size := 20
	if rawSize := q.Get("size"); rawSize != "" {
		v, err := strconv.Atoi(rawSize)
		if err != nil || v < 1 || v > 100 {
			writeError(w, r, http.StatusUnprocessableEntity, "invalid size parameter")
			return
		}
		size = v
	}

	var statusPtr *domain.TicketStatus
	if rawStatus := q.Get("status"); rawStatus != "" {
		st, valid := parseTicketStatus(rawStatus)
		if !valid {
			writeError(w, r, http.StatusUnprocessableEntity, "invalid status filter")
			return
		}
		statusPtr = &st
	}

	var categoryIDPtr *int64
	if rawCat := q.Get("category_id"); rawCat != "" {
		id, err := parsePositiveInt64(rawCat)
		if err != nil {
			writeError(w, r, http.StatusUnprocessableEntity, "invalid category_id filter")
			return
		}
		categoryIDPtr = &id
	}

	items, total, err := s.store.ListTickets(r.Context(), repo.TicketFilter{
		Page:       page,
		Size:       size,
		Status:     statusPtr,
		CategoryID: categoryIDPtr,
	})
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "failed to list tickets")
		return
	}
	if items == nil {
		items = make([]domain.TicketListItem, 0)
	}

	writeJSON(w, r, http.StatusOK, map[string]any{
		"items": items,
		"total": total,
		"page":  page,
		"size":  size,
	})
}

func (s *server) handleCreateTicket(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req struct {
		Title       string `json:"title"`
		Description string `json:"description"`
		CategoryID  int64  `json:"category_id"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid JSON payload")
		return
	}

	if strings.TrimSpace(req.Title) == "" || strings.TrimSpace(req.Description) == "" || req.CategoryID <= 0 {
		writeError(w, r, http.StatusUnprocessableEntity, "title, description, and positive category_id are required")
		return
	}

	exists, err := s.store.CategoryExists(r.Context(), req.CategoryID)
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "failed to verify category")
		return
	}
	if !exists {
		writeError(w, r, http.StatusNotFound, "category not found")
		return
	}

	ticket, err := s.store.CreateTicket(r.Context(), req.Title, req.Description, req.CategoryID, user.ID, s.clock())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "failed to create ticket")
		return
	}

	writeJSON(w, r, http.StatusCreated, ticket)
}

func (s *server) handleGetTicketCard(w http.ResponseWriter, r *http.Request) {
	ticketID, err := parsePositiveInt64(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid ticket id")
		return
	}

	data, err := s.store.GetTicketCardData(r.Context(), ticketID)
	if err != nil {
		s.handleDomainOrStoreError(w, r, err, "failed to load ticket")
		return
	}

	comments := data.Comments
	if comments == nil {
		comments = make([]domain.Comment, 0)
	}

	firstAgentAt := domain.FindFirstAgentCommentTime(comments)
	reaction := domain.CalculateReaction(data.Ticket.CreatedAt, firstAgentAt, data.Category.SLAMinutes, s.clock())

	card := domain.TicketCard{
		ID:              data.Ticket.ID,
		Title:           data.Ticket.Title,
		Description:     data.Ticket.Description,
		Status:          data.Ticket.Status,
		CreatedAt:       data.Ticket.CreatedAt,
		UpdatedAt:       data.Ticket.UpdatedAt,
		ClosedAt:        data.Ticket.ClosedAt,
		Category:        data.Category,
		Author:          data.Author,
		Comments:        comments,
		ReactionMinutes: reaction.ReactionMinutes,
		SLABreached:     reaction.SLABreached,
	}

	writeJSON(w, r, http.StatusOK, card)
}

func (s *server) handleUpdateTicketStatus(w http.ResponseWriter, r *http.Request) {
	ticketID, err := parsePositiveInt64(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid ticket id")
		return
	}

	var req struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid JSON payload")
		return
	}

	toStatus, valid := parseTicketStatus(req.Status)
	if !valid {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid status")
		return
	}

	ticket, err := s.store.UpdateTicketStatus(r.Context(), ticketID, toStatus, s.clock())
	if err != nil {
		s.handleDomainOrStoreError(w, r, err, "failed to update ticket status")
		return
	}

	writeJSON(w, r, http.StatusOK, ticket)
}

func (s *server) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	user, ok := userFromContext(r.Context())
	if !ok {
		writeError(w, r, http.StatusUnauthorized, "unauthorized")
		return
	}

	ticketID, err := parsePositiveInt64(r.PathValue("id"))
	if err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid ticket id")
		return
	}

	var req struct {
		Body string `json:"body"`
	}
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, r, http.StatusUnprocessableEntity, "invalid JSON payload")
		return
	}

	if strings.TrimSpace(req.Body) == "" {
		writeError(w, r, http.StatusUnprocessableEntity, "comment body is required")
		return
	}

	comment, err := s.store.CreateComment(r.Context(), ticketID, user.ID, req.Body, s.clock())
	if err != nil {
		s.handleDomainOrStoreError(w, r, err, "failed to create comment")
		return
	}

	writeJSON(w, r, http.StatusCreated, comment)
}

func (s *server) handleSummary(w http.ResponseWriter, r *http.Request) {
	data, err := s.store.LoadSummaryData(r.Context())
	if err != nil {
		writeError(w, r, http.StatusInternalServerError, "failed to load summary")
		return
	}

	summary := domain.BuildSummary(data.Categories, data.Tickets, s.clock())
	if summary.Categories == nil {
		summary.Categories = make([]domain.CategorySummary, 0)
	}

	writeJSON(w, r, http.StatusOK, summary)
}

func (s *server) handleDomainOrStoreError(w http.ResponseWriter, r *http.Request, err error, fallbackMsg string) {
	switch {
	case errors.Is(err, domain.ErrValidation):
		writeError(w, r, http.StatusUnprocessableEntity, err.Error())
	case errors.Is(err, domain.ErrNotFound):
		writeError(w, r, http.StatusNotFound, "not found")
	case errors.Is(err, domain.ErrInvalidTransition), errors.Is(err, domain.ErrCommentsNotAllowed):
		writeError(w, r, http.StatusConflict, err.Error())
	default:
		writeError(w, r, http.StatusInternalServerError, fallbackMsg)
	}
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	body, err := json.Marshal(payload)
	if err != nil {
		body = []byte(`{"error":"internal server error"}`)
		status = http.StatusInternalServerError
	}

	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	if r.Header.Get("X-Bench-Metrics") == "1" {
		if stats := metrics.StatsFromContext(r.Context()); stats != nil {
			w.Header().Set("X-DB-Time-Ms", strconv.FormatFloat(stats.DurationMs(), 'f', 3, 64))
			w.Header().Set("X-DB-Queries", strconv.FormatInt(stats.Count.Load(), 10))
		}
	}

	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func writeError(w http.ResponseWriter, r *http.Request, status int, msg string) {
	writeJSON(w, r, status, errorResponse{Error: msg})
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing JSON data")
	}
	return nil
}

func contextWithUser(ctx context.Context, user domain.User) context.Context {
	return context.WithValue(ctx, userContextKey{}, user)
}

func userFromContext(ctx context.Context) (domain.User, bool) {
	user, ok := ctx.Value(userContextKey{}).(domain.User)
	return user, ok
}

func parsePositiveInt64(raw string) (int64, error) {
	v, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || v <= 0 {
		return 0, domain.ErrValidation
	}
	return v, nil
}

func parseTicketStatus(raw string) (domain.TicketStatus, bool) {
	switch domain.TicketStatus(raw) {
	case domain.StatusNew, domain.StatusInProgress, domain.StatusClosed:
		return domain.TicketStatus(raw), true
	default:
		return "", false
	}
}
