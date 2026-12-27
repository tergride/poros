package probe

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sagernet/sing-box/adapter"
	"github.com/sagernet/sing/service"
)

type batchBox struct{ Box }
type batchOutbounds struct{ adapter.OutboundManager }

func (batchOutbounds) Outbound(string) (adapter.Outbound, bool) { return nil, true }
func (batchBox) Context() context.Context {
	return service.ContextWith[adapter.OutboundManager](context.Background(), batchOutbounds{})
}

func TestCancelWhileWaitingForBatchSlot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		results := runBatch(ctx, batchBox{}, []string{"first", "queued"}, 1, batchProbe[URLTestResult]{
			run: func(_ context.Context, tag string, _ adapter.Outbound) *URLTestResult {
				if tag != "first" {
					t.Errorf("started %s after cancellation", tag)
				}
				time.Sleep(time.Second)
				cancel()
				return &URLTestResult{Tag: tag, Error: ctx.Err()}
			},
			fail:    func(tag string, err error) *URLTestResult { return &URLTestResult{Tag: tag, Error: err} },
			publish: func(result *URLTestResult) { t.Errorf("published canceled result for %s", result.Tag) },
		})
		if len(results) != 2 || results[1].Tag != "queued" || !errors.Is(results[1].Error, ErrTestAborted) {
			t.Fatalf("unexpected results: %v", results)
		}
	})
}

type ipResponse struct {
	status int
	body   string
}

func (r ipResponse) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: r.status, Body: io.NopCloser(strings.NewReader(r.body))}, nil
}

func TestIPTestRejectsUnusableResponses(t *testing.T) {
	const valid = `{"ip":"::ffff:192.0.2.21","country_code":"US"}`
	for _, response := range []ipResponse{
		{429, valid}, {200, `{"error":"quota"}`}, {200, `{"ip":"localhost"}`},
		{200, `{"ip":"::1"}`}, {200, valid + strings.Repeat(" ", 64<<10)},
	} {
		info, err := ipTest(t.Context(), &http.Client{Transport: response}, time.Second)
		if err == nil || info != (IPInfo{}) {
			t.Errorf("accepted unusable response: %+v, %v", info, err)
		}
	}
	info, err := ipTest(t.Context(), &http.Client{Transport: ipResponse{200, valid}}, time.Second)
	if err != nil || info.IP != "192.0.2.21" || info.CountryCode != "US" {
		t.Errorf("valid IP lookup: %+v, %v", info, err)
	}
}
