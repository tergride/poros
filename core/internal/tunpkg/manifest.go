//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"io"
)

// PublicKey is pinned by the build, never read from the package or profile.
var PublicKey string

const (
	ProtocolVersion uint16 = 2
	ServiceName            = "PorosNetwork"
	ServiceFile            = ServiceName + ".exe"
	SetupFile              = "PorosNetworkSetup.exe"
	CoreFile               = "PorosCore.exe"
	CronetFile             = "libcronet.dll"
	ManifestFile           = "PorosNetwork.manifest"
	MaxImageSize           = 512 << 20

	// The target, format, protocol and exact file order are signed.
	header         = "PorosNetwork/v2/windows/amd64\x00" + ServiceFile + "\x00" + SetupFile + "\x00" + CoreFile + "\x00" + CronetFile + "\x00"
	sequenceOffset = len(header) + 2
	imageOffset    = sequenceOffset + 8
	payloadSize    = imageOffset + len(imageNames)*sha256.Size
	manifestSize   = payloadSize + ed25519.SignatureSize
)

var imageNames = [...]string{ServiceFile, SetupFile, CoreFile, CronetFile}

func ImageNames() [len(imageNames)]string { return imageNames }

type Images [len(imageNames)]io.Reader

// Payload produces the exact bytes for an external signer.
func Payload(images Images, sequence uint64) ([]byte, error) {
	return payload(images, sequence, ProtocolVersion)
}

func payload(images Images, sequence uint64, protocol uint16) ([]byte, error) {
	if sequence == 0 || protocol == 0 {
		return nil, errors.New("invalid network package version")
	}
	b := make([]byte, 0, payloadSize)
	b = append(b, header...)
	b = binary.LittleEndian.AppendUint16(b, protocol)
	b = binary.LittleEndian.AppendUint64(b, sequence)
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

func verifySignature(manifest []byte) error {
	if len(manifest) != manifestSize || len(PublicKey) != 2*ed25519.PublicKeySize {
		return errors.New("invalid network manifest or missing trust anchor")
	}
	key, err := hex.DecodeString(PublicKey)
	if err != nil || !ed25519.Verify(key, manifest[:payloadSize], manifest[payloadSize:]) {
		return errors.New("network package signature rejected")
	}
	return nil
}

func verify(manifest []byte, images Images) error {
	if err := verifySignature(manifest); err != nil {
		return err
	}
	sequence := binary.LittleEndian.Uint64(manifest[sequenceOffset:])
	protocol := binary.LittleEndian.Uint16(manifest[len(header):])
	payload, err := payload(images, sequence, protocol)
	if err != nil {
		return err
	}
	if !bytes.Equal(payload, manifest[:payloadSize]) {
		return errors.New("network package mismatch")
	}
	return nil
}
