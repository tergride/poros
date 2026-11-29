package probe

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// httpsSpeedServer stands for the speed test of Cloudflare; refuse makes it answer 403 to everything.
func httpsSpeedServer(t *testing.T, refuse bool) {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case refuse:
			http.Error(w, "no", http.StatusForbidden)
		case r.URL.Path == "/__down":
			chunk := make([]byte, 64<<10)
			for range 64 {
				if _, err := w.Write(chunk); err != nil {
					return
				}
			}
		case r.URL.Path == "/__up":
			_, _ = io.Copy(io.Discard, r.Body)
		}
	}))
	t.Cleanup(server.Close)
	down, up := httpsDownURL, httpsUpURL
	httpsDownURL, httpsUpURL = server.URL+"/__down", server.URL+"/__up"
	t.Cleanup(func() { httpsDownURL, httpsUpURL = down, up })
}

// Where no server of speedtest.net answers, the full speed test measures both directions over HTTPS; a server that
// lets nothing through fails the test rather than measure nothing.
func TestHTTPSSpeedTest(t *testing.T) {
	var dialer net.Dialer
	httpsSpeedServer(t, false)
	res := new(SpeedTestResult)
	if err := httpsSpeedTest(t.Context(), dialer.DialContext, res, true, true, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if res.DlBytes == 0 || res.UlBytes == 0 || !strings.HasSuffix(res.DlSpeed, "bps") || !strings.HasSuffix(res.UlSpeed, "bps") {
		t.Errorf("both directions measured: %+v", res)
	}

	httpsSpeedServer(t, true)
	res = new(SpeedTestResult)
	if err := httpsSpeedTest(t.Context(), dialer.DialContext, res, true, false, 300*time.Millisecond); err == nil || !strings.Contains(err.Error(), "403") {
		t.Errorf("a server that refuses: %v, %+v", err, res)
	}
}
