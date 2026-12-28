package engine

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/sagernet/bbolt"
	"golang.org/x/sys/windows"

	"PorosCore/internal/secrets"
)

func openPlatformProfile(cfg Config, access ProfileAccess) (*profileDB, []byte, error) {
	if cfg.Keyring != nil {
		return openSystemProfile(cfg, access)
	}
	return openPortableDB(cfg.DataDir, access)
}

// The profile file must be closed briefly for a replacement on Windows.
// Keep the folder locked across that gap and for the life of the engine.
func openPortableDB(dir string, access ProfileAccess) (*profileDB, []byte, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}
	name := filepath.Join(dir, DataFile)
	wide, err := windows.UTF16PtrFromString(name + ".lock")
	if err != nil {
		return nil, nil, err
	}
	handle, err := windows.CreateFile(wide, windows.GENERIC_READ|windows.GENERIC_WRITE, 0, nil,
		windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		return nil, nil, fmt.Errorf("lock profile folder: %w", err)
	}
	lock := os.NewFile(uintptr(handle), name+".lock")
	key, err := preparePortableFile(name, access)
	if err != nil {
		lock.Close()
		return nil, nil, err
	}
	db, err := resumePortableFile(name, key)
	if err != nil {
		lock.Close()
		clear(key)
		return nil, nil, err
	}
	db.lock = lock
	return db, key, nil
}

func readProfileFile(name string) (*bbolt.DB, error) {
	return bbolt.Open(name, 0o600, &bbolt.Options{Timeout: time.Second, ReadOnly: true})
}

func preparePortableFile(name string, access ProfileAccess) ([]byte, error) {
	file, err := readProfileFile(name)
	if errors.Is(err, os.ErrNotExist) {
		if !access.automatic() {
			return nil, ErrProfileChanged
		}
		return replaceProfile(name, nil, profilePlain, "")
	}
	if err != nil {
		if damaged(err) {
			err = fmt.Errorf("%w: %w", ErrDataDamaged, err)
		}
		return nil, fmt.Errorf("open %s: %w", DataFile, err)
	}
	source := &profileDB{file: file}
	defer source.Close()
	current, err := readProtection(file)
	if err != nil {
		return nil, err
	}
	if err = discardPending(name); err != nil {
		return nil, err
	}
	if current.Version == 0 {
		source.fields, err = legacyFields(file)
		if err != nil {
			return nil, err
		}
		if source.fields != nil {
			if access.Action != "migrate" || len(access.Session) != 0 {
				return nil, ErrProfileChoice
			}
			return replaceProfile(name, source, access.Mode, access.Password)
		}
		if !access.automatic() {
			return nil, ErrProfileChanged
		}
		return replaceProfile(name, source, profilePlain, "")
	}
	return current.openPortable(source, access)
}

func (p profileProtection) openPortable(source *profileDB, access ProfileAccess) ([]byte, error) {
	var password string
	switch access.Action {
	case "":
		if access.Mode != "" || access.Password != "" {
			return nil, ErrProfileChanged
		}
	case "unlock":
		if p.Mode != profilePassword || access.Mode != "" || len(access.Session) != 0 {
			return nil, ErrProfileChanged
		}
		password = access.Password
	case "change":
		if p.Mode == profilePlain && access.Mode == profilePlain {
			return nil, ErrProfileChanged
		}
	default:
		return nil, ErrProfileChanged
	}
	key, err := p.unlock(source.file, password, access.Session)
	if err != nil {
		return nil, err
	}
	if access.Action == "change" {
		defer clear(key)
		if key != nil {
			source.records, err = secrets.New(key)
			if err != nil {
				return nil, err
			}
		}
		return replaceProfile(source.file.Path(), source, access.Mode, access.Password)
	}
	if err := source.Close(); err != nil {
		clear(key)
		return nil, err
	}
	return key, nil
}

func resumePortableFile(name string, key []byte) (*profileDB, error) {
	file, err := bbolt.Open(name, 0o600, &bbolt.Options{
		Timeout: time.Second,
		OpenFile: func(path string, flag int, mode os.FileMode) (*os.File, error) {
			return os.OpenFile(path, flag&^os.O_CREATE, mode)
		},
	})
	if err != nil {
		return nil, err
	}
	db := &profileDB{file: file}
	header, err := readProtection(file)
	if err == nil && (header.Version != profileVersion || (key != nil) != (header.Mode == profilePassword)) {
		err = ErrProfileChanged
	}
	if err == nil && key != nil {
		db.records, err = secrets.New(key)
	}
	if err == nil && db.records != nil {
		// Check every referenced value before migrations can write any defaults.
		err = db.View(func(tx *profileTx) error {
			return tx.eachRecord(func(_, _, value []byte) error {
				clear(value)
				return nil
			})
		})
	}
	if err == nil {
		err = db.initialize(filepath.Dir(name))
	}
	if err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}
