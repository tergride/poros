package patches

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// The external loader checks a digest at runtime. Check the same bytes in
// embedded builds without loading any of the DLLs on the test machine.
func TestEmbeddedWintunMatchesLoader(t *testing.T) {
	root := filepath.Join("..", "..", "..", "third_party", "sing-tun", "internal", "wintun")
	read := func(name string) []byte {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(root, name))
		if err != nil {
			t.Fatal(err)
		}
		return data
	}
	loader := string(read("dll_external_windows.go"))
	_, table, found := strings.Cut(loader, "var dllSHA256 = map[string]string{")
	if !found {
		t.Fatal("missing Wintun digest table")
	}
	table, _, _ = strings.Cut(table, "}")
	entries := regexp.MustCompile(`"([a-z0-9]+)"\s*:\s*"([0-9a-f]{64})"`).FindAllStringSubmatch(table, -1)
	folders := map[string]string{"386": "x86", "amd64": "amd64", "arm": "arm", "arm64": "arm64"}
	for _, entry := range entries {
		arch, want := entry[1], entry[2]
		folder, ok := folders[arch]
		if !ok {
			t.Fatalf("unexpected or repeated Wintun architecture %q", arch)
		}
		delete(folders, arch)
		path := folder + "/wintun.dll"
		source := strings.ReplaceAll(string(read("dll_windows_"+arch+".go")), "\r\n", "\n")
		if !strings.Contains(source, "//go:embed "+path+"\n") {
			t.Errorf("%s does not embed %s", arch, path)
		}
		sum := sha256.Sum256(read(path))
		if hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s differs from the external loader digest", path)
		}
	}
	for arch := range folders {
		t.Errorf("missing Wintun digest for %s", arch)
	}
}
