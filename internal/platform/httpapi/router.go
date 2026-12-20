package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/trace"

	"dtros.panel/backend/internal/support"
)

type response struct {
	Code      string `json:"code"`
	RequestID string `json:"request_id"`
}

func reply(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(response{code, w.Header().Get("X-Request-ID")})
}

func New(log *slog.Logger, tracer trace.Tracer, ready func(context.Context) error, APIs ...interface{ Mount(chi.Router) }) http.Handler {
	registry := prometheus.NewRegistry()
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "dtros_http_duration_seconds", Help: "HTTP request duration by route."}, []string{"route"})
	registry.MustRegister(duration, collectors.NewGoCollector(), collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}))
	for _, api := range APIs {
		if c, ok := api.(interface{ Collector() prometheus.Collector }); ok {
			registry.MustRegister(c.Collector())
		}
	}
	// 按 W3C Trace Context 接续上游链路。外部传入的 trace ID 只用于关联，不参与授权。
	propagator := propagation.TraceContext{}
	r := chi.NewRouter()
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := rand.Text()
			w.Header().Set("X-Request-ID", id)
			w.Header().Set("Cache-Control", "no-store")
			start := time.Now()
			parent := propagator.Extract(r.Context(), propagation.HeaderCarrier(r.Header))
			ctx, span := tracer.Start(parent, "http", trace.WithSpanKind(trace.SpanKindServer),
				trace.WithAttributes(attribute.String("http.request.method", r.Method)))
			defer span.End()
			wrapped := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
			defer func() {
				if recover() != nil {
					log.Error("handler panic", "request_id", id)
					if wrapped.Status() == 0 {
						reply(wrapped, 500, "internal_error")
					}
				}
				route := chi.RouteContext(ctx).RoutePattern()
				if route == "" {
					route = "unmatched"
				}
				status := wrapped.Status()
				span.SetName(route)
				span.SetAttributes(attribute.String("http.route", route), attribute.Int("http.response.status_code", status), attribute.String("dtros.request_id", id))
				if status >= 500 {
					span.SetStatus(codes.Error, http.StatusText(status))
				}
				duration.WithLabelValues(route).Observe(time.Since(start).Seconds())
				if status >= 400 {
					attrs := []any{"request_id", id, "route", route, "status", status}
					if sc := span.SpanContext(); sc.IsSampled() {
						attrs = append(attrs, "trace_id", sc.TraceID().String())
					}
					log.Warn("request failed", attrs...)
				}
			}()
			next.ServeHTTP(wrapped, r.WithContext(ctx))
		})
	})
	// 全局请求体上限 1 MiB，仅附件上传放宽到附件上限，处理函数内再按业务上限截断。
	r.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			limit := int64(1 << 20)
			if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/attachments") {
				limit = support.MaxAttachment + 1
			}
			r.Body = http.MaxBytesReader(w, r.Body, limit)
			next.ServeHTTP(w, r)
		})
	})
	r.Get("/health/live", func(w http.ResponseWriter, _ *http.Request) { reply(w, 200, "ok") })
	r.Get("/health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if ready(ctx) != nil {
			reply(w, 503, "unavailable")
			return
		}
		reply(w, 200, "ok")
	})
	r.Get("/metrics", promhttp.HandlerFor(registry, promhttp.HandlerOpts{}).ServeHTTP)
	for _, api := range APIs {
		api.Mount(r)
	}
	r.NotFound(func(w http.ResponseWriter, _ *http.Request) { reply(w, 404, "not_found") })
	r.MethodNotAllowed(func(w http.ResponseWriter, _ *http.Request) { reply(w, 405, "method_not_allowed") })
	return r
}
