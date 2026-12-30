//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"encoding/binary"
	"errors"
	"io"
	"path/filepath"
)

// PackagePayload rereads all four files for both signing steps. A detached
// signature is only attached if it authenticates these exact bytes.
func PackagePayload(dir string, sequence uint64, signature []byte) ([]byte, error) {
	var files pinnedFiles
	defer files.Close()
	if _, err := files.pin(dir, true); err != nil {
		return nil, err
	}
	var images Images
	for i, name := range imageNames {
		f, err := files.pin(filepath.Join(dir, name), false)
		if err != nil {
			return nil, err
		}
		images[i] = f
	}
	message, err := Payload(images, sequence)
	if err != nil || signature == nil {
		return message, err
	}
	manifest := append(message, signature...)
	if err := verifySignature(manifest); err != nil {
		return nil, err
	}
	return manifest, nil
}

// VerifyRelease checks both the signature and the expected build. Runtime
// compatibility checks may also inspect older protocols for upgrades.
func VerifyRelease(r io.Reader, images Images, sequence uint64) error {
	manifest, err := io.ReadAll(io.LimitReader(r, int64(manifestSize)+1))
	if err != nil {
		return err
	}
	if err = verify(manifest, images); err != nil {
		return err
	}
	if binary.LittleEndian.Uint64(manifest[sequenceOffset:]) != sequence ||
		binary.LittleEndian.Uint16(manifest[len(header):]) != ProtocolVersion {
		return errors.New("unexpected network release version")
	}
	return nil
}
