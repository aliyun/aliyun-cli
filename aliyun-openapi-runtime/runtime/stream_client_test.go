package runtime

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// The streaming client must reuse the SDK transport so the response-header
// timeout still fires when the server never sends headers.
func TestStreamHTTPClientHeaderWaitTimesOut(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	transport := &http.Transport{ResponseHeaderTimeout: 100 * time.Millisecond}
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := newStreamHTTPClient().Call(req, transport)
	elapsed := time.Since(start)
	if resp != nil {
		resp.Body.Close()
	}
	if err == nil {
		t.Fatal("expected header-wait timeout, got nil error")
	}
	if elapsed >= 300*time.Millisecond {
		t.Errorf("header wait not bounded by transport timeout: took %s", elapsed)
	}
}

// After headers arrive the body must be delivered in full even if the stream
// runs longer than the read timeout; the streaming client installs no overall
// deadline, so the response-header timeout must not truncate the body.
func TestStreamHTTPClientBodyNotTruncated(t *testing.T) {
	const chunks = 6
	const chunk = "data: x\n\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		w.(http.Flusher).Flush()
		for i := 0; i < chunks; i++ {
			time.Sleep(150 * time.Millisecond)
			io.WriteString(w, chunk)
			w.(http.Flusher).Flush()
		}
	}))
	defer srv.Close()

	// 100ms header wait; body streams for ~900ms, far beyond it.
	transport := &http.Transport{ResponseHeaderTimeout: 100 * time.Millisecond}
	req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	resp, err := newStreamHTTPClient().Call(req, transport)
	if err != nil {
		t.Fatalf("unexpected error before body: %v", err)
	}
	body, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("reading body: %v", err)
	}
	if got, want := strings.Count(string(body), "data: x"), chunks; got != want {
		t.Errorf("body truncated: got %d chunks, want %d", got, want)
	}
	if elapsed < 100*time.Millisecond {
		t.Errorf("stream finished too fast to prove truncation protection: %s", elapsed)
	}
}
