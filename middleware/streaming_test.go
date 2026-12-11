package middleware_test

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/piresc/gokit/middleware"
	"github.com/piresc/gokit/tracing"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// traceAll is a no-op tracer that traces every path, so TracingHandler wraps
// the ResponseWriter.
type traceAll struct{ *tracing.NoOpTracer }

func (traceAll) ShouldTrace(string) bool { return true }

// streamingHandler writes one line, flushes it through the http.Flusher type
// check, and holds the response open until release is closed (or 3s pass).
// It reports what it could reach on the writer through checks.
func streamingHandler(release <-chan struct{}, checks chan<- error) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		f, ok := w.(http.Flusher)
		if !ok {
			checks <- assert.AnError
			return
		}
		checks <- http.NewResponseController(w).SetWriteDeadline(time.Now().Add(time.Minute))
		_, _ = w.Write([]byte(": ping\n"))
		f.Flush()
		select {
		case <-release:
		case <-time.After(3 * time.Second):
		}
		_, _ = w.Write([]byte("data: done\n"))
	})
}

// firstLineWithin reads the first line of the response body, failing the
// test if it takes longer than wait.
func firstLineWithin(t *testing.T, resp *http.Response, wait time.Duration) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(resp.Body).ReadString('\n')
		got <- line
	}()
	select {
	case line := <-got:
		return line
	case <-time.After(wait):
		t.Fatalf("first line not received within %s: the middleware held back the flush", wait)
		return ""
	}
}

func TestTracingHandler_FlushesStreamingResponses(t *testing.T) {
	mw := middleware.NewMiddleware(nil, traceAll{&tracing.NoOpTracer{}})
	release := make(chan struct{})
	checks := make(chan error, 1)

	srv := httptest.NewServer(mw.TracingHandler()(streamingHandler(release, checks)))
	defer srv.Close()
	defer close(release) // before srv.Close, which waits for the handler

	resp, err := http.Get(srv.URL + "/stream")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.NoError(t, <-checks, "writer must expose Flush and, through Unwrap, SetWriteDeadline")
	assert.Equal(t, ": ping\n", firstLineWithin(t, resp, time.Second))
}
