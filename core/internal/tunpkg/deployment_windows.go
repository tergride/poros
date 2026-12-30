//go:build windows && amd64 && poros_tun_service

package tunpkg

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	StopIfIdle    = 128
	directoryDACL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;AU)"
)

var ErrMaintenanceBusy = errors.New("network package in use")

// The maintenance file excludes competing administrative operations and
// prevents the SCM from restarting the service during replacement.
func maintenanceLock(dir string) (windows.Handle, error) {
	name, err := windows.UTF16PtrFromString(dir + ".maintenance")
	if err != nil {
		return 0, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE|windows.DELETE, 0, nil, windows.CREATE_NEW, windows.FILE_FLAG_DELETE_ON_CLOSE|windows.FILE_ATTRIBUTE_TEMPORARY, 0)
	if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		return 0, ErrMaintenanceBusy
	}
	return h, err
}

func maintenanceActive(dir string) bool { return exists(dir + ".maintenance") }

func MaintenancePending() bool {
	dir, err := Directory()
	return err != nil || maintenanceActive(dir) || exists(changeAt(dir).work)
}

func ServiceStartAllowed(probe bool) bool {
	if !probe {
		return !MaintenancePending()
	}
	dir, err := Directory()
	return err == nil && maintenanceActive(dir)
}

func protectedDirectory(path string) error {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("O:BA" + directoryDACL)
	if err != nil {
		return err
	}
	attr := windows.SecurityAttributes{SecurityDescriptor: sd}
	attr.Length = uint32(unsafe.Sizeof(attr))
	return windows.CreateDirectory(name, &attr)
}

func verifyDirectory(f *os.File) error {
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	expected, err := windows.SecurityDescriptorFromString("O:BA" + directoryDACL)
	if err != nil {
		return err
	}
	if value := sd.String(); value == "" || value != expected.String() {
		return errors.New("untrusted network directory permissions")
	}
	return nil
}

func move(from, to string) error {
	src, err := windows.UTF16PtrFromString(from)
	if err != nil {
		return err
	}
	dst, err := windows.UTF16PtrFromString(to)
	if err != nil {
		return err
	}
	return windows.MoveFile(src, dst)
}

// The caller owns an exclusively created directory or an authenticated
// installation moved aside. Never recurse or remove an unexpected file.
func discard(dir string) error {
	var err error
	for _, name := range append(imageNames[:], ManifestFile) {
		if e := os.Remove(filepath.Join(dir, name)); e != nil && !errors.Is(e, os.ErrNotExist) {
			err = errors.Join(err, e)
		}
	}
	return errors.Join(err, os.Remove(dir))
}

func copyImage(path string, r io.Reader) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = io.Copy(file, r)
	if err == nil {
		err = file.Sync()
	}
	return errors.Join(err, file.Close())
}

func (p *Package) stage(path string) (err error) {
	if err = protectedDirectory(path); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, discard(path))
		}
	}()
	for i, name := range imageNames {
		if err := copyImage(filepath.Join(path, name), io.NewSectionReader(p.images[i], 0, MaxImageSize+1)); err != nil {
			return err
		}
	}
	if err := copyImage(filepath.Join(path, ManifestFile), bytes.NewReader(p.manifest)); err != nil {
		return err
	}
	staged, err := openProtected(path)
	if err != nil {
		return err
	}
	defer staged.Close()
	if !staged.Matches(p) {
		return errors.New("staged network package changed")
	}
	return nil
}

func openProtected(path string) (*Package, error) {
	p, err := openPackage(path, true)
	if err != nil {
		return nil, err
	}
	if err := verifyDirectory(p.root); err != nil {
		p.Close()
		return nil, err
	}
	return p, nil
}
