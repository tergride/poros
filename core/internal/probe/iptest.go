package probe

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"time"

	"PorosCore/internal/httperr"

	"github.com/sagernet/sing-box/adapter"
)

type IPInfo struct {
	IP          string `json:"ip"`
	CountryCode string `json:"country_code"`
}

var IPReporter resultBuffer[IPTestResult]

const IPTestTimeout = 3 * time.Second
const ipInfoAPI = "https://api.ip2location.io/"

type IPTestResult struct {
	Result IPInfo
	Tag    string
	Error  error
}

func BatchIPTest(ctx context.Context, i Box, outboundTags []string, maxConcurrency int, cold bool, timeout time.Duration) []*IPTestResult {
	if timeout <= 0 {
		timeout = IPTestTimeout
	}

	results := runBatch(ctx, i, outboundTags, maxConcurrency, batchProbe[IPTestResult]{
		run: func(ctx context.Context, tag string, outbound adapter.Outbound) *IPTestResult {
			if err := AwaitTunnels(ctx, i, tag); err != nil {
				return &IPTestResult{Tag: tag, Error: err}
			}
			client := outboundHTTPClient(ctx, i, tag, outbound)
			defer client.close()
			info, err := ipTest(ctx, client.Client, firstRequestTimeout(i, tag, cold, timeout))
			return &IPTestResult{Result: info, Tag: tag, Error: err}
		},
		fail: func(tag string, err error) *IPTestResult {
			return &IPTestResult{Tag: tag, Error: err}
		},
		publish: IPReporter.AddResult,
	})
	IPReporter.Reclaim(results)
	return results
}

func ipTest(ctx context.Context, client *http.Client, timeout time.Duration) (IPInfo, error) {
	var res IPInfo
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", ipInfoAPI, nil)
	if err != nil {
		return res, httperr.Request(err)
	}
	resp, err := client.Do(req)
	if err != nil {
		return res, httperr.Request(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return res, fmt.Errorf("IP lookup returned HTTP %d", resp.StatusCode)
	}
	const maxBody = 64 << 10
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return res, httperr.Request(err)
	}
	if len(data) > maxBody {
		return res, errors.New("IP lookup response too large")
	}
	if err = json.Unmarshal(data, &res); err != nil {
		return IPInfo{}, errors.New("IP lookup returned invalid JSON")
	}
	addr, err := netip.ParseAddr(strings.TrimSpace(res.IP))
	if err != nil || addr.Zone() != "" || !addr.IsGlobalUnicast() {
		return IPInfo{}, errors.New("IP lookup did not return a valid address")
	}
	res.IP = addr.Unmap().String()
	return res, nil
}
