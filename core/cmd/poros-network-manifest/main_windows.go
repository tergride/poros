//go:build windows && amd64 && poros_tun_service

// poros-network-manifest prepares bytes for an offline signer and checks a
// detached signature against the actual Windows package. It never signs.
package main

import (
	"archive/zip"
	"bytes"
	"crypto/ed25519"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"

	"PorosCore/internal/tunpkg"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	usage := errors.New("expected prepare DIR SEQUENCE PAYLOAD, attach DIR SEQUENCE SIGNATURE or verify ZIP SEQUENCE")
	if len(args) != 3 && len(args) != 4 {
		return usage
	}
	sequence, err := strconv.ParseUint(args[2], 10, 64)
	if err != nil || sequence == 0 {
		return errors.New("invalid network package sequence")
	}
	if args[0] == "verify" && len(args) == 3 {
		return verifyArchive(args[1], sequence)
	}
	if len(args) != 4 || (args[0] != "prepare" && args[0] != "attach") {
		return usage
	}
	dir, err := filepath.Abs(args[1])
	if err != nil {
		return err
	}
	var sig []byte
	out := args[3]
	if args[0] == "attach" {
		sig, err = readSignature(args[3])
		if err != nil {
			return err
		}
		out = filepath.Join(dir, tunpkg.ManifestFile)
	}
	message, err := tunpkg.PackagePayload(dir, sequence, sig)
	if err != nil {
		return err
	}
	err = writeNew(out, message)
	if args[0] != "attach" || !errors.Is(err, os.ErrExist) {
		return err
	}
	// An interrupted packaging run may already have written the manifest.
	// Reuse it only after verifying the signature against the build again.
	info, err := os.Lstat(out)
	if err != nil || !info.Mode().IsRegular() || info.Size() != int64(len(message)) {
		return errors.New("unexpected existing network manifest")
	}
	file, err := os.Open(out)
	if err != nil {
		return err
	}
	defer file.Close()
	stored, err := io.ReadAll(io.LimitReader(file, info.Size()+1))
	if err != nil || !bytes.Equal(stored, message) {
		return errors.New("existing network manifest differs")
	}
	return nil
}

func readSignature(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, ed25519.SignatureSize+1))
	if err != nil || len(data) != ed25519.SignatureSize {
		return nil, errors.New("expected a 64-byte Ed25519 signature")
	}
	return data, nil
}

func writeNew(path string, b []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

func verifyArchive(path string, sequence uint64) error {
	z, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer z.Close()
	other := [...]string{"Poros.exe", "updater.exe", "LICENSE", "THIRD-PARTY-NOTICES.txt"}
	if len(z.File) != len(tunpkg.ImageNames())+1+len(other) {
		return errors.New("wrong number of Windows package entries")
	}
	entries := make(map[string]*zip.File)
	for _, f := range z.File {
		if entries[f.Name] != nil || !f.Mode().IsRegular() || f.UncompressedSize64 == 0 || f.UncompressedSize64 > tunpkg.MaxImageSize {
			return errors.New("invalid package entry")
		}
		entries[f.Name] = f
	}
	take := func(name string) (io.ReadCloser, error) {
		f, ok := entries[name]
		if !ok {
			return nil, fmt.Errorf("missing %s", name)
		}
		delete(entries, name)
		return f.Open()
	}
	manifest, err := take(tunpkg.ManifestFile)
	if err != nil {
		return err
	}
	defer manifest.Close()
	var images tunpkg.Images
	for i, name := range tunpkg.ImageNames() {
		r, err := take(name)
		if err != nil {
			return err
		}
		defer r.Close()
		images[i] = r
	}
	if err := tunpkg.VerifyRelease(manifest, images, sequence); err != nil {
		return err
	}
	// Check the CRC of the remaining entries too. Only the four network
	// components above are covered by the offline signature.
	for _, name := range other {
		r, err := take(name)
		if err != nil {
			return err
		}
		n, err := io.Copy(io.Discard, io.LimitReader(r, tunpkg.MaxImageSize+1))
		if err = errors.Join(err, r.Close()); err != nil || n == 0 || n > tunpkg.MaxImageSize {
			return fmt.Errorf("invalid %s in Windows archive", name)
		}
	}
	return nil
}
