package tracing

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/trace"
)

// newTestOTELTracer returns an otelTracer backed by an SDK provider with no
// exporter and the W3C propagators that initOTELTracer installs.
func newTestOTELTracer(t *testing.T) *otelTracer {
	t.Helper()
	prev := otel.GetTextMapPropagator()
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{}, propagation.Baggage{},
	))
	provider := sdktrace.NewTracerProvider()
	t.Cleanup(func() {
		otel.SetTextMapPropagator(prev)
		_ = provider.Shutdown(context.Background())
	})
	return &otelTracer{tracer: provider.Tracer("test"), provider: provider, config: &Config{}}
}

func TestOTELTracer_InjectExtract_Carriers(t *testing.T) {
	tr := newTestOTELTracer(t)
	ctx, end := tr.StartExternalCall(context.Background(), "example.com", http.MethodGet)
	defer end()
	want := trace.SpanContextFromContext(ctx)
	require.True(t, want.IsValid())

	header := http.Header{}
	m := map[string]string{}
	hc := propagation.HeaderCarrier(http.Header{})
	carriers := []struct {
		name      string
		carrier   interface{}
		readTrace func() string
	}{
		{"http.Header", header, func() string { return header.Get("traceparent") }},
		{"map[string]string", m, func() string { return m["traceparent"] }},
		{"propagation.HeaderCarrier", hc, func() string { return hc.Get("traceparent") }},
	}

	for _, c := range carriers {
		t.Run(c.name, func(t *testing.T) {
			tr.InjectContext(ctx, c.carrier)
			traceparent := c.readTrace()
			assert.Contains(t, traceparent, want.TraceID().String())
			assert.Contains(t, traceparent, want.SpanID().String())

			got := trace.SpanContextFromContext(tr.ExtractContext(context.Background(), c.carrier))
			assert.Equal(t, want.TraceID(), got.TraceID())
			assert.Equal(t, want.SpanID(), got.SpanID())
			assert.True(t, got.IsRemote())
		})
	}
}

func TestOTELTracer_InjectContext_IgnoresUnknownCarriers(t *testing.T) {
	tr := newTestOTELTracer(t)
	ctx, end := tr.StartSegment(context.Background(), "seg")
	defer end()
	assert.NotPanics(t, func() {
		tr.InjectContext(ctx, nil)
		tr.InjectContext(ctx, "not a carrier")
		tr.InjectContext(ctx, http.Header(nil))
	})
	assert.Equal(t, context.Background(), tr.ExtractContext(context.Background(), 42))
}
