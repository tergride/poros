// Package httperr keeps request URLs and peer-controlled text out of diagnostics.
package httperr

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"syscall"
)

var ErrRedirectLimit = errors.New("stopped after 10 redirects")

const (
	timeout            = "HTTP request timed out"
	dnsFailure         = "DNS lookup failed"
	certificateFailure = "TLS certificate verification failed"
	refused            = "connection refused"
	reset              = "connection reset"
	incomplete         = "incomplete HTTP response"
	failed             = "HTTP request failed"
)

// SavedMessage accepts only fixed diagnostics from earlier requests. An
// older client may have persisted the original transport error instead.
func SavedMessage(message string) string {
	switch message {
	case "", context.Canceled.Error(), ErrRedirectLimit.Error(), timeout, dnsFailure, certificateFailure,
		refused, reset, incomplete, failed:
		return message
	}
	return failed
}

type requestError struct {
	message string
	cause   error
}

func (e *requestError) Error() string { return e.message }

// Preserve cancellation and custom redirect policies without exposing a URL
// by unwrapping the cause in the next layer.
func (e *requestError) Is(target error) bool { return errors.Is(e.cause, target) }

// Request classifies a request or body error. Even the inner error of
// url.Error may contain the entire Location header or response line.
func Request(err error) error {
	if err == nil {
		return nil
	}
	if _, ok := err.(*requestError); ok {
		return err
	}
	return &requestError{message: describe(err), cause: err}
}

func describe(err error) string {
	var network net.Error
	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return context.Canceled.Error()
	case errors.Is(err, ErrRedirectLimit):
		return ErrRedirectLimit.Error()
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout():
		return timeout
	case errors.As(err, &dns):
		return dnsFailure
	case errors.As(err, &certificate):
		return certificateFailure
	case errors.Is(err, syscall.ECONNREFUSED):
		return refused
	case errors.Is(err, syscall.ECONNRESET):
		return reset
	case errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, io.EOF):
		return incomplete
	default:
		return failed
	}
}
