package engine

import (
	"fmt"
	"strings"
	"testing"
)

func serverBenchmarkData(b *testing.B) (*Engine, string) {
	b.Helper()
	e, err := Open(Config{DataDir: b.TempDir(), Version: "0.1.0"})
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { e.Close() })
	var text strings.Builder
	for i := range 10_000 {
		fmt.Fprintf(&text, "trojan://pw%d@s%d.example.com:443?security=tls&sni=s%d.example.com#Server%%20%d\n", i, i, i, i)
	}
	return e, text.String()
}

func BenchmarkServers10k(b *testing.B) {
	b.Run("add", func(b *testing.B) {
		e, text := serverBenchmarkData(b)
		n := 0
		for b.Loop() {
			n++
			added, err := e.AddServers(AddServers{NewGroup: fmt.Sprint("Big ", n), Text: text})
			if err != nil || len(added.IDs) != 10_000 {
				b.Fatalf("%d added, %v", len(added.IDs), err)
			}
		}
	})
	e, text := serverBenchmarkData(b)
	added, err := e.AddServers(AddServers{NewGroup: "Big", Text: text})
	if err != nil || len(added.IDs) != 10_000 {
		b.Fatalf("%d added, %v", len(added.IDs), err)
	}
	query := ServersQuery{IDs: added.IDs}
	b.Run("list", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			servers, err := e.Servers(ServersQuery{GroupID: added.Group.ID})
			if err != nil || len(servers) != 10_000 {
				b.Fatalf("%d servers, %v", len(servers), err)
			}
		}
	})
	b.Run("listIDs", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if servers, err := e.Servers(query); err != nil || len(servers) != len(query.IDs) {
				b.Fatalf("%d servers, %v", len(servers), err)
			}
		}
	})
	b.Run("groups", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if grouped, err := e.queryGroups(query); err != nil || len(grouped[added.Group.ID]) != len(query.IDs) {
				b.Fatalf("%d groups, %v", len(grouped), err)
			}
		}
	})
	b.Run("measurement", func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if targets, err := e.testServersOf(query); err != nil || len(targets) != len(query.IDs) {
				b.Fatalf("%d targets, %v", len(targets), err)
			}
		}
	})
}
