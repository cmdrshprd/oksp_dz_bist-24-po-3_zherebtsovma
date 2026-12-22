package domain

import (
	"math"
	"time"
)

// ValidateStatusTransition checks whether transitioning a ticket from one status to another is allowed.
func ValidateStatusTransition(from, to TicketStatus) error {
	if (from == StatusNew && to == StatusInProgress) ||
		(from == StatusInProgress && to == StatusClosed) {
		return nil
	}
	return ErrInvalidTransition
}

// CanAddComment checks whether comments are permitted in the given ticket status.
func CanAddComment(status TicketStatus) error {
	if status == StatusInProgress {
		return nil
	}
	return ErrCommentsNotAllowed
}

// FindFirstAgentCommentTime returns the timestamp of the earliest agent comment, or nil if none exist.
func FindFirstAgentCommentTime(comments []Comment) *time.Time {
	var earliest *time.Time
	for _, c := range comments {
		if c.AuthorRole != RoleAgent {
			continue
		}
		if earliest == nil || c.CreatedAt.Before(*earliest) {
			t := c.CreatedAt
			earliest = &t
		}
	}
	return earliest
}

// CalculateReaction computes first-response reaction time in minutes and whether the SLA was breached.
func CalculateReaction(
	ticketCreatedAt time.Time,
	firstAgentCommentAt *time.Time,
	slaMinutes int,
	now time.Time,
) ReactionResult {
	sla := time.Duration(slaMinutes) * time.Minute
	if firstAgentCommentAt != nil {
		delta := firstAgentCommentAt.Sub(ticketCreatedAt)
		mins := math.Round(math.Max(0, delta.Minutes())*100) / 100
		return ReactionResult{
			ReactionMinutes: &mins,
			SLABreached:     delta > sla,
		}
	}

	return ReactionResult{
		ReactionMinutes: nil,
		SLABreached:     now.Sub(ticketCreatedAt) > sla,
	}
}

// BuildSummary aggregates open counts, total counts, and SLA breach statistics per category and overall.
func BuildSummary(categories []Category, tickets []SummaryTicketInput, now time.Time) Summary {
	result := Summary{
		Categories: make([]CategorySummary, len(categories)),
	}

	catIndex := make(map[int64]int, len(categories))
	catSLA := make(map[int64]int, len(categories))
	for i, c := range categories {
		result.Categories[i] = CategorySummary{
			CategoryID:   c.ID,
			CategoryName: c.Name,
			SLAMinutes:   c.SLAMinutes,
		}
		catIndex[c.ID] = i
		catSLA[c.ID] = c.SLAMinutes
	}

	for _, t := range tickets {
		idx, ok := catIndex[t.CategoryID]
		if !ok {
			continue
		}

		result.Categories[idx].TotalCount++
		result.TotalTickets++

		if t.Status == StatusNew || t.Status == StatusInProgress {
			result.Categories[idx].OpenCount++
			result.TotalOpenCount++
		}

		reaction := CalculateReaction(t.CreatedAt, t.FirstAgentCommentAt, catSLA[t.CategoryID], now)
		if reaction.SLABreached {
			result.Categories[idx].BreachedCount++
			result.TotalBreachedCount++
		}
	}

	for i := range result.Categories {
		if result.Categories[i].TotalCount > 0 {
			result.Categories[i].BreachRate = float64(result.Categories[i].BreachedCount) / float64(result.Categories[i].TotalCount)
		}
	}

	if result.TotalTickets > 0 {
		result.TotalBreachRate = float64(result.TotalBreachedCount) / float64(result.TotalTickets)
	}

	return result
}
