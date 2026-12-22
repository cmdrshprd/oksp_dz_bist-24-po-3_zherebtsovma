package metrics

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
)

type statsKey struct{}
type startKey struct{}

// QueryStats tracks SQL query count and cumulative duration for a single request.
type QueryStats struct {
	Count      atomic.Int64
	DurationNs atomic.Int64
}

// DurationMs returns the total recorded query duration in milliseconds.
func (s *QueryStats) DurationMs() float64 {
	if s == nil {
		return 0
	}
	return float64(s.DurationNs.Load()) / float64(time.Millisecond)
}

// WithQueryStats attaches a fresh QueryStats collector to ctx and returns both.
func WithQueryStats(ctx context.Context) (context.Context, *QueryStats) {
	stats := &QueryStats{}
	return context.WithValue(ctx, statsKey{}, stats), stats
}

// StatsFromContext retrieves the QueryStats attached to ctx, or nil if absent.
func StatsFromContext(ctx context.Context) *QueryStats {
	if ctx == nil {
		return nil
	}
	stats, _ := ctx.Value(statsKey{}).(*QueryStats)
	return stats
}

// RequestDBTracer implements pgx.QueryTracer to measure per-request SQL query counts and timings.
type RequestDBTracer struct{}

// TraceQueryStart records the query start timestamp in ctx when QueryStats is attached.
func (RequestDBTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	if StatsFromContext(ctx) == nil {
		return ctx
	}
	return context.WithValue(ctx, startKey{}, time.Now())
}

// TraceQueryEnd increments query count and adds elapsed duration to the request's QueryStats.
func (RequestDBTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryEndData) {
	if ctx == nil {
		return
	}
	stats := StatsFromContext(ctx)
	start, ok := ctx.Value(startKey{}).(time.Time)
	if stats == nil || !ok {
		return
	}
	stats.Count.Add(1)
	stats.DurationNs.Add(time.Since(start).Nanoseconds())
}
