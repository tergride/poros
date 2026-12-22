package main

import (
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
)

func TestLaunchTokenSource(t *testing.T) {
	for _, test := range []struct {
		channel, token string
		valid          bool
	}{
		{"local", "token", true},
		{"local", "", false},
		{"@stdin", "", runtime.GOOS != "windows"},
		{"@stdin", "token", runtime.GOOS == "windows"},
	} {
		_, err := parseOptions([]string{"--pipe", test.channel, "--token", test.token, "--data-dir", "test"})
		if (err == nil) != test.valid {
			t.Errorf("channel %q with token set %t: %v", test.channel, test.token != "", err)
		}
	}
}

func TestReadLaunchToken(t *testing.T) {
	const token = "0123456789abcdef0123456789abcdef"
	for _, data := range []string{token + "{}", token[:12], strings.Repeat("x", 32)} {
		host, child := net.Pipe()
		go func() {
			defer host.Close()
			_, _ = io.WriteString(host, data[:3])
			_, _ = io.WriteString(host, data[3:])
		}()
		got, err := readLaunchToken(child)
		if data == token+"{}" {
			rest, readErr := io.ReadAll(child)
			if err != nil || got != token || readErr != nil || string(rest) != "{}" {
				t.Error("did not preserve the first RPC message")
			}
		} else if err == nil {
			t.Error("accepted a truncated or malformed token")
		}
		child.Close()
	}
}
