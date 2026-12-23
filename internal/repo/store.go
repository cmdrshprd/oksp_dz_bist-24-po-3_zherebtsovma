package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"matvey_zherebtsov/internal/domain"
)

// TicketFilter specifies filtering and pagination parameters for listing tickets.
type TicketFilter struct {
	Page       int
	Size       int
	Status     *domain.TicketStatus
	CategoryID *int64
}

// TicketCardData bundles the ticket, category, author, and ordered comments for a ticket card view.
type TicketCardData struct {
	Ticket   domain.Ticket
	Category domain.Category
	Author   domain.TicketAuthor
	Comments []domain.Comment
}

// SummaryData holds raw categories and ticket inputs needed to compute SLA summaries.
type SummaryData struct {
	Categories []domain.Category
	Tickets    []domain.SummaryTicketInput
}

// Store defines the persistence operations required by the support ticket application.
type Store interface {
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	ListCategories(ctx context.Context) ([]domain.Category, error)
	CategoryExists(ctx context.Context, id int64) (bool, error)
	ListTickets(ctx context.Context, filter TicketFilter) ([]domain.TicketListItem, int, error)
	CreateTicket(ctx context.Context, title, description string, categoryID, authorID int64, now time.Time) (domain.Ticket, error)
	GetTicketCardData(ctx context.Context, ticketID int64) (TicketCardData, error)
	UpdateTicketStatus(ctx context.Context, ticketID int64, toStatus domain.TicketStatus, now time.Time) (domain.Ticket, error)
	CreateComment(ctx context.Context, ticketID, authorID int64, body string, now time.Time) (domain.Comment, error)
	LoadSummaryData(ctx context.Context) (SummaryData, error)
	ApplySchema(ctx context.Context, ddl string) error
}

// PGStore implements Store against PostgreSQL using pgxpool.Pool.
type PGStore struct {
	pool *pgxpool.Pool
}

var _ Store = (*PGStore)(nil)

// NewPGStore creates a PGStore backed by the provided connection pool.
func NewPGStore(pool *pgxpool.Pool) *PGStore {
	return &PGStore{pool: pool}
}

// GetUserByEmail returns the user matching email, or domain.ErrNotFound if none exists.
func (s *PGStore) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	const query = `
		SELECT id, email, password_hash, full_name, role, created_at
		FROM matvey_zherebtsov.users
		WHERE email = $1`

	var user domain.User
	err := s.pool.QueryRow(ctx, query, email).Scan(
		&user.ID,
		&user.Email,
		&user.PasswordHash,
		&user.FullName,
		&user.Role,
		&user.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.User{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.User{}, err
	}
	return user, nil
}

// ListCategories returns all ticket categories ordered by ID ascending.
func (s *PGStore) ListCategories(ctx context.Context) ([]domain.Category, error) {
	const query = `
		SELECT id, name, sla_minutes
		FROM matvey_zherebtsov.categories
		ORDER BY id ASC`

	rows, err := s.pool.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	categories := make([]domain.Category, 0)
	for rows.Next() {
		var c domain.Category
		if err := rows.Scan(&c.ID, &c.Name, &c.SLAMinutes); err != nil {
			return nil, err
		}
		categories = append(categories, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return categories, nil
}

// CategoryExists reports whether a category with the given ID exists.
func (s *PGStore) CategoryExists(ctx context.Context, id int64) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM matvey_zherebtsov.categories WHERE id = $1)`
	var exists bool
	if err := s.pool.QueryRow(ctx, query, id).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

// ListTickets returns a paginated slice of tickets matching filter and the total matching count.
func (s *PGStore) ListTickets(ctx context.Context, filter TicketFilter) ([]domain.TicketListItem, int, error) {
	conditions := make([]string, 0, 2)
	args := make([]any, 0, 4)

	if filter.Status != nil {
		args = append(args, string(*filter.Status))
		conditions = append(conditions, fmt.Sprintf("t.status = $%d", len(args)))
	}
	if filter.CategoryID != nil {
		args = append(args, *filter.CategoryID)
		conditions = append(conditions, fmt.Sprintf("t.category_id = $%d", len(args)))
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = " WHERE " + strings.Join(conditions, " AND ")
	}

	countQuery := "SELECT COUNT(*) FROM matvey_zherebtsov.tickets t" + whereClause
	var total int
	if err := s.pool.QueryRow(ctx, countQuery, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	page := filter.Page
	if page < 1 {
		page = 1
	}
	size := filter.Size
	if size < 1 {
		size = 20
	}
	offset := (page - 1) * size

	listQuery := `
		SELECT t.id, t.title, t.status, t.category_id, c.name, t.author_id, t.created_at, t.updated_at, t.closed_at
		FROM matvey_zherebtsov.tickets t
		JOIN matvey_zherebtsov.categories c ON c.id = t.category_id` +
		whereClause +
		fmt.Sprintf(" ORDER BY t.created_at DESC, t.id DESC LIMIT $%d OFFSET $%d", len(args)+1, len(args)+2)

	listArgs := append(args, size, offset)
	rows, err := s.pool.Query(ctx, listQuery, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]domain.TicketListItem, 0)
	for rows.Next() {
		var item domain.TicketListItem
		if err := rows.Scan(
			&item.ID,
			&item.Title,
			&item.Status,
			&item.CategoryID,
			&item.CategoryName,
			&item.AuthorID,
			&item.CreatedAt,
			&item.UpdatedAt,
			&item.ClosedAt,
		); err != nil {
			return nil, 0, err
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}

	return items, total, nil
}

// CreateTicket inserts a new ticket in 'new' status and returns the persisted record.
func (s *PGStore) CreateTicket(
	ctx context.Context,
	title, description string,
	categoryID, authorID int64,
	now time.Time,
) (domain.Ticket, error) {
	const query = `
		INSERT INTO matvey_zherebtsov.tickets (title, description, status, category_id, author_id, created_at, updated_at, closed_at)
		VALUES ($1, $2, 'new', $3, $4, $5, $5, NULL)
		RETURNING id, title, description, status, category_id, author_id, created_at, updated_at, closed_at`

	return scanTicket(s.pool.QueryRow(ctx, query, title, description, categoryID, authorID, now))
}

// GetTicketCardData loads a ticket, its category, author, and comments ordered chronologically.
func (s *PGStore) GetTicketCardData(ctx context.Context, ticketID int64) (TicketCardData, error) {
	const ticketQuery = `
		SELECT
			t.id, t.title, t.description, t.status, t.category_id, t.author_id, t.created_at, t.updated_at, t.closed_at,
			c.id, c.name, c.sla_minutes,
			u.id, u.full_name, u.role
		FROM matvey_zherebtsov.tickets t
		JOIN matvey_zherebtsov.categories c ON c.id = t.category_id
		JOIN matvey_zherebtsov.users u ON u.id = t.author_id
		WHERE t.id = $1`

	var data TicketCardData
	err := s.pool.QueryRow(ctx, ticketQuery, ticketID).Scan(
		&data.Ticket.ID,
		&data.Ticket.Title,
		&data.Ticket.Description,
		&data.Ticket.Status,
		&data.Ticket.CategoryID,
		&data.Ticket.AuthorID,
		&data.Ticket.CreatedAt,
		&data.Ticket.UpdatedAt,
		&data.Ticket.ClosedAt,
		&data.Category.ID,
		&data.Category.Name,
		&data.Category.SLAMinutes,
		&data.Author.ID,
		&data.Author.FullName,
		&data.Author.Role,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return TicketCardData{}, domain.ErrNotFound
	}
	if err != nil {
		return TicketCardData{}, err
	}

	const commentsQuery = `
		SELECT cm.id, cm.ticket_id, cm.author_id, u.full_name, u.role, cm.body, cm.created_at
		FROM matvey_zherebtsov.comments cm
		JOIN matvey_zherebtsov.users u ON u.id = cm.author_id
		WHERE cm.ticket_id = $1
		ORDER BY cm.created_at ASC, cm.id ASC`

	rows, err := s.pool.Query(ctx, commentsQuery, ticketID)
	if err != nil {
		return TicketCardData{}, err
	}
	defer rows.Close()

	data.Comments = make([]domain.Comment, 0)
	for rows.Next() {
		var c domain.Comment
		if err := rows.Scan(
			&c.ID,
			&c.TicketID,
			&c.AuthorID,
			&c.AuthorName,
			&c.AuthorRole,
			&c.Body,
			&c.CreatedAt,
		); err != nil {
			return TicketCardData{}, err
		}
		data.Comments = append(data.Comments, c)
	}
	if err := rows.Err(); err != nil {
		return TicketCardData{}, err
	}

	return data, nil
}

// UpdateTicketStatus atomically transitions a ticket to toStatus if the transition is valid.
func (s *PGStore) UpdateTicketStatus(
	ctx context.Context,
	ticketID int64,
	toStatus domain.TicketStatus,
	now time.Time,
) (domain.Ticket, error) {
	var expectedFrom domain.TicketStatus
	switch toStatus {
	case domain.StatusInProgress:
		expectedFrom = domain.StatusNew
	case domain.StatusClosed:
		expectedFrom = domain.StatusInProgress
	default:
		exists, err := s.ticketExists(ctx, ticketID)
		if err != nil {
			return domain.Ticket{}, err
		}
		if !exists {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, domain.ErrInvalidTransition
	}

	const updateQuery = `
		UPDATE matvey_zherebtsov.tickets
		SET status = $2,
		    updated_at = $3,
		    closed_at = CASE WHEN $2 = 'closed' THEN $3 ELSE closed_at END
		WHERE id = $1 AND status = $4
		RETURNING id, title, description, status, category_id, author_id, created_at, updated_at, closed_at`

	ticket, err := scanTicket(s.pool.QueryRow(ctx, updateQuery, ticketID, string(toStatus), now, string(expectedFrom)))
	if errors.Is(err, pgx.ErrNoRows) {
		exists, existsErr := s.ticketExists(ctx, ticketID)
		if existsErr != nil {
			return domain.Ticket{}, existsErr
		}
		if !exists {
			return domain.Ticket{}, domain.ErrNotFound
		}
		return domain.Ticket{}, domain.ErrInvalidTransition
	}
	if err != nil {
		return domain.Ticket{}, err
	}
	return ticket, nil
}

// CreateComment locks the target ticket, checks comment eligibility, and inserts a new comment.
func (s *PGStore) CreateComment(
	ctx context.Context,
	ticketID, authorID int64,
	body string,
	now time.Time,
) (domain.Comment, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Comment{}, err
	}
	defer tx.Rollback(ctx)

	const lockQuery = `SELECT status FROM matvey_zherebtsov.tickets WHERE id = $1 FOR UPDATE`
	var status domain.TicketStatus
	err = tx.QueryRow(ctx, lockQuery, ticketID).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Comment{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.Comment{}, err
	}

	if err := domain.CanAddComment(status); err != nil {
		return domain.Comment{}, err
	}

	const insertQuery = `
		INSERT INTO matvey_zherebtsov.comments (ticket_id, author_id, body, created_at)
		VALUES ($1, $2, $3, $4)
		RETURNING id, created_at`

	var commentID int64
	var createdAt time.Time
	if err := tx.QueryRow(ctx, insertQuery, ticketID, authorID, body, now).Scan(&commentID, &createdAt); err != nil {
		return domain.Comment{}, err
	}

	const authorQuery = `SELECT full_name, role FROM matvey_zherebtsov.users WHERE id = $1`
	var authorName string
	var authorRole domain.Role
	if err := tx.QueryRow(ctx, authorQuery, authorID).Scan(&authorName, &authorRole); err != nil {
		return domain.Comment{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return domain.Comment{}, err
	}

	return domain.Comment{
		ID:         commentID,
		TicketID:   ticketID,
		AuthorID:   authorID,
		AuthorName: authorName,
		AuthorRole: authorRole,
		Body:       body,
		CreatedAt:  createdAt,
	}, nil
}

// LoadSummaryData loads categories, tickets, and earliest agent comment timestamps computed in Go.
func (s *PGStore) LoadSummaryData(ctx context.Context) (SummaryData, error) {
	categories, err := s.ListCategories(ctx)
	if err != nil {
		return SummaryData{}, err
	}

	type rawTicket struct {
		id         int64
		categoryID int64
		status     domain.TicketStatus
		createdAt  time.Time
	}

	const ticketsQuery = `SELECT id, category_id, status, created_at FROM matvey_zherebtsov.tickets`
	ticketRows, err := s.pool.Query(ctx, ticketsQuery)
	if err != nil {
		return SummaryData{}, err
	}
	defer ticketRows.Close()

	rawTickets := make([]rawTicket, 0)
	for ticketRows.Next() {
		var rt rawTicket
		if err := ticketRows.Scan(&rt.id, &rt.categoryID, &rt.status, &rt.createdAt); err != nil {
			return SummaryData{}, err
		}
		rawTickets = append(rawTickets, rt)
	}
	if err := ticketRows.Err(); err != nil {
		return SummaryData{}, err
	}
	ticketRows.Close()

	const agentCommentsQuery = `
		SELECT cm.ticket_id, cm.created_at
		FROM matvey_zherebtsov.comments cm
		JOIN matvey_zherebtsov.users u ON u.id = cm.author_id
		WHERE u.role = 'agent'`

	commentRows, err := s.pool.Query(ctx, agentCommentsQuery)
	if err != nil {
		return SummaryData{}, err
	}
	defer commentRows.Close()

	firstAgentByTicket := make(map[int64]time.Time)
	for commentRows.Next() {
		var ticketID int64
		var createdAt time.Time
		if err := commentRows.Scan(&ticketID, &createdAt); err != nil {
			return SummaryData{}, err
		}
		if existing, ok := firstAgentByTicket[ticketID]; !ok || createdAt.Before(existing) {
			firstAgentByTicket[ticketID] = createdAt
		}
	}
	if err := commentRows.Err(); err != nil {
		return SummaryData{}, err
	}

	tickets := make([]domain.SummaryTicketInput, 0, len(rawTickets))
	for _, rt := range rawTickets {
		var firstAgentAt *time.Time
		if t, ok := firstAgentByTicket[rt.id]; ok {
			tCopy := t
			firstAgentAt = &tCopy
		}
		tickets = append(tickets, domain.SummaryTicketInput{
			CategoryID:          rt.categoryID,
			Status:              rt.status,
			CreatedAt:           rt.createdAt,
			FirstAgentCommentAt: firstAgentAt,
		})
	}

	return SummaryData{
		Categories: categories,
		Tickets:    tickets,
	}, nil
}

// ApplySchema executes DDL statements against PostgreSQL.
func (s *PGStore) ApplySchema(ctx context.Context, ddl string) error {
	_, err := s.pool.Exec(ctx, ddl)
	return err
}

func (s *PGStore) ticketExists(ctx context.Context, ticketID int64) (bool, error) {
	const query = `SELECT EXISTS(SELECT 1 FROM matvey_zherebtsov.tickets WHERE id = $1)`
	var exists bool
	if err := s.pool.QueryRow(ctx, query, ticketID).Scan(&exists); err != nil {
		return false, err
	}
	return exists, nil
}

func scanTicket(row pgx.Row) (domain.Ticket, error) {
	var t domain.Ticket
	err := row.Scan(
		&t.ID,
		&t.Title,
		&t.Description,
		&t.Status,
		&t.CategoryID,
		&t.AuthorID,
		&t.CreatedAt,
		&t.UpdatedAt,
		&t.ClosedAt,
	)
	if err != nil {
		return domain.Ticket{}, err
	}
	return t, nil
}
