//go:build windows && amd64 && poros_tun_service

package main

import (
	"archive/zip"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"PorosCore/internal/tunpkg"
)

func TestOfflineSigning(t *testing.T) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	defer clear(key)
	old := tunpkg.PublicKey
	t.Cleanup(func() { tunpkg.PublicKey = old })
	tunpkg.PublicKey = hex.EncodeToString(pub)
	stage := t.TempDir()
	write := func(name string, v []byte) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(stage, name), v, 0600); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range tunpkg.ImageNames() {
		write(name, []byte(name))
	}
	request := filepath.Join(stage, "request")
	reply := filepath.Join(stage, "signature")
	if err := run([]string{"prepare", stage, "42", request}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(request)
	if err != nil {
		t.Fatal(err)
	}
	signature := ed25519.Sign(key, data)
	attach := func(seq string) error { return run([]string{"attach", stage, seq, reply}) }
	for _, bad := range [][]byte{nil, signature[1:], append(signature, 0), make([]byte, 64)} {
		write("signature", bad)
		if attach("42") == nil {
			t.Fatal("invalid detached signature accepted")
		}
	}
	write("signature", signature)
	if attach("43") == nil {
		t.Fatal("wrong build accepted")
	}
	write(tunpkg.ServiceFile, []byte("replaced"))
	if attach("42") == nil {
		t.Fatal("changed service signed")
	}
	write(tunpkg.ServiceFile, []byte(tunpkg.ServiceFile))
	if err := attach("42"); err != nil {
		t.Fatal(err)
	}
	if err := attach("42"); err != nil {
		t.Fatal("cannot resume an identical build", err)
	}
	archive := filepath.Join(stage, "bundle.zip")
	check := func(seq string) error { return run([]string{"verify", archive, seq}) }
	tamper := false
	pack := func(extra ...string) {
		t.Helper()
		f, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		z := zip.NewWriter(f)
		names := tunpkg.ImageNames()
		entries := append(names[:], tunpkg.ManifestFile, "Poros.exe", "updater.exe", "LICENSE", "THIRD-PARTY-NOTICES.txt")
		for _, name := range append(entries, extra...) {
			data := []byte(name)
			if tamper && name == tunpkg.CronetFile {
				data = []byte("changed")
			}
			if name == tunpkg.ManifestFile {
				data, err = os.ReadFile(filepath.Join(stage, name))
				if err != nil {
					t.Fatal(err)
				}
			}
			w, err := z.Create(name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = w.Write(data); err != nil {
				t.Fatal(err)
			}
		}
		if err = z.Close(); err != nil {
			t.Fatal(err)
		}
	}
	pack()
	if err = check("42"); err != nil {
		t.Fatal(err)
	}
	if check("43") == nil {
		t.Fatal("published wrong release")
	}
	tamper = true
	pack()
	if check("42") == nil {
		t.Fatal("modified DLL accepted")
	}
	tamper = false
	for _, extra := range []string{"config/profile", tunpkg.CoreFile} {
		pack(extra)
		if check("42") == nil {
			t.Fatal("unexpected zip entry accepted")
		}
	}
	pack()
	write(tunpkg.ManifestFile, append(data, make([]byte, 64)...))
	if attach("42") == nil {
		t.Fatal("overwrote a different manifest")
	}
	tunpkg.PublicKey = ""
	if check("42") == nil {
		t.Fatal("untrusted package accepted")
	}
}
