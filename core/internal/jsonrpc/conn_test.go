package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
	"time"
)

// Only the reply path is broken. Reads can still block or deliver buffered commands.
type failedOutput struct {
	io.ReadCloser
	before int
	writes int
	closes int
	err    error
}

func (s *failedOutput) Write(p []byte) (int, error) {
	s.writes++
	if s.writes <= s.before {
		return len(p), nil
	}
	return len(p) - 1, s.err
}

func (s *failedOutput) Close() error {
	s.closes++
	return s.ReadCloser.Close()
}

func TestFailedHelloWriteStopsBufferedCommands(t *testing.T) {
	for _, tt := range []struct {
		name    string
		failure error
		want    error
	}{
		{"short write", nil, io.ErrShortWrite},
		{"closed peer", io.ErrClosedPipe, io.ErrClosedPipe},
	} {
		t.Run(tt.name, func(t *testing.T) {
			output := &failedOutput{
				ReadCloser: io.NopCloser(strings.NewReader(openTestHello + openTestCall)),
				err:        tt.failure,
			}
			err := NewConn(output).ServeWithOpen(t.Context(), "test-token", func(json.RawMessage) (map[string]Handler, any, error) {
				return map[string]Handler{
					"app.info": func(context.Context, json.RawMessage) (any, error) {
						t.Error("dispatched a buffered request after the hello reply failed")
						return nil, nil
					},
				}, struct{}{}, nil
			})
			if !errors.Is(err, tt.want) || output.closes != 1 || output.writes != 1 {
				t.Fatalf("err=%v closes=%d writes=%d", err, output.closes, output.writes)
			}
		})
	}
}

func TestInvalidHelloResultNeverPublishesHandlers(t *testing.T) {
	s := &stream{in: strings.NewReader(openTestHello + openTestCall)}
	err := NewConn(s).ServeWithOpen(t.Context(), "test-token", func(json.RawMessage) (map[string]Handler, any, error) {
		return map[string]Handler{
			"app.info": func(context.Context, json.RawMessage) (any, error) {
				t.Error("ran a handler after an invalid hello result")
				return nil, nil
			},
		}, func() {}, nil
	})
	var reply response
	if err == nil || !s.closed || json.Unmarshal(s.out.Bytes(), &reply) != nil || reply.Error == nil || reply.Error.Code != CodeInternal {
		t.Fatal("expected a single internal error followed by a closed stream")
	}
}

func TestFailedNotificationCancelsActiveCalls(t *testing.T) {
	reader, writer := io.Pipe()
	defer writer.Close()
	output := &failedOutput{ReadCloser: reader, before: 1, err: io.ErrClosedPipe}
	conn := NewConn(output)
	done := make(chan error, 1)
	started := make(chan struct{})
	go func() {
		done <- conn.Serve(t.Context(), "secret", map[string]Handler{
			"wait": func(ctx context.Context, _ json.RawMessage) (any, error) {
				close(started)
				<-ctx.Done()
				return nil, ctx.Err()
			},
		})
	}()
	const requests = `{"jsonrpc":"2.0","id":0,"method":"hello","params":{"token":"secret"}}
{"jsonrpc":"2.0","id":1,"method":"wait"}
`
	if _, err := io.WriteString(writer, requests); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("the request did not start")
	}
	conn.Notify("changed", nil)
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the server kept waiting for input after the failed notification")
	}
	if output.writes != 2 || output.closes != 1 {
		t.Fatalf("after the failed notification: %d writes, %d closes", output.writes, output.closes)
	}
}
