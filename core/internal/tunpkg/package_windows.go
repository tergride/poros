//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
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

func OpenInstalled() (*Package, error) {
	dir, err := Directory()
	if err != nil {
		return nil, err
	}
	return openProtected(dir)
}

// A portable source may contain other files. Only the signed components
// are eligible for copying, and none of its paths select the destination.
func OpenBundle() (*Package, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return openPackage(filepath.Dir(exe), false)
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
func (p *pinnedFiles) pin(path string, directory bool) (_ *os.File, err error) {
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
	defer func() {
		if err != nil {
			f.Close()
		}
	}()
	var info windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(h, &info); err != nil {
		return nil, err
	}
	if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 ||
		(info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY != 0) != directory {
		return nil, errors.New("reparse point or wrong file type")
	}
	want := `\\?\` + path
	buf := make([]uint16, len(want)+1)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0)
	if err != nil {
		return nil, err
	}
	if n >= uint32(len(buf)) || windows.UTF16ToString(buf[:n]) != want {
		return nil, errors.New("noncanonical component path")
	}
	p.files = append(p.files, f)
	return f, nil
}
