//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"io"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows"
)

func Directory() (string, error) {
	root, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, windows.KF_FLAG_DEFAULT)
	if err != nil || !filepath.IsAbs(root) || len(filepath.VolumeName(root)) != 2 {
		return "", errors.New("missing Program Files directory")
	}
	return filepath.Join(root, ServiceName), nil
}

type Package struct {
	pinnedFiles
	directory string
	root      *os.File
	marker    *os.File
	installed bool
	manifest  []byte
	images    [len(imageNames)]*os.File
}

func (p *Package) Core() string { return filepath.Join(p.directory, CoreFile) }

func (p *Package) Matches(other *Package) bool {
	return p != nil && other != nil && len(p.manifest) == manifestSize && bytes.Equal(p.manifest, other.manifest)
}

// A matching worker and library keep profile parsing and network engines
// identical across portable folders. Service-only fixes can be shared.
func (p *Package) Compatible(other *Package) bool {
	if !p.current() || !other.current() {
		return false
	}
	for i, name := range imageNames {
		if name == CoreFile || name == CronetFile {
			start := imageOffset + i*sha256.Size
			if !bytes.Equal(p.manifest[start:start+sha256.Size], other.manifest[start:start+sha256.Size]) {
				return false
			}
		}
	}
	return true
}

func (p *Package) current() bool {
	return p != nil && len(p.manifest) == manifestSize && binary.LittleEndian.Uint16(p.manifest[len(header):]) == ProtocolVersion
}

// Only the signed sequence orders releases. The same number may never
// identify two different sets of files.
func (p *Package) CanReplace(installed *Package) bool {
	if !p.current() || installed == nil || len(installed.manifest) != manifestSize {
		return false
	}
	next := binary.LittleEndian.Uint64(p.manifest[sequenceOffset:])
	previous := binary.LittleEndian.Uint64(installed.manifest[sequenceOffset:])
	return previous != 0 && (next > previous || p.Matches(installed))
}

// CheckInstalled compares signed versions even across protocol changes.
// Only OpenInstalled exposes a package that can be used by this protocol.
func (p *Package) CheckInstalled() (compatible, canReplace bool, err error) {
	dir, err := Directory()
	if err != nil {
		return false, false, err
	}
	installed, err := openProtected(dir)
	if err != nil {
		return false, false, err
	}
	defer installed.Close()
	return p.Compatible(installed), p.CanReplace(installed), nil
}

func OpenInstalled() (*Package, error) {
	dir, err := Directory()
	if err != nil {
		return nil, err
	}
	return requireCurrent(openProtected(dir))
}

// A portable source may contain other files. Only the signed components
// are eligible for copying, and none of its paths select the destination.
func OpenBundle() (*Package, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return requireCurrent(openPackage(filepath.Dir(exe), false))
}

func requireCurrent(p *Package, err error) (*Package, error) {
	if err != nil {
		return nil, err
	}
	if !p.current() {
		p.Close()
		return nil, errors.New("incompatible network package protocol")
	}
	return p, nil
}

func openPackage(dir string, installed bool) (_ *Package, err error) {
	if !filepath.IsAbs(dir) || dir != filepath.Clean(dir) || len(filepath.VolumeName(dir)) != 2 {
		return nil, errors.New("expected a local network package")
	}
	p := &Package{directory: dir, installed: installed}
	defer func() {
		if err != nil {
			p.Close()
		}
	}()
	if installed {
		if _, err := p.pin(filepath.Dir(dir), true); err != nil {
			return nil, err
		}
	}
	if p.root, err = p.pin(dir, true); err != nil {
		return nil, err
	}
	if installed {
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != len(imageNames)+1 {
			return nil, errors.New("unexpected network package files")
		}
	}
	f, err := p.pin(filepath.Join(dir, ManifestFile), false)
	if err != nil {
		return nil, err
	}
	p.marker = f
	p.manifest, err = io.ReadAll(io.LimitReader(f, int64(manifestSize)+1))
	if err != nil || len(p.manifest) != manifestSize {
		return nil, errors.New("invalid network manifest")
	}
	var images Images
	for i, name := range imageNames {
		p.images[i], err = p.pin(filepath.Join(dir, name), false)
		if err != nil {
			return nil, err
		}
		images[i] = p.images[i]
	}
	if err := verify(p.manifest, images); err != nil {
		return nil, err
	}
	return p, nil
}

type pinnedFiles struct {
	files []*os.File
}

func (p *pinnedFiles) Close() {
	for i := len(p.files) - 1; i >= 0; i-- {
		p.files[i].Close()
	}
	p.files = nil
}

// Keep the verified handles without sharing writes or deletion.
func (p *pinnedFiles) pin(path string, directory bool) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	const flags = windows.FILE_FLAG_OPEN_REPARSE_POINT | windows.FILE_FLAG_BACKUP_SEMANTICS
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ, nil, windows.OPEN_EXISTING, flags, 0)
	if err != nil {
		return nil, err
	}
	f := os.NewFile(uintptr(h), path)
	var info windows.ByHandleFileInformation
	if err := verifyPath(h, path, directory, &info); err != nil {
		f.Close()
		return nil, err
	}
	p.files = append(p.files, f)
	return f, nil
}

func verifyPath(h windows.Handle, path string, directory bool, info *windows.ByHandleFileInformation) error {
	if err := windows.GetFileInformationByHandle(h, info); err != nil {
		return err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return errors.New("reparse point or wrong file type")
	}
	want := `\\?\` + path
	buf := make([]uint16, len(want)+1)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return err
	}
	if n >= uint32(len(buf)) || windows.UTF16ToString(buf[:n]) != want {
		return errors.New("noncanonical component path")
	}
	return nil
}
