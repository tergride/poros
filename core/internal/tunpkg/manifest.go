//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
)

// PublicKey is pinned by the build, never read from the package or profile.
var PublicKey string

const (
	ProtocolVersion uint16 = 1
	ServiceName            = "PorosNetwork"
	ServiceFile            = ServiceName + ".exe"
	SetupFile              = "PorosNetworkSetup.exe"
	CoreFile               = "PorosCore.exe"
	CronetFile             = "libcronet.dll"
	ManifestFile           = "PorosNetwork.manifest"
	MaxImageSize           = 512 << 20

	// The target, format, protocol and exact file order are signed.
	header       = "PorosNetwork/v1/windows/amd64\x00" + ServiceFile + "\x00" + SetupFile + "\x00" + CoreFile + "\x00" + CronetFile + "\x00"
	payloadSize  = len(header) + 2 + len(imageNames)*sha256.Size
	manifestSize = payloadSize + ed25519.SignatureSize
)

var imageNames = [...]string{ServiceFile, SetupFile, CoreFile, CronetFile}

func ImageNames() [len(imageNames)]string { return imageNames }

type Images [len(imageNames)]io.Reader

// Payload produces the exact bytes for an external signer.
func Payload(images Images) ([]byte, error) {
	b := make([]byte, 0, payloadSize)
	b = append(b, header...)
	b = append(b, byte(ProtocolVersion), byte(ProtocolVersion>>8))
	for _, r := range images {
		if r == nil {
			return nil, errors.New("missing network component")
		}
		h := sha256.New()
		n, err := io.Copy(h, io.LimitReader(r, MaxImageSize+1))
		if err != nil || n < 1 || n > MaxImageSize {
			return nil, errors.New("invalid network component")
		}
		b = h.Sum(b)
	}
	return b, nil
}

func verify(manifest []byte, images Images) error {
	if len(manifest) != manifestSize || len(PublicKey) != 2*ed25519.PublicKeySize {
		return errors.New("invalid network manifest or missing trust anchor")
	}
	key, err := hex.DecodeString(PublicKey)
	if err != nil || !ed25519.Verify(key, manifest[:payloadSize], manifest[payloadSize:]) {
		return errors.New("network package signature rejected")
	}
	payload, err := Payload(images)
	if err != nil {
		return err
	}
	if !bytes.Equal(payload, manifest[:payloadSize]) {
		return errors.New("network package mismatch")
	}
	return nil
}
