//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func signed(t *testing.T) ([]byte, func() Images) {
	t.Helper()
	pub, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(private)
	old := PublicKey
	t.Cleanup(func() { PublicKey = old })
	PublicKey = hex.EncodeToString(pub)
	readers := func() Images {
		var images Images
		for i, name := range ImageNames() {
			images[i] = strings.NewReader(name)
		}
		return images
	}
	b, err := Payload(readers())
	if err != nil {
		t.Fatal(err)
	}
	return append(b, ed25519.Sign(private, b)...), readers
}

func TestSignedComponents(t *testing.T) {
	manifest, readers := signed(t)
	if err := verify(manifest, readers()); err != nil {
		t.Fatal(err)
	}
	for i, name := range ImageNames() {
		r := readers()
		r[i] = strings.NewReader(name + " changed")
		if verify(manifest, r) == nil {
			t.Fatalf("accepted modified %s", name)
		}
		r[i] = nil
		if verify(manifest, r) == nil {
			t.Fatalf("accepted missing %s", name)
		}
		r[i] = strings.NewReader("")
		if verify(manifest, r) == nil {
			t.Fatalf("accepted empty %s", name)
		}
	}
	r := readers()
	r[0], r[1] = r[1], r[0]
	if verify(manifest, r) == nil {
		t.Fatal("accepted swapped roles")
	}
}

type unreadable struct{ t *testing.T }

func (r unreadable) Read([]byte) (int, error) {
	r.t.Fatal("read an image before authenticating the manifest")
	return 0, io.EOF
}

func TestManifestBeforeImages(t *testing.T) {
	valid, _ := signed(t)
	bad := Images{unreadable{t}}
	for _, i := range []int{0, len(header), payloadSize - 1, payloadSize, len(valid) - 1} {
		m := bytes.Clone(valid)
		m[i] ^= 1
		if verify(m, bad) == nil {
			t.Fatal("accepted tampered manifest")
		}
	}
	for _, b := range [][]byte{valid[:len(valid)-1], append(bytes.Clone(valid), 0)} {
		if verify(b, bad) == nil {
			t.Fatal("accepted invalid length")
		}
	}
	for _, key := range []string{"", strings.Repeat("x", 64), strings.Repeat("a", 64)} {
		PublicKey = key
		if verify(valid, bad) == nil {
			t.Fatal("accepted invalid or different key")
		}
	}
}

func packageFolder(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), ServiceName)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	manifest, _ := signed(t)
	for _, name := range ImageNames() {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestFile), manifest, 0600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestPackageLocksAndChecksInstalledFiles(t *testing.T) {
	dir := packageFolder(t)
	pkg, err := openPackage(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()
	if err := os.WriteFile(pkg.Core(), []byte("replacement"), 0600); err == nil {
		t.Fatal("pinned core was writable")
	}
	if err := os.Rename(filepath.Join(dir, CronetFile), filepath.Join(dir, "moved.dll")); err == nil {
		t.Fatal("pinned dependency moved")
	}
	pkg.Close()
	extra := filepath.Join(dir, "extra.dll")
	if err := os.WriteFile(extra, []byte("extra"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := openPackage(dir, true); err == nil {
		p.Close()
		t.Fatal("unexpected installed file")
	}
	portable, err := openPackage(dir, false)
	if err != nil {
		t.Fatal(err)
	}
	if !pkg.Matches(portable) {
		t.Fatal("different manifests")
	}
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if _, err := portable.Authenticate(a); err == nil {
		t.Fatal("portable package accepted as an installed authority")
	}
	portable.Close()
	if err := os.WriteFile(pkg.Core(), []byte("replacement"), 0600); err != nil {
		t.Fatal(err)
	}
	if p, err := openPackage(dir, false); err == nil {
		p.Close()
		t.Fatal("modified file accepted")
	}
}

func TestRejectNonPipePeer(t *testing.T) {
	dir := packageFolder(t)
	pkg, err := openPackage(dir, true)
	if err != nil {
		t.Fatal(err)
	}
	defer pkg.Close()
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	if _, err := pkg.Authenticate(a); err == nil {
		t.Fatal("unidentified peer accepted")
	}
}
