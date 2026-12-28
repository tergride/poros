package engine

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/secrets"
)

const (
	profileVersion  = 1
	profilePlain    = "plain"
	profilePassword = "password"
	profileContext  = "poros windows profile key v1"
)

var (
	keyProtection      = []byte("protection")
	keyPending         = []byte("profileReplacement")
	ErrProfileLocked   = errors.New("the profile needs a master password")
	ErrProfilePassword = errors.New("the profile password was not accepted")
	ErrProfileChoice   = errors.New("the profile needs a migration choice")
	ErrProfileChanged  = errors.New("the profile protection has changed")
)

// ProfileAccess is passed only by the authenticated desktop host during startup.
// For "change", Session opens the old file and Password belongs to the new one.
type ProfileAccess struct {
	Action   string `json:"action,omitempty"`
	Mode     string `json:"mode,omitempty"`
	Password string `json:"password,omitempty"`
	Session  []byte `json:"session,omitempty"`
}

func (a ProfileAccess) automatic() bool {
	return a.Action == "" && a.Mode == "" && a.Password == "" && len(a.Session) == 0
}

type profileProtection struct {
	Version int                     `json:"version"`
	Mode    string                  `json:"mode"`
	Key     *secrets.PasswordSealed `json:"key,omitempty"`
}

func newProtection(mode, password string) (profileProtection, []byte, error) {
	header := profileProtection{Version: profileVersion, Mode: mode}
	if mode == profilePlain && password == "" {
		return header, nil, nil
	}
	if mode != profilePassword || password == "" {
		return profileProtection{}, nil, ErrProfileChanged
	}
	key, err := secrets.NewKey()
	if err != nil {
		return profileProtection{}, nil, err
	}
	wrapped, err := secrets.SealWithPassword(key, password, profileContext)
	if err != nil {
		clear(key)
		return profileProtection{}, nil, err
	}
	header.Key = &wrapped
	return header, key, nil
}

func readProtection(file *bbolt.DB) (profileProtection, error) {
	var header profileProtection
	err := file.View(func(tx *bbolt.Tx) error {
		meta := tx.Bucket(bucketMeta)
		protected := tx.Bucket(bucketProtected) != nil
		marker := meta != nil && bytes.Equal(meta.Get(keyDataKey), secrets.PortableMarker())
		if !marker {
			if protected || meta != nil && meta.Get(keyProtection) != nil {
				return ErrKeyUnavailable
			}
			return nil
		}
		raw := meta.Get(keyProtection)
		if len(raw) > 4096 || json.Unmarshal(raw, &header) != nil || header.Version != profileVersion {
			return ErrKeyUnavailable
		}
		switch header.Mode {
		case profilePassword:
			if protected && header.Key != nil && header.Key.ValidProfileKey() {
				return nil
			}
		case profilePlain:
			if !protected && header.Key == nil {
				return nil
			}
		}
		return ErrKeyUnavailable
	})
	return header, err
}

// A session key is accepted only if it authenticates the directory and its
// exact header. A stale key must not turn a different file into an empty one.
func (p profileProtection) unlock(file *bbolt.DB, password string, session []byte) ([]byte, error) {
	if p.Mode != profilePassword {
		if password != "" || len(session) != 0 {
			return nil, ErrProfileChanged
		}
		return nil, nil
	}
	var key []byte
	if password != "" {
		var err error
		key, err = p.Key.OpenWithPassword(password, profileContext)
		if err != nil {
			return nil, ErrProfilePassword
		}
	} else if len(session) == secrets.KeySize {
		key = bytes.Clone(session)
	} else {
		return nil, ErrProfileLocked
	}
	box, err := secrets.New(key)
	if err == nil {
		err = file.View(func(tx *bbolt.Tx) error {
			_, err := readProfileRecords(tx, box)
			return err
		})
	}
	if err != nil {
		clear(key)
		if password == "" {
			return nil, ErrProfileLocked
		}
		return nil, ErrKeyUnavailable
	}
	return key, nil
}

func (p profileProtection) initialize(file *bbolt.DB, key []byte) (*profileDB, error) {
	header, err := json.Marshal(p)
	if err != nil {
		return nil, err
	}
	db := &profileDB{file: file}
	if p.Mode == profilePassword {
		db.records, err = secrets.New(key)
		if err != nil {
			return nil, err
		}
	}
	err = file.Update(func(tx *bbolt.Tx) error {
		meta, err := tx.CreateBucket(bucketMeta)
		if err != nil {
			return err
		}
		if err := meta.Put(keyDataKey, secrets.PortableMarker()); err != nil {
			return err
		}
		if err := meta.Put(keyProtection, header); err != nil {
			return err
		}
		if db.records != nil {
			return newProfileRecords(tx, db.records, header)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return db, nil
}
