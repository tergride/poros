package jsonrpc

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"testing"
)

const (
	openTestProfile = `{"password":"test-input","options":[true, 9007199254740993]}`
	openTestHello   = `{"jsonrpc":"2.0","id":1,"method":"hello","params":{"token":"test-token","profile":` + openTestProfile + `}}` + "\n"
	openTestCall    = `{"jsonrpc":"2.0","id":3,"method":"app.info"}` + "\n"
)

func TestUnterminatedRequestIsNeverDispatched(t *testing.T) {
	for _, tt := range []struct {
		name   string
		input  string
		opened bool
	}{
		{"hello", strings.TrimSuffix(openTestHello, "\n"), false},
		{"command", openTestHello + strings.TrimSuffix(openTestCall, "\n"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := &stream{in: strings.NewReader(tt.input)}
			opened := false
			err := NewConn(s).ServeWithOpen(t.Context(), "test-token", func(json.RawMessage) (map[string]Handler, any, error) {
				opened = true
				return map[string]Handler{
					"app.info": func(context.Context, json.RawMessage) (any, error) {
						t.Error("dispatched an incomplete command")
						return nil, nil
					},
				}, struct{}{}, nil
			})
			if !errors.Is(err, io.ErrUnexpectedEOF) || !s.closed || opened != tt.opened {
				t.Fatalf("opened=%t closed=%t err=%v", opened, s.closed, err)
			}
		})
	}
}

func TestServeWithOpenRequiresToken(t *testing.T) {
	s := &stream{in: strings.NewReader(openTestHello + openTestCall)}
	err := NewConn(s).ServeWithOpen(t.Context(), "other-token", func(json.RawMessage) (map[string]Handler, any, error) {
		t.Error("opened a profile before authenticating the peer")
		return nil, nil, nil
	})
	if err == nil || errors.Is(err, io.EOF) || !s.closed {
		t.Fatal("an invalid token did not terminate the session")
	}
}

func TestServeWithOpenOnce(t *testing.T) {
	again := strings.Replace(openTestHello, `"id":1`, `"id":2`, 1)
	s := &stream{in: strings.NewReader(openTestHello + again + openTestCall)}
	calls := 0
	err := NewConn(s).ServeWithOpen(t.Context(), "test-token", func(profile json.RawMessage) (map[string]Handler, any, error) {
		calls++
		if string(profile) != openTestProfile {
			t.Error("the profile did not reach the opener intact")
		}
		return map[string]Handler{
			"app.info": func(context.Context, json.RawMessage) (any, error) { return true, nil },
		}, map[string]string{"session": "test-key"}, nil
	})
	if !errors.Is(err, io.EOF) || !s.closed || calls != 1 {
		t.Fatal("expected exactly one open before the end of the stream")
	}
	if strings.Count(s.out.String(), "test-key") != 1 || strings.Contains(s.out.String(), "test-input") {
		t.Fatal("unexpected credentials in the replies")
	}
	dec := json.NewDecoder(&s.out)
	var hello, duplicate, info response
	if dec.Decode(&hello) != nil || string(hello.ID) != "1" || string(hello.Result) != `{"session":"test-key"}` {
		t.Fatal("the first hello did not receive the opener's result")
	}
	if dec.Decode(&duplicate) != nil || string(duplicate.ID) != "2" || duplicate.Error == nil || duplicate.Result != nil {
		t.Fatal("a second hello was accepted")
	}
	if dec.Decode(&info) != nil || string(info.ID) != "3" || string(info.Result) != "true" {
		t.Fatal("the opened session did not dispatch the method")
	}
}

func TestServeWithOpenFailure(t *testing.T) {
	s := &stream{in: strings.NewReader(openTestHello + openTestCall)}
	called := false
	err := NewConn(s).ServeWithOpen(t.Context(), "test-token", func(profile json.RawMessage) (map[string]Handler, any, error) {
		called = true
		return map[string]Handler{
			"app.info": func(context.Context, json.RawMessage) (any, error) {
				t.Error("a handler ran after opening failed")
				return nil, nil
			},
		}, "test-key", errors.New("cannot open " + string(profile))
	})
	if !called || err == nil || errors.Is(err, io.EOF) || !s.closed {
		t.Fatal("opening failed without terminating the session")
	}
	out := s.out.String()
	var reply response
	if out != "" && (json.Unmarshal([]byte(out), &reply) != nil || string(reply.ID) != "1" || reply.Error == nil || reply.Result != nil) {
		t.Fatal("only the failed hello may receive a reply")
	}
	if strings.Contains(out, "test-input") || strings.Contains(out, "test-token") || strings.Contains(out, "test-key") {
		t.Fatal("the failed session exposed credentials")
	}
}
