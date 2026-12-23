package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestNewPprofMux(t *testing.T) {
	mux := newPprofMux()

	t.Run("index", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for /debug/pprof/, got %d", rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "profile") {
			t.Fatalf("expected index body to mention profile, got %q", rec.Body.String())
		}
	})

	t.Run("cmdline", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/debug/pprof/cmdline", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200 OK for /debug/pprof/cmdline, got %d", rec.Code)
		}
	})
}
