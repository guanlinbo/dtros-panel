package observability

import (
	"context"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/sdk/resource"
	"go.opentelemetry.io/otel/sdk/trace"
)

func Provider(ctx context.Context, name string, enabled bool) (*trace.TracerProvider, error) {
	opts := []trace.TracerProviderOption{trace.WithResource(resource.NewSchemaless(attribute.String("service.name", name)))}
	if enabled {
		exp, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, err
		}
		opts = append(opts, trace.WithBatcher(exp))
	} else {
		opts = append(opts, trace.WithSampler(trace.NeverSample()))
	}
	return trace.NewTracerProvider(opts...), nil
}
