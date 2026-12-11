package jsonrpc

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestAuditCancelOnPeerClose(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	defer close(release)
	p, _, done := startServer(t, map[string]Handler{
		"wait": func(ctx context.Context, _ json.RawMessage) (any, error) {
			close(started)
			select {
			case <-ctx.Done():
			case <-release:
			}
			return nil, nil
		},
	})
	p.send(`{"jsonrpc":"2.0","id":0,"method":"hello","params":{"token":"secret"}}`)
	p.next()
	p.send(`{"jsonrpc":"2.0","id":1,"method":"wait"}`)
	<-started
	p.conn.Close()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("peer closed but its context-aware handler is still waiting")
	}
}
