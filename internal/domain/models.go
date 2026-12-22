package domain

import (
	"errors"
	"time"
)

// Role represents a user role in the support system.
type Role string

const (
	RoleClient Role = "client"
	RoleAgent  Role = "agent"
)

// TicketStatus represents the lifecycle state of a support ticket.
type TicketStatus string

const (
	StatusNew        TicketStatus = "new"
	StatusInProgress TicketStatus = "in_progress"
	StatusClosed     TicketStatus = "closed"
)

var (
	ErrInvalidTransition  = errors.New("invalid status transition")
	ErrCommentsNotAllowed = errors.New("comments are not allowed in current ticket status")
	ErrValidation         = errors.New("validation error")
	ErrNotFound           = errors.New("not found")
)

// User represents a registered client or support agent.
type User struct {
	ID           int64     `json:"id"`
	Email        string    `json:"email"`
	PasswordHash string    `json:"-"`
	FullName     string    `json:"full_name"`
	Role         Role      `json:"role"`
	CreatedAt    time.Time `json:"created_at"`
}

// Category represents a ticket category with its SLA reaction threshold.
type Category struct {
	ID         int64  `json:"id"`
	Name       string `json:"name"`
	SLAMinutes int    `json:"sla_minutes"`
}

// Ticket represents a support ticket record.
type Ticket struct {
	ID          int64        `json:"id"`
	Title       string       `json:"title"`
	Description string       `json:"description"`
	Status      TicketStatus `json:"status"`
	CategoryID  int64        `json:"category_id"`
	AuthorID    int64        `json:"author_id"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	ClosedAt    *time.Time   `json:"closed_at"`
}

// TicketListItem represents a ticket entry in list responses.
type TicketListItem struct {
	ID           int64        `json:"id"`
	Title        string       `json:"title"`
	Status       TicketStatus `json:"status"`
	CategoryID   int64        `json:"category_id"`
	CategoryName string       `json:"category_name"`
	AuthorID     int64        `json:"author_id"`
	CreatedAt    time.Time    `json:"created_at"`
	UpdatedAt    time.Time    `json:"updated_at"`
	ClosedAt     *time.Time   `json:"closed_at"`
}

// Comment represents a comment posted on a ticket.
type Comment struct {
	ID         int64     `json:"id"`
	TicketID   int64     `json:"ticket_id"`
	AuthorID   int64     `json:"author_id"`
	AuthorName string    `json:"author_name"`
	AuthorRole Role      `json:"author_role"`
	Body       string    `json:"body"`
	CreatedAt  time.Time `json:"created_at"`
}

// TicketAuthor represents public author metadata embedded in a ticket card.
type TicketAuthor struct {
	ID       int64  `json:"id"`
	FullName string `json:"full_name"`
	Role     Role   `json:"role"`
}

// TicketCard represents the full ticket view with category, author, comments, and SLA metrics.
type TicketCard struct {
	ID              int64        `json:"id"`
	Title           string       `json:"title"`
	Description     string       `json:"description"`
	Status          TicketStatus `json:"status"`
	CreatedAt       time.Time    `json:"created_at"`
	UpdatedAt       time.Time    `json:"updated_at"`
	ClosedAt        *time.Time   `json:"closed_at"`
	Category        Category     `json:"category"`
	Author          TicketAuthor `json:"author"`
	Comments        []Comment    `json:"comments"`
	ReactionMinutes *float64     `json:"reaction_minutes"`
	SLABreached     bool         `json:"sla_breached"`
}

// ReactionResult holds computed first-response SLA metrics for a ticket.
type ReactionResult struct {
	ReactionMinutes *float64 `json:"reaction_minutes"`
	SLABreached     bool     `json:"sla_breached"`
}

// SummaryTicketInput provides minimal ticket data needed for SLA summary aggregation.
type SummaryTicketInput struct {
	CategoryID          int64        `json:"category_id"`
	Status              TicketStatus `json:"status"`
	CreatedAt           time.Time    `json:"created_at"`
	FirstAgentCommentAt *time.Time   `json:"first_agent_comment_at"`
}

// CategorySummary holds aggregated ticket and SLA counts for a single category.
type CategorySummary struct {
	CategoryID    int64   `json:"category_id"`
	CategoryName  string  `json:"category_name"`
	SLAMinutes    int     `json:"sla_minutes"`
	OpenCount     int     `json:"open_count"`
	TotalCount    int     `json:"total_count"`
	BreachedCount int     `json:"breached_count"`
	BreachRate    float64 `json:"breach_rate"`
}

// Summary holds SLA and ticket aggregations across all categories.
type Summary struct {
	Categories         []CategorySummary `json:"categories"`
	TotalOpenCount     int               `json:"total_open_count"`
	TotalTickets       int               `json:"total_tickets"`
	TotalBreachedCount int               `json:"total_breached_count"`
	TotalBreachRate    float64           `json:"total_breach_rate"`
}
