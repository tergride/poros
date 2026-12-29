package engine

import (
	"context"
	"net"
	"sync"
	"testing"
)

func TestResolveServersDuringRestore(t *testing.T) {
	for _, part := range []string{BackupProfiles, BackupSettings} {
		t.Run(part, func(t *testing.T) {
			e, events := openTest(t, tempDir(t))
			const host = "server.example"
			const address = "192.0.2.7"
			added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: trojanLink(host, "A")})
			if err != nil || len(added.IDs) != 1 {
				t.Fatalf("add server: %v", err)
			}
			backup, err := e.CreateBackup(BackupParts{Parts: []string{part}})
			if err != nil {
				t.Fatal(err)
			}
			// Restore after taking the request snapshot but before answering DNS.
			resolver := systemAnswering(address)
			dial := resolver.Dial
			var once sync.Once
			resolver.Dial = func(ctx context.Context, network, server string) (net.Conn, error) {
				once.Do(func() {
					if _, err := e.RestoreBackup(BackupRestore{Text: backup.Text}); err != nil {
						t.Errorf("restore: %v", err)
					}
					*events = nil
				})
				return dial(ctx, network, server)
			}
			result, err := e.replaceServerNames(t.Context(), ServersQuery{IDs: added.IDs}, resolver)
			if err != nil {
				t.Fatal(err)
			}
			wantHost, wantCount := host, 0
			if part == BackupSettings {
				wantHost, wantCount = address, 1
			} else if len(*events) != 0 {
				t.Error("late lookup published changes to a restored catalog")
			}
			current, err := e.Server(ByID{ID: added.IDs[0]})
			if err != nil || result.Resolved != wantCount || current.Profile.Server != wantHost {
				t.Fatalf("resolved %d, want %d with the expected host: %v", result.Resolved, wantCount, err)
			}
		})
	}
}
