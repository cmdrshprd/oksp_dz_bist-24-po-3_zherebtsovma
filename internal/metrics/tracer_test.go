package metrics

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestRequestDBTracer_CountsAndTimesQueries(t *testing.T) {
	var _ pgx.QueryTracer = RequestDBTracer{}

	ctx, stats := WithQueryStats(context.Background())
	if stats == nil {
		t.Fatal("expected non-nil QueryStats")
	}
	if got := StatsFromContext(ctx); got != stats {
		t.Fatalf("expected StatsFromContext(ctx) == stats, got %v", got)
	}

	tracer := RequestDBTracer{}
	for i := 0; i < 3; i++ {
		qCtx := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 1"})
		time.Sleep(1 * time.Millisecond)
		tracer.TraceQueryEnd(qCtx, nil, pgx.TraceQueryEndData{})
	}

	if got := stats.Count.Load(); got != 3 {
		t.Fatalf("expected Count == 3, got %d", got)
	}
	if got := stats.DurationNs.Load(); got <= 0 {
		t.Fatalf("expected DurationNs > 0, got %d", got)
	}
	if got := stats.DurationMs(); got <= 0 {
		t.Fatalf("expected DurationMs() > 0, got %v", got)
	}
}

func TestRequestDBTracer_NilStatsNoOp(t *testing.T) {
	ctx := context.Background()
	if got := StatsFromContext(ctx); got != nil {
		t.Fatalf("expected nil QueryStats, got %v", got)
	}

	tracer := RequestDBTracer{}
	qCtx := tracer.TraceQueryStart(ctx, nil, pgx.TraceQueryStartData{SQL: "SELECT 1"})
	tracer.TraceQueryEnd(qCtx, nil, pgx.TraceQueryEndData{})

	if got := StatsFromContext(qCtx); got != nil {
		t.Fatalf("expected nil QueryStats after TraceQueryStart, got %v", got)
	}
}
