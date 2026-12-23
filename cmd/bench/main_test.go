package main

import (
	"math"
	"testing"
)

func TestComputeStats_PercentilesAndAppTime(t *testing.T) {
	// Construct 20 samples where p50(total - db) != p50(total) - p50(db):
	// Group A (10 samples): totalMs = 10..19, dbMs = 9..18 -> appMs = 1.0 (queries = 2)
	// Group B (5 samples):  totalMs = 20..24, dbMs = 1..5  -> appMs = 19.0 (queries = 3)
	// Group C (5 samples):  totalMs = 25..29, dbMs = 20..24 -> appMs = 5.0 (queries = 5)
	//
	// Sorted totalMs: 10,11,...,29 -> p50 (10th, idx 9) = 19.0, p95 (19th, idx 18) = 28.0, max = 29.0
	// Sorted dbMs:    1..5, 9..18, 20..24 -> p50 (10th, idx 9) = 13.0
	// Notice p50(total) - p50(db) = 19.0 - 13.0 = 6.0
	// Sorted appMs:   1.0 (x10), 5.0 (x5), 19.0 (x5) -> p50 (10th, idx 9) = 1.0
	// Sorted queries: 2 (x10), 3 (x5), 5 (x5) -> p50 (10th, idx 9) = 2
	samples := make([]sample, 0, 20)
	for i := 0; i < 10; i++ {
		samples = append(samples, sample{
			totalMs: float64(10 + i),
			dbMs:    float64(9 + i),
			queries: 2,
		})
	}
	for i := 0; i < 5; i++ {
		samples = append(samples, sample{
			totalMs: float64(20 + i),
			dbMs:    float64(1 + i),
			queries: 3,
		})
	}
	for i := 0; i < 5; i++ {
		samples = append(samples, sample{
			totalMs: float64(25 + i),
			dbMs:    float64(20 + i),
			queries: 5,
		})
	}

	got := computeStats(samples)

	assertFloatEqual(t, "p50", got.p50, 19.0)
	assertFloatEqual(t, "p95", got.p95, 28.0)
	assertFloatEqual(t, "max", got.max, 29.0)
	assertFloatEqual(t, "dbP50", got.dbP50, 13.0)
	assertFloatEqual(t, "appP50", got.appP50, 1.0)
	if got.queries != 2 {
		t.Fatalf("expected queries=2, got %d", got.queries)
	}
}

func assertFloatEqual(t *testing.T, name string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("expected %s=%v, got %v", name, want, got)
	}
}
