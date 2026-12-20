package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	coltrace "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"

	"dtros.panel/backend/internal/platform/httpapi"
	"dtros.panel/backend/internal/platform/observability"
)

// TestTraceExport 以本地 OTLP HTTP 接收端解码导出的 span，验证上游链路接续、路由命名和属性。
func TestTraceExport(t *testing.T) {
	var mu sync.Mutex
	var spans []*tracepb.Span
	var service string
	receiver := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req coltrace.ExportTraceServiceRequest
		if r.URL.Path != "/v1/traces" || r.Header.Get("Content-Type") != "application/x-protobuf" || proto.Unmarshal(body, &req) != nil {
			http.Error(w, "bad request", 400)
			return
		}
		mu.Lock()
		for _, rs := range req.ResourceSpans {
			for _, a := range rs.Resource.Attributes {
				if a.Key == "service.name" {
					service = a.Value.GetStringValue()
				}
			}
			for _, ss := range rs.ScopeSpans {
				spans = append(spans, ss.Spans...)
			}
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/x-protobuf")
		_, _ = w.Write(nil)
	}))
	defer receiver.Close()
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", receiver.URL)
	tp, err := observability.Provider(t.Context(), "api", true)
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.New(slog.New(slog.DiscardHandler), tp.Tracer("api"), func(context.Context) error { return nil })
	req := httptest.NewRequest("GET", "/health/live", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	h.ServeHTTP(httptest.NewRecorder(), req)
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/missing", nil))
	if err = tp.ForceFlush(t.Context()); err != nil {
		t.Fatal(err)
	}
	_ = tp.Shutdown(t.Context())
	mu.Lock()
	defer mu.Unlock()
	if service != "api" || len(spans) != 2 {
		t.Fatalf("service %q, %d spans", service, len(spans))
	}
	live, missing := spans[0], spans[1]
	if live.Name != "/health/live" || live.Kind != tracepb.Span_SPAN_KIND_SERVER {
		t.Fatalf("span %s kind %v", live.Name, live.Kind)
	}
	if got := string(live.TraceId); got != string([]byte{0x4b, 0xf9, 0x2f, 0x35, 0x77, 0xb3, 0x4d, 0xa6, 0xa3, 0xce, 0x92, 0x9d, 0x0e, 0x0e, 0x47, 0x36}) {
		t.Fatalf("trace id not continued: %x", live.TraceId)
	}
	if string(live.ParentSpanId) != string([]byte{0x00, 0xf0, 0x67, 0xaa, 0x0b, 0xa9, 0x02, 0xb7}) {
		t.Fatalf("parent %x", live.ParentSpanId)
	}
	attrs := map[string]string{}
	for _, a := range live.Attributes {
		attrs[a.Key] = a.Value.String()
	}
	if attrs["http.route"] == "" || attrs["http.response.status_code"] == "" || attrs["http.request.method"] == "" || attrs["dtros.request_id"] == "" {
		t.Fatalf("attributes %v", attrs)
	}
	if missing.Name != "unmatched" || len(missing.ParentSpanId) != 0 || string(missing.TraceId) == string(live.TraceId) {
		t.Fatalf("unmatched span %s parent %x", missing.Name, missing.ParentSpanId)
	}
}
