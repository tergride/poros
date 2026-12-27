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
	if err := httpsSpeedTest(t.Context(), dialer.DialContext, res, true, false, 300*time.Millisecond); err == nil || err.Error() != "download returned HTTP 403" {
		t.Errorf("a server that refuses: %v, %+v", err, res)
	}
	res = new(SpeedTestResult)
	if err := httpsSpeedTest(t.Context(), dialer.DialContext, res, false, true, time.Second); err == nil || err.Error() != "upload returned HTTP 403" || res.UlSpeed != "" {
		t.Errorf("a rejected upload reported a speed: %v, %+v", err, res)
	}
}

func TestSimpleDownloadNeedsUsableContent(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/empty":
			w.WriteHeader(http.StatusNoContent)
		case "/partial":
			w.Header().Set("Content-Length", "100")
			_, _ = io.WriteString(w, "truncated")
		default:
			http.Error(w, "refused", http.StatusForbidden)
		}
	}))
	defer server.Close()
	var dialer net.Dialer
	for _, path := range []string{"/empty", "/partial", "/refused"} {
		res := new(SpeedTestResult)
		if err := simpleDownloadTest(t.Context(), dialer.DialContext, res, server.URL+path, 2*time.Second); err == nil || res.DlSpeed != "" {
			t.Errorf("%s reported a speed: %+v, %v", path, res, err)
		}
	}
}

func TestSimpleDownloadKeepsURLPrivate(t *testing.T) {
	file := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Referer() != "" {
			t.Error("redirect forwarded the download URL")
		}
		if r.URL.Path == "/loop" {
			http.Redirect(w, r, "/loop?key=private", http.StatusFound)
			return
		}
		if r.URL.Path == "/broken" {
			w.Header().Set("Location", "/%zz?key=private")
			w.WriteHeader(http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, "ok")
	}))
	defer file.Close()
	start := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, file.URL+r.URL.Path, http.StatusFound)
	}))
	defer start.Close()
	var dialer net.Dialer
	res := new(SpeedTestResult)
	if err := simpleDownloadTest(t.Context(), dialer.DialContext, res, start.URL+"/file?key=private", 2*time.Second); err != nil || res.DlBytes != 2 {
		t.Fatal("redirected download failed", err)
	}
	err := simpleDownloadTest(t.Context(), dialer.DialContext, new(SpeedTestResult), start.URL+"/loop?key=private", 2*time.Second)
	if err == nil || !strings.Contains(err.Error(), "10 redirects") || strings.Contains(err.Error(), "private") {
		t.Fatal("redirect limit failed or disclosed the URL")
	}
	res = new(SpeedTestResult)
	err = simpleDownloadTest(t.Context(), dialer.DialContext, res, start.URL+"/broken", 2*time.Second)
	if err == nil || res.Error == nil || strings.Contains(err.Error(), "private") || strings.Contains(res.Error.Error(), "private") {
		t.Fatal("invalid redirect succeeded or disclosed its Location")
	}
}
