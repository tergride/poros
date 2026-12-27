package httperr

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"strings"
	"testing"
)

func TestRequestKeepsCausesPrivate(t *testing.T) {
	secret := errors.New("private-token")
	for _, tc := range []struct {
		cause error
		want  string
	}{
		{secret, "HTTP request failed"},
		{ErrRedirectLimit, "10 redirects"},
		{context.Canceled, "canceled"},
		{context.DeadlineExceeded, "timed out"},
		{io.ErrUnexpectedEOF, "incomplete"},
		{&net.DNSError{Name: "private-token", Err: "private-token"}, "DNS"},
		{&tls.CertificateVerificationError{Err: secret}, "TLS"},
	} {
		raw := &url.Error{Op: "Get", URL: "https://example.test/private-token", Err: fmt.Errorf("private-token: %w", tc.cause)}
		err := Request(raw)
		if !errors.Is(err, tc.cause) || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-token") {
			t.Errorf("unexpected classification for %T", tc.cause)
		}
		var exposed *url.Error
		if errors.As(err, &exposed) || errors.Unwrap(err) != nil {
			t.Error("raw request was exposed to the caller")
		}
	}
}
