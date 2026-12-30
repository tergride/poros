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
	maintenanceSD = "O:BAD:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;FR;;;AU)"
	directoryDACL = "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;0x1200a9;;;AU)"
)

var ErrMaintenanceBusy = errors.New("network package in use")

// A hard power loss can leave the marker without an owning handle. Claim
// only an empty, private marker at its exact path before enabling deletion.
func openMaintenance(dir string, claim bool, permissions string) (_ *os.File, err error) {
	path := dir + ".maintenance"
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	access, share, mode := uint32(windows.GENERIC_READ), uint32(windows.FILE_SHARE_READ), uint32(windows.OPEN_EXISTING)
	var attr *windows.SecurityAttributes
	if claim {
		sd, err := windows.SecurityDescriptorFromString(permissions)
		if err != nil {
			return nil, err
		}
		attr = &windows.SecurityAttributes{SecurityDescriptor: sd}
		attr.Length = uint32(unsafe.Sizeof(*attr))
		access, share, mode = windows.GENERIC_READ|windows.DELETE, 0, windows.OPEN_ALWAYS
	}
	h, err := windows.CreateFile(name, access, share, attr, mode, windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if !claim && errors.Is(err, windows.ERROR_FILE_NOT_FOUND) {
		return nil, nil
	}
	if errors.Is(err, windows.ERROR_SHARING_VIOLATION) || errors.Is(err, windows.ERROR_DELETE_PENDING) {
		return nil, ErrMaintenanceBusy
	}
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
	if err := verifyPath(h, path, false, &info); err != nil {
		return nil, err
	}
	if info.NumberOfLinks != 1 || info.FileSizeHigh != 0 || info.FileSizeLow != 0 {
		return nil, errors.New("unexpected maintenance marker")
	}
	if err := verifyPermissions(f, permissions); err != nil {
		return nil, err
	}
	if claim {
		remove := byte(1)
		if err := windows.SetFileInformationByHandle(h, windows.FileDispositionInfo, &remove, 1); err != nil {
			return nil, err
		}
	}
	return f, nil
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
	return verifyPermissions(f, "O:BA"+directoryDACL)
}

func verifyPermissions(f *os.File, permissions string) error {
	sd, err := windows.GetSecurityInfo(windows.Handle(f.Fd()), windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	expected, err := windows.SecurityDescriptorFromString(permissions)
	if err != nil {
		return err
	}
	if value := sd.String(); value == "" || value != expected.String() {
		return errors.New("untrusted network package permissions")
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
