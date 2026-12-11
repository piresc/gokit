package metrics

import (
	"bufio"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestHTTPMiddleware_FlushesStreamingResponses(t *testing.T) {
	m, err := NewMetrics("test-service", "")
	require.NoError(t, err)

	release := make(chan struct{})
	checks := make(chan error, 1)

	handler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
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
	})

	srv := httptest.NewServer(m.HTTPMiddleware()(handler))
	defer srv.Close()
	defer close(release) // before srv.Close, which waits for the handler

	resp, err := http.Get(srv.URL + "/stream")
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	require.NoError(t, <-checks, "writer must expose Flush and, through Unwrap, SetWriteDeadline")

	got := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(resp.Body).ReadString('\n')
		got <- line
	}()
	select {
	case line := <-got:
		assert.Equal(t, ": ping\n", line)
	case <-time.After(time.Second):
		t.Fatal("first line not received within 1s: the middleware held back the flush")
	}
}

func TestResponseWriter_FlushWithoutFlusherIsNoop(t *testing.T) {
	rw := newResponseWriter(struct{ http.ResponseWriter }{httptest.NewRecorder()})
	assert.NotPanics(t, rw.Flush)
}
