//go:build linux && !android

package engine

import (
	"testing"

	"golang.org/x/sys/unix"
)

func TestTrustedNetworkTool(t *testing.T) {
	const file = "/usr/bin/pkexec"
	tree := map[string]unix.Stat_t{
		"/":        {Mode: unix.S_IFDIR | 0755},
		"/usr":     {Mode: unix.S_IFDIR | 0755},
		"/usr/bin": {Mode: unix.S_IFDIR | 0755},
		file:       {Mode: unix.S_IFREG | 04755},
	}
	stat := func(path string, dst *unix.Stat_t) error {
		item, ok := tree[path]
		if !ok {
			return unix.ENOENT
		}
		*dst = item
		return nil
	}
	if !trustedTool(file, true, stat) || trustedTool(file, false, stat) ||
		trustedTool("/usr/bin/ip", false, stat) || trustedTool("pkexec", true, stat) {
		t.Fatal("incorrect executable or privilege check")
	}
	for _, tc := range []struct {
		path string
		stat unix.Stat_t
	}{
		{file, unix.Stat_t{Mode: unix.S_IFREG | 04755, Uid: 1000}},
		{file, unix.Stat_t{Mode: unix.S_IFREG | 04775}},
		{file, unix.Stat_t{Mode: unix.S_IFREG | 04644}},
		{file, unix.Stat_t{Mode: unix.S_IFLNK | 04755}},
		{"/usr", unix.Stat_t{Mode: unix.S_IFDIR | 0777}},
		{"/usr/bin", unix.Stat_t{Mode: unix.S_IFLNK | 0755}},
	} {
		old := tree[tc.path]
		tree[tc.path] = tc.stat
		if trustedTool(file, true, stat) {
			t.Errorf("trusted unsafe path %s with mode %o", tc.path, tc.stat.Mode)
		}
		tree[tc.path] = old
	}
}
