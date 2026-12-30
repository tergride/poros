package main

import (
	"io"
	"net"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWorkerProgramDir(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "Poros 新版")
	config := filepath.Join(folder, "config")
	for _, tc := range []struct {
		role, dataDir, want string
	}{
		{"installed", config, folder},
		{"installed", config + string(filepath.Separator), folder},
		{"installed", filepath.Join("relative", "config"), ""},
		{"installed", filepath.Join(folder, "other"), ""},
		{"portable", config, ""},
		{"", config, ""},
	} {
		opts := options{dataDir: tc.dataDir}
		if got := opts.programDir(tc.role); got != tc.want {
			t.Errorf("program directory for role %q and data %q = %q, want %q", tc.role, tc.dataDir, got, tc.want)
		}
	}
}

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
