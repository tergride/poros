package probe

import (
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

type timedResponse struct {
	io.Reader
	closed bool
}

func (r *timedResponse) RoundTrip(*http.Request) (*http.Response, error) {
	time.Sleep(63 * time.Millisecond)
	return &http.Response{StatusCode: http.StatusOK, Body: r}, nil
}

func (r *timedResponse) Close() error {
	time.Sleep(100 * time.Millisecond)
	r.closed = true
	return nil
}

func TestURLTestStopsAtResponseHeaders(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		response := &timedResponse{Reader: http.NoBody}
		elapsed, err := urlTest(t.Context(), &http.Client{Transport: response}, "http://test.example/", time.Second)
		if err != nil || elapsed != 63*time.Millisecond || !response.closed {
			t.Fatalf("delay %v, closed %t, error %v", elapsed, response.closed, err)
		}
	})
}

func TestURLTestCountsARedirectAsAnAnswer(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		http.Redirect(w, r, "/again", http.StatusFound)
	}))
	defer server.Close()
	if _, err := urlTest(t.Context(), server.Client(), server.URL, time.Second); err != nil || requests.Load() != 1 {
		t.Fatalf("got %d requests, error %v", requests.Load(), err)
	}
}
