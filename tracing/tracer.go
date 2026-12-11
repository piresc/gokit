package tracing

import (
	"context"
	"net/http"
)

type Tracer interface {
	StartHTTPRequest(r *http.Request) (context.Context, HTTPTransaction)
	StartExternalCall(ctx context.Context, host, method string) (context.Context, func())
	StartMessage(ctx context.Context, topic, operation string) (context.Context, func())
	StartDatabase(ctx context.Context, operation, table string) (context.Context, func())
	StartSegment(ctx context.Context, name string) (context.Context, func())
	// InjectContext writes the trace context of ctx into carrier, which may
	// be an http.Header, a map[string]string or a
	// propagation.TextMapCarrier.
	InjectContext(ctx context.Context, carrier interface{})
	// ExtractContext reads a trace context from carrier (same types as
	// InjectContext) into ctx.
	ExtractContext(ctx context.Context, carrier interface{}) context.Context
	IsEnabled() bool
	ShouldTrace(path string) bool
	Shutdown(ctx context.Context) error
}

type HTTPTransaction interface {
	Context() context.Context
	SetName(name string)
	AddAttribute(key, value string)
	AddError(err error)
	End()
}

type Config struct {
	Enabled        bool
	ServiceName    string
	SampleRate     float64
	ExcludePaths   []string
	Exporter       string
	OTLPEndpoint   string
	NoOpForTesting bool
}

func NewTracer(cfg *Config) (Tracer, error) {
	if cfg == nil {
		return NewNoOpTracer(), nil
	}

	if !cfg.Enabled || cfg.NoOpForTesting || cfg.Exporter == ExporterNoop {
		return NewNoOpTracer(), nil
	}

	return initOTELTracer(cfg)
}
