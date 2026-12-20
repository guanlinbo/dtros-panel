package diagnostics

import (
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestHandler(t *testing.T) {
	h := Handler()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/debug/pprof/", nil))
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), "goroutine") {
		t.Fatalf("index %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("POST", "http://localhost/debug/pprof/symbol", nil))
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST got %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "http://localhost/metrics", nil))
	if rec.Code != 404 {
		t.Fatalf("unrelated path got %d", rec.Code)
	}
}

func TestStart(t *testing.T) {
	log := slog.New(slog.DiscardHandler)
	stop, err := Start(log, "")
	if err != nil || stop(t.Context()) != nil {
		t.Fatal("disabled start failed")
	}
	if _, err = Start(log, "0.0.0.0:0"); err == nil {
		t.Fatal("wildcard listener accepted")
	}
	stop, err = Start(log, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	if err = stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestGuard(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	h := guarded(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/hold" {
			close(started)
			<-release
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	request := func(target, origin string) int {
		r := httptest.NewRequest("GET", target, nil)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, v := range []string{"0", "61", "-1", "NaN", "1.5", "", "1&seconds=30", "99999999999", "%zz"} {
		if got := request("http://localhost/debug/pprof/profile?seconds="+v, ""); got != 400 {
			t.Errorf("%s got %d", v, got)
		}
	}
	if request("http://other.example/", "") != 403 || request("http://localhost/", "https://other.example") != 403 {
		t.Fatal("origin or host")
	}
	if request("http://[::1]:6060/?seconds=60", "") != 204 || request("http://localhost/?seconds=1", "") != 204 {
		t.Fatal("boundary")
	}
	done := make(chan int, 1)
	go func() { done <- request("http://127.0.0.1/hold", "") }()
	<-started
	code := request("http://localhost/", "")
	close(release)
	if code != 429 || <-done != 204 || request("http://localhost/", "") != 204 {
		t.Fatal("concurrent sampling")
	}
	w := httptest.NewRecorder()
	Handler().ServeHTTP(w, httptest.NewRequest("GET", "http://localhost/debug/pprof/cmdline", nil))
	if w.Code != 404 {
		t.Fatal("cmdline exposed")
	}
}
