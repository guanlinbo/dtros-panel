package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"go.opentelemetry.io/otel/trace/noop"
)

func TestRouter(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		status       int
		want         string
	}{
		{"GET", "/debug/pprof/", 404, "not_found"},
		{"GET", "/debug/pprof/profile", 404, "not_found"},
		{"GET", "/health/live", 200, "ok"}, {"GET", "/health/ready", 200, "ok"}, {"POST", "/health/live", 405, "method_not_allowed"}, {"GET", "/unknown", 404, "not_found"}, {"GET", "/metrics", 200, "go_goroutines"}, {"GET", "/health/ready", 503, "unavailable"}, {"GET", "/health/ready", 500, "internal_error"},
	} {
		h := New(slog.New(slog.NewTextHandler(io.Discard, nil)), noop.NewTracerProvider().Tracer("test"), func(ctx context.Context) error {
			if _, ok := ctx.Deadline(); !ok {
				t.Fatal("no deadline")
			}
			if tc.status == 500 {
				panic("private")
			}
			if tc.status == 503 {
				return context.Canceled
			}
			return nil
		})
		w := httptest.NewRecorder()
		req := httptest.NewRequest(tc.method, tc.path, nil)
		req.Header.Set("X-Request-ID", "forged")
		h.ServeHTTP(w, req)
		id := w.Header().Get("X-Request-ID")
		if w.Code != tc.status || id == "" || id == "forged" || !strings.Contains(w.Body.String(), tc.want) || strings.Contains(w.Body.String(), "private") {
			t.Errorf("%s %d %.100s", tc.path, w.Code, w.Body.String())
		}
	}
}
