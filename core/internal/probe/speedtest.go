package probe

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"PorosCore/internal/httperr"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/service"
)

var SpTQuerier SpeedTestResultQuerier
var CountryResults resultBuffer[SpeedTestResult]

const speedtestSampleInterval = 50 * time.Millisecond

type SpeedTestResult struct {
	Tag           string
	DlSpeed       string
	UlSpeed       string
	Latency       int32
	ServerName    string
	ServerCountry string
	Error         error
	Cancelled     bool
	DlBytes       int64 // credited to per-config traffic stats
	UlBytes       int64
}

type SpeedTestResultQuerier struct {
	isRunning bool
	current   SpeedTestResult
	mu        sync.RWMutex
}

func (s *SpeedTestResultQuerier) Result() (SpeedTestResult, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current, s.isRunning
}

func (s *SpeedTestResultQuerier) storeResult(result *SpeedTestResult) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.current = *result
}

func (s *SpeedTestResultQuerier) setIsRunning(isRunning bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.isRunning = isRunning
}

// The sampling loop reads the total mid-copy, which a bytes.Buffer cannot serve safely.
type countingWriter struct{ n atomic.Int64 }

func (w *countingWriter) Write(p []byte) (int, error) {
	w.n.Add(int64(len(p)))
	return len(p), nil
}

func countryTest(ctx context.Context, dialer func(ctx context.Context, network string, address string) (net.Conn, error), res *SpeedTestResult) error {
	srv, closeClient, err := getSpeedtestServer(ctx, dialer)
	if err != nil {
		return httperr.Request(err)
	}
	defer closeClient()
	res.ServerName = srv.Name
	res.ServerCountry = srv.Country
	res.Latency = int32(srv.Latency.Milliseconds())
	return nil
}

func BatchSpeedTest(ctx context.Context, i Box, outboundTags []string, testDl, testUl bool, simpleDL bool, simpleAddress string, timeout time.Duration, countryOnly bool, countryConcurrency int32) []*SpeedTestResult {
	outbounds := service.FromContext[adapter.OutboundManager](i.Context())
	results := make([]*SpeedTestResult, 0, len(outboundTags))
	var queuer chan struct{}
	wg := &sync.WaitGroup{}
	if countryOnly {
		if countryConcurrency <= 0 {
			countryConcurrency = 5
		}
		queuer = make(chan struct{}, countryConcurrency)
	}

	for _, tag := range outboundTags {
		// A plain `break` here would leave the select, not the loop.
		if ctx.Err() != nil {
			break
		}

		res := new(SpeedTestResult)
		res.Tag = tag
		results = append(results, res)

		outbound, exists := outbounds.Outbound(tag)
		if !exists {
			// Report rather than panic: a tag can vanish between building the box and testing.
			res.Error = fmt.Errorf("no outbound with tag %s found", tag)
			if countryOnly {
				CountryResults.AddResult(res)
			}
			continue
		}

		if countryOnly {
			select {
			case <-ctx.Done():
				res.Cancelled = true
				continue
			case queuer <- struct{}{}:
			}
			wg.Add(1)
			go func(res *SpeedTestResult, tag string, outbound adapter.Outbound) {
				defer func() { <-queuer }()
				defer wg.Done()
				if ctx.Err() != nil {
					res.Cancelled = true
					return
				}
				dial, closeDial, err := speedDialer(ctx, i, tag, outbound)
				if err == nil {
					err = countryTest(ctx, dial, res)
					closeDial()
				}
				if err != nil && !errors.Is(err, context.Canceled) {
					res.Error = err
				}
				CountryResults.AddResult(res)
			}(res, tag, outbound)
			continue
		}
		dial, closeDial, err := speedDialer(ctx, i, tag, outbound)
		if err == nil {
			if simpleDL {
				err = simpleDownloadTest(ctx, dial, res, simpleAddress, timeout)
			} else {
				err = speedTestWithDialer(ctx, dial, res, testDl, testUl, timeout)
			}
			closeDial()
		}
		if err != nil && !errors.Is(err, context.Canceled) {
			res.Error = err
		}
		if !testDl && !simpleDL {
			res.DlSpeed = ""
		}
		if !testUl {
			res.UlSpeed = ""
		}
	}
	wg.Wait()
	CountryResults.Reclaim(results)

	return results
}

// speedDialer waits for the tunnels behind tag that refuse dials until their handshake completes, then dials through
// outbound as the other probes do, with names through the tunnel of an endpoint.
func speedDialer(ctx context.Context, i Box, tag string, outbound adapter.Outbound) (func(ctx context.Context, network, address string) (net.Conn, error), func(), error) {
	if err := AwaitTunnels(ctx, i, tag); err != nil {
		return nil, nil, err
	}
	d := outboundDial(ctx, i, tag, outbound)
	return d.dial, d.cancel, nil
}

func simpleDownloadTest(ctx context.Context, dialer func(ctx context.Context, network string, address string) (net.Conn, error), res *SpeedTestResult, testURL string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = URLTestTimeout
	}
	client, closeClient := dialerHTTPClient(dialer, timeout)
	defer closeClient()
	// A custom download URL may contain a private path or a signed query.
	client.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return httperr.ErrRedirectLimit
		}
		next.Header.Del("Referer")
		return nil
	}

	res.ServerName = "N/A"
	res.ServerCountry = "N/A"

	req, err := http.NewRequestWithContext(ctx, "GET", testURL, nil)
	if err != nil {
		return errors.New("invalid download URL")
	}

	done := make(chan struct{})
	// Written by the download goroutine while the sampling loop reads them.
	var counted countingWriter
	var startNs atomic.Int64
	var latencyMs atomic.Int32
	// Only read after <-done, which orders it against the goroutine's write.
	var downloadErr error

	go func() {
		defer close(done)
		reqStart := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			downloadErr = httperr.Request(err)
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			downloadErr = fmt.Errorf("download returned HTTP %d", resp.StatusCode)
			return
		}
		latencyMs.Store(int32(time.Since(reqStart).Milliseconds()))
		startNs.Store(time.Now().UnixNano())
		n, err := io.Copy(&counted, resp.Body)
		// The measurement window may end during a large download.
		if n > 0 && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
			return
		}
		if err != nil {
			downloadErr = httperr.Request(err)
		} else if n == 0 {
			downloadErr = errors.New("download returned no data")
		}
	}()

	ticker := time.NewTicker(speedtestSampleInterval)
	defer ticker.Stop()

	SpTQuerier.setIsRunning(true)
	defer SpTQuerier.setIsRunning(false)

	sample := func() {
		n := counted.n.Load()
		if start := startNs.Load(); start != 0 && n > 0 && res.Error == nil {
			res.DlSpeed = BrateToStr(CalculateBRate(float64(n), time.Unix(0, start)))
		} else {
			res.DlSpeed = ""
		}
		res.DlBytes = n
		res.Latency = latencyMs.Load()
		SpTQuerier.storeResult(res)
	}

	for {
		select {
		case <-done:
			if downloadErr != nil {
				res.Error = downloadErr
			}
			sample()
			return downloadErr
		case <-ctx.Done():
			res.Cancelled = true
			return ctx.Err()
		case <-ticker.C:
			sample()
		}
	}
}

func speedTestWithDialer(ctx context.Context, dialer func(ctx context.Context, network string, address string) (net.Conn, error), res *SpeedTestResult, testDl, testUl bool, timeout time.Duration) error {
	srv, closeClient, err := getSpeedtestServer(ctx, dialer)
	err = httperr.Request(err)
	if err == nil && srv.Latency <= 0 {
		closeClient()
		err = errors.New("no server of speedtest.net answered")
	}
	if err != nil {
		if ctx.Err() != nil {
			return err
		}
		// The servers of speedtest.net listen on their own ports, 8080 as a rule, which a network may keep shut
		// where HTTPS goes out.
		if httpsErr := httpsSpeedTest(ctx, dialer, res, testDl, testUl, timeout); httpsErr != nil {
			return fmt.Errorf("%w; speedtest.net: %v", httpsErr, err)
		}
		return nil
	}
	defer closeClient()
	res.ServerName = srv.Name
	res.ServerCountry = srv.Country

	done := make(chan struct{})
	// Only read after <-done, which orders it against the goroutine's write.
	var testErr error

	SpTQuerier.setIsRunning(true)
	defer SpTQuerier.setIsRunning(false)

	go func() {
		defer func() { close(done) }()
		if testDl {
			timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			if e := srv.DownloadTestContext(timeoutCtx); e != nil && !errors.Is(e, context.Canceled) {
				testErr = httperr.Request(e)
				return
			}
		}
		if testUl {
			timeoutCtx, cancel := context.WithTimeout(ctx, timeout)
			defer cancel()
			if e := srv.UploadTestContext(timeoutCtx); e != nil && !errors.Is(e, context.Canceled) {
				testErr = httperr.Request(e)
				return
			}
		}
	}()

	ticker := time.NewTicker(speedtestSampleInterval)
	defer ticker.Stop()

	for {
		select {
		case <-done:
			// A transfer that never got going leaves a rate of nothing or a negative one rather than an error.
			if testErr == nil && ((testDl && srv.DLSpeed <= 0) || (testUl && srv.ULSpeed <= 0)) {
				testErr = errors.New("the speed test server sent nothing to measure")
			}
			if testErr != nil {
				res.Error = testErr
			} else {
				res.DlSpeed = BrateToStr(float64(srv.DLSpeed))
				res.UlSpeed = BrateToStr(float64(srv.ULSpeed))
			}
			res.DlBytes = srv.Context.GetTotalDownload()
			res.UlBytes = srv.Context.GetTotalUpload()
			res.Latency = int32(srv.Latency.Milliseconds())
			SpTQuerier.storeResult(res)
			return nil
		case <-ctx.Done():
			res.Cancelled = true
			return ctx.Err()
		case <-ticker.C:
			res.DlSpeed = BrateToStr(srv.Context.GetEWMADownloadRate())
			res.UlSpeed = BrateToStr(srv.Context.GetEWMAUploadRate())
			res.DlBytes = srv.Context.GetTotalDownload()
			res.UlBytes = srv.Context.GetTotalUpload()
			res.Latency = int32(srv.Latency.Milliseconds())
			SpTQuerier.storeResult(res)
		}
	}
}

// The speed test of Cloudflare over HTTPS measures where no server of speedtest.net answers; a test replaces them.
var (
	httpsDownURL = "https://speed.cloudflare.com/__down?bytes=25000000"
	httpsUpURL   = "https://speed.cloudflare.com/__up"
)

const (
	// httpsStreams are the connections a direction runs at once, as the servers of speedtest.net are measured.
	httpsStreams = 4
	httpsUpChunk = 10_000_000
)

// httpsSpeedTest measures each direction asked for over httpsStreams connections for timeout: downloads of
// httpsDownURL and uploads to httpsUpURL, again and again.
func httpsSpeedTest(ctx context.Context, dialer func(ctx context.Context, network string, address string) (net.Conn, error), res *SpeedTestResult, testDl, testUl bool, timeout time.Duration) error {
	client, closeClient := dialerHTTPClient(dialer, 0)
	defer closeClient()
	res.ServerName = "speed.cloudflare.com"
	res.ServerCountry = "N/A"
	if testDl {
		n, rate, err := measureStreams(ctx, timeout, func(ctx context.Context, counted *countingWriter) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, httpsDownURL, nil)
			if err != nil {
				return httperr.Request(err)
			}
			resp, err := client.Do(req)
			if err != nil {
				return httperr.Request(err)
			}
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("download returned HTTP %d", resp.StatusCode)
			}
			_, err = io.Copy(counted, resp.Body)
			return httperr.Request(err)
		})
		res.DlBytes = n
		if err != nil {
			return err
		}
		res.DlSpeed = BrateToStr(rate)
	}
	if testUl {
		n, rate, err := measureStreams(ctx, timeout, func(ctx context.Context, counted *countingWriter) error {
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, httpsUpURL, &zeroes{left: httpsUpChunk, counted: counted})
			if err != nil {
				return httperr.Request(err)
			}
			req.ContentLength = httpsUpChunk
			req.Header.Set("Content-Type", "application/octet-stream")
			resp, err := client.Do(req)
			if err != nil {
				return httperr.Request(err)
			}
			defer resp.Body.Close()
			_, _ = io.Copy(io.Discard, resp.Body)
			if resp.StatusCode != http.StatusOK {
				return fmt.Errorf("upload returned HTTP %d", resp.StatusCode)
			}
			return nil
		})
		res.UlBytes = n
		if err != nil {
			return err
		}
		res.UlSpeed = BrateToStr(rate)
	}
	return nil
}

// measureStreams runs transfer on httpsStreams connections, each again and again, for duration and gives the bytes
// it counted and their rate a second. A stream ends on its first failure; the test fails when nothing came through.
func measureStreams(parent context.Context, duration time.Duration, transfer func(ctx context.Context, counted *countingWriter) error) (int64, float64, error) {
	ctx, cancel := context.WithTimeout(parent, duration)
	defer cancel()
	var counted countingWriter
	var failed error
	var failedStreams int
	var access sync.Mutex
	var wg sync.WaitGroup
	start := time.Now()
	for range httpsStreams {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ctx.Err() == nil {
				if err := transfer(ctx, &counted); err != nil && ctx.Err() == nil {
					access.Lock()
					failedStreams++
					if failed == nil {
						failed = err
					}
					access.Unlock()
					return
				}
			}
		}()
	}
	wg.Wait()
	if parent.Err() != nil {
		return 0, 0, parent.Err()
	}
	n := counted.n.Load()
	if failedStreams == httpsStreams {
		return n, 0, failed
	}
	if n == 0 {
		if failed == nil {
			failed = errors.New("nothing came through in time")
		}
		return 0, 0, failed
	}
	return n, float64(n) / time.Since(start).Seconds(), nil
}

// zeroes is the body of an upload: left zero bytes, counted as they are read.
type zeroes struct {
	left    int64
	counted *countingWriter
}

func (z *zeroes) Read(p []byte) (int, error) {
	if z.left <= 0 {
		return 0, io.EOF
	}
	n := min(int64(len(p)), z.left)
	clear(p[:n])
	z.left -= n
	z.counted.n.Add(n)
	return int(n), nil
}
