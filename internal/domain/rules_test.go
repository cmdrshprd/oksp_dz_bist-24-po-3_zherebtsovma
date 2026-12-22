package domain

import (
	"encoding/json"
	"errors"
	"math"
	"strings"
	"testing"
	"time"
)

func TestStatusTransition_Allowed(t *testing.T) {
	allowed := []struct {
		from TicketStatus
		to   TicketStatus
	}{
		{StatusNew, StatusInProgress},
		{StatusInProgress, StatusClosed},
	}

	for _, tc := range allowed {
		if err := ValidateStatusTransition(tc.from, tc.to); err != nil {
			t.Fatalf("expected transition %q -> %q to succeed, got %v", tc.from, tc.to, err)
		}
	}
}

func TestStatusTransition_Forbidden(t *testing.T) {
	forbidden := []struct {
		from TicketStatus
		to   TicketStatus
	}{
		{StatusNew, StatusClosed},
		{StatusInProgress, StatusNew},
		{StatusClosed, StatusInProgress},
		{StatusClosed, StatusNew},
		{StatusNew, StatusNew},
		{StatusInProgress, StatusInProgress},
		{StatusClosed, StatusClosed},
	}

	for _, tc := range forbidden {
		err := ValidateStatusTransition(tc.from, tc.to)
		if !errors.Is(err, ErrInvalidTransition) {
			t.Fatalf("expected ErrInvalidTransition for %q -> %q, got %v", tc.from, tc.to, err)
		}
	}
}

func TestComments_AllowedInProgress(t *testing.T) {
	if err := CanAddComment(StatusInProgress); err != nil {
		t.Fatalf("expected comments to be allowed in_progress, got %v", err)
	}
}

func TestComments_ForbiddenInNewAndClosed(t *testing.T) {
	for _, status := range []TicketStatus{StatusNew, StatusClosed} {
		err := CanAddComment(status)
		if !errors.Is(err, ErrCommentsNotAllowed) {
			t.Fatalf("expected ErrCommentsNotAllowed for status %q, got %v", status, err)
		}
	}
}

func TestReaction_WithinSLA(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	reply := created.Add(30 * time.Minute)
	now := created.Add(2 * time.Hour)

	res := CalculateReaction(created, &reply, 60, now)
	if res.ReactionMinutes == nil || *res.ReactionMinutes != 30.0 {
		t.Fatalf("expected ReactionMinutes=30.0, got %v", res.ReactionMinutes)
	}
	if res.SLABreached {
		t.Fatalf("expected SLABreached=false, got true")
	}
}

func TestReaction_ExactSLABoundaryNotBreached(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	exact := created.Add(60 * time.Minute)
	justOver := exact.Add(time.Nanosecond)
	now := created.Add(2 * time.Hour)

	resExact := CalculateReaction(created, &exact, 60, now)
	if resExact.ReactionMinutes == nil || *resExact.ReactionMinutes != 60.0 {
		t.Fatalf("expected ReactionMinutes=60.0 at boundary, got %v", resExact.ReactionMinutes)
	}
	if resExact.SLABreached {
		t.Fatalf("expected SLABreached=false at exact SLA boundary, got true")
	}

	resOver := CalculateReaction(created, &justOver, 60, now)
	if !resOver.SLABreached {
		t.Fatalf("expected SLABreached=true at +60m+1ns, got false")
	}
}

func TestReaction_BreachedSLAAndRounding(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	reply := created.Add(61*time.Minute + 20*time.Second)
	now := created.Add(2 * time.Hour)

	res := CalculateReaction(created, &reply, 60, now)
	if res.ReactionMinutes == nil || *res.ReactionMinutes != 61.33 {
		t.Fatalf("expected ReactionMinutes=61.33, got %v", res.ReactionMinutes)
	}
	if !res.SLABreached {
		t.Fatalf("expected SLABreached=true, got false")
	}
}

func TestReaction_NegativeDeltaClampedToZero(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)
	replyBefore := created.Add(-5 * time.Minute)
	now := created.Add(1 * time.Hour)

	res := CalculateReaction(created, &replyBefore, 60, now)
	if res.ReactionMinutes == nil || *res.ReactionMinutes != 0 {
		t.Fatalf("expected ReactionMinutes=0 for negative delta, got %v", res.ReactionMinutes)
	}
	if res.SLABreached {
		t.Fatalf("expected SLABreached=false for negative delta, got true")
	}
}

func TestReaction_IgnoresClientComments(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	comments := []Comment{
		{ID: 1, AuthorRole: RoleClient, CreatedAt: created.Add(5 * time.Minute)},
		{ID: 2, AuthorRole: RoleAgent, CreatedAt: created.Add(40 * time.Minute)},
		{ID: 3, AuthorRole: RoleAgent, CreatedAt: created.Add(20 * time.Minute)},
	}

	first := FindFirstAgentCommentTime(comments)
	expected := created.Add(20 * time.Minute)
	if first == nil || !first.Equal(expected) {
		t.Fatalf("expected first agent comment time %v, got %v", expected, first)
	}

	onlyClient := []Comment{
		{ID: 1, AuthorRole: RoleClient, CreatedAt: created.Add(5 * time.Minute)},
	}
	if got := FindFirstAgentCommentTime(onlyClient); got != nil {
		t.Fatalf("expected nil when only client comments exist, got %v", got)
	}
}

func TestReaction_NoAgentReplyBeforeAndAfterSLA(t *testing.T) {
	created := time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC)

	resBefore := CalculateReaction(created, nil, 60, created.Add(45*time.Minute))
	if resBefore.ReactionMinutes != nil {
		t.Fatalf("expected nil ReactionMinutes before reply, got %v", *resBefore.ReactionMinutes)
	}
	if resBefore.SLABreached {
		t.Fatalf("expected SLABreached=false at 45m with 60m SLA, got true")
	}

	resAfter := CalculateReaction(created, nil, 60, created.Add(61*time.Minute))
	if resAfter.ReactionMinutes != nil {
		t.Fatalf("expected nil ReactionMinutes after SLA without reply, got %v", *resAfter.ReactionMinutes)
	}
	if !resAfter.SLABreached {
		t.Fatalf("expected SLABreached=true at 61m with 60m SLA, got false")
	}
}

func TestBuildSummary_AggregatesAndEmptyCategory(t *testing.T) {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	categories := []Category{
		{ID: 1, Name: "Billing", SLAMinutes: 60},
		{ID: 2, Name: "Access", SLAMinutes: 30},
	}

	replyWithinSLA := now.Add(-50 * time.Minute)
	replyBreached := now.Add(-10 * time.Minute)

	tickets := []SummaryTicketInput{
		// new, unbreached (created 20m ago, SLA 60m, no agent reply yet)
		{CategoryID: 1, Status: StatusNew, CreatedAt: now.Add(-20 * time.Minute), FirstAgentCommentAt: nil},
		// in_progress, breached (created 90m ago, agent replied 80m after creation)
		{CategoryID: 1, Status: StatusInProgress, CreatedAt: now.Add(-90 * time.Minute), FirstAgentCommentAt: &replyBreached},
		// closed, unbreached (created 80m ago, agent replied 30m after creation)
		{CategoryID: 1, Status: StatusClosed, CreatedAt: now.Add(-80 * time.Minute), FirstAgentCommentAt: &replyWithinSLA},
	}

	summary := BuildSummary(categories, tickets, now)
	if len(summary.Categories) != 2 {
		t.Fatalf("expected 2 categories, got %d", len(summary.Categories))
	}

	c1 := summary.Categories[0]
	if c1.CategoryID != 1 || c1.CategoryName != "Billing" || c1.SLAMinutes != 60 {
		t.Fatalf("unexpected category 1 metadata: %+v", c1)
	}
	if c1.OpenCount != 2 || c1.TotalCount != 3 || c1.BreachedCount != 1 {
		t.Fatalf("unexpected category 1 counts: %+v", c1)
	}
	if math.Abs(c1.BreachRate-(1.0/3.0)) > 1e-9 {
		t.Fatalf("expected category 1 BreachRate=%v, got %v", 1.0/3.0, c1.BreachRate)
	}

	c2 := summary.Categories[1]
	if c2.OpenCount != 0 || c2.TotalCount != 0 || c2.BreachedCount != 0 || c2.BreachRate != 0 {
		t.Fatalf("expected empty category 2 to have zero counts and rate, got %+v", c2)
	}

	if summary.TotalOpenCount != 2 || summary.TotalTickets != 3 || summary.TotalBreachedCount != 1 {
		t.Fatalf("unexpected summary totals: %+v", summary)
	}
	if math.Abs(summary.TotalBreachRate-(1.0/3.0)) > 1e-9 {
		t.Fatalf("expected TotalBreachRate=%v, got %v", 1.0/3.0, summary.TotalBreachRate)
	}

	emptySummary := BuildSummary(categories, nil, now)
	if emptySummary.TotalTickets != 0 || emptySummary.TotalBreachRate != 0 {
		t.Fatalf("expected 0 total tickets and 0 TotalBreachRate, got %+v", emptySummary)
	}
}

func TestUser_PasswordHashOmittedFromJSON(t *testing.T) {
	u := User{
		ID:           1,
		Email:        "agent@example.com",
		PasswordHash: "secret-salt:secret-hash",
		FullName:     "Agent Smith",
		Role:         RoleAgent,
		CreatedAt:    time.Date(2026, 12, 22, 10, 0, 0, 0, time.UTC),
	}

	raw, err := json.Marshal(u)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	s := string(raw)
	if strings.Contains(s, "secret-salt") || strings.Contains(s, "password_hash") || strings.Contains(s, "PasswordHash") {
		t.Fatalf("password hash leaked in JSON output: %s", s)
	}
}
