//go:build darwin && !ios

package engine

import (
	"os"
	"path/filepath"
	"testing"
)

func TestMacResetPermission(t *testing.T) {
	path := filepath.Join(t.TempDir(), "consent")
	g := macGuard{permission: path}
	if g.resetAllowed() {
		t.Fatal("unexpected permission")
	}
	if _, err := g.Arm(); err == nil {
		t.Fatal("guard started without permission")
	}
	if g.allowReset(true) != nil || !(macGuard{permission: path}).resetAllowed() {
		t.Fatal("permission not retained")
	}
	if g.allowReset(false) != nil || g.resetAllowed() {
		t.Fatal("permission not revoked")
	}
	if os.WriteFile(path+".other", nil, 0600) != nil || os.Symlink(path+".other", path) != nil || g.resetAllowed() {
		t.Fatal("symlink accepted")
	}
}
