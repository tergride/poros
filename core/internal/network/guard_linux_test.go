//go:build linux && !android

package network

import (
	"errors"
	"io"
	"net"
	"testing"
	"time"
)

func TestGuardServerConfirmation(t *testing.T) {
	failure := errors.New("cleanup failed")
	for _, err := range []error{failure, nil} {
		client, server := net.Pipe()
		client.SetDeadline(time.Now().Add(2 * time.Second))
		done := make(chan error, 1)
		go func() {
			defer server.Close()
			done <- finishGuard(server, func() error { return err })
		}()
		reply, readErr := io.ReadAll(client)
		client.Close()
		if got := <-done; got != err || readErr != nil {
			t.Fatalf("release=%v read=%v", got, readErr)
		}
		if err == nil && string(reply) != "D" || err != nil && len(reply) != 0 {
			t.Fatalf("cleanup %v, reply %q", err, reply)
		}
	}
}
