package main

import (
	"io"
	"strings"
	"testing"
	"time"
)

func TestInstallRequiresApproval(t *testing.T) {
	for _, input := range []string{"", "cancel!\n", "install", "install\n"} {
		if approved(strings.NewReader(input), time.Second) != (input == "install\n") {
			t.Errorf("unexpected approval for %q", input)
		}
	}
	reader, writer := io.Pipe()
	defer reader.Close()
	defer writer.Close()
	if approved(reader, time.Millisecond) {
		t.Fatal("a stalled shell must not authorize an installation")
	}
}
