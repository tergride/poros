//go:build windows

package logontask

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEveryCopyHasItsTask(t *testing.T) {
	a, b := Name(`C:\A\PorosCore.exe`), Name(`C:\B\PorosCore.exe`)
	if a == b || a != Name(`c:\a\PorosCore.exe`) {
		t.Errorf("names %q and %q", a, b)
	}
}

func TestRemoveConfirmsTaskStateBeforeClearingMarker(t *testing.T) {
	const name = "test task"
	for _, tc := range []struct {
		name                  string
		queryCode             uint32
		queryErr              error
		deleteCode            uint32
		wantDelete, wantClear bool
	}{
		{name: "missing", queryCode: 0x80070002, wantClear: true},
		{name: "removed", wantDelete: true, wantClear: true},
		{name: "failed delete", deleteCode: 1, wantDelete: true},
		{name: "access denied", queryCode: 0x80070005},
		{name: "scheduler unavailable", queryCode: 0x80041315},
		{name: "unknown status", queryCode: 1},
		{name: "missing executable", queryErr: os.ErrNotExist},
		{name: "timeout", queryErr: context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := MarkRemoval(dir); err != nil {
				t.Fatal(err)
			}
			var queried, deleted bool
			err := remove(name, dir, func(args ...string) (uint32, error) {
				switch {
				case !queried && slices.Equal(args, []string{"/Query", "/TN", name, "/HRESULT"}):
					queried = true
					return tc.queryCode, tc.queryErr
				case queried && !deleted && slices.Equal(args, []string{"/Delete", "/TN", name, "/F"}):
					deleted = true
					return tc.deleteCode, nil
				default:
					t.Fatalf("unexpected command: %v", args)
					return 0, nil
				}
			})
			if !queried || deleted != tc.wantDelete || (err == nil) != tc.wantClear || RemovalMarked(dir) == tc.wantClear {
				t.Fatalf("queried=%v deleted=%v marked=%v error=%v", queried, deleted, RemovalMarked(dir), err)
			}
			if tc.queryErr != nil && !errors.Is(err, tc.queryErr) {
				t.Fatalf("lost query failure: %v", err)
			}
		})
	}
}

func TestRemovalDoesNotDiscardMarkerErrors(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, removalFile)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(path, "unrelated"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := remove("absent", dir, func(...string) (uint32, error) { return 0x80070002, nil }); err == nil {
		t.Fatal("reported success while the marker could not be removed")
	}
}
