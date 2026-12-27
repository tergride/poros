package engine

import (
	"bytes"
	"encoding/json"
	"net/url"

	"github.com/sagernet/bbolt"
)

type backupMetadata struct {
	profiles  bool
	endpoints bool
	settings  *Settings
	otp       bool
}

func (m *backupMetadata) addGroup(link string, servers int) {
	m.profiles = m.profiles || link != "" || servers > 0
}

func (m backupMetadata) sensitiveParts() []string {
	parts := []string{}
	if m.profiles {
		parts = append(parts, BackupProfiles)
	}
	if m.endpoints {
		parts = append(parts, BackupRouting)
	}
	if m.settings != nil && sensitiveSettings(m.settings) {
		parts = append(parts, BackupSettings)
	}
	if m.otp {
		parts = append(parts, BackupOTP)
	}
	return parts
}

func sensitiveSettings(s *Settings) bool {
	// A custom DNS object can include authentication headers or client keys.
	if s.ProxyPassword != "" || s.WARPWireGuard.PrivateKey != "" || s.WARPMASQUE.PrivateKey != "" || s.DNSObject != "" {
		return true
	}
	for _, link := range []string{s.LatencyURL, s.SpeedTestURL} {
		if u, err := url.Parse(link); err == nil && u.User != nil {
			return true
		}
	}
	return false
}

func (f *backupFile) sensitiveParts() []string {
	m := backupMetadata{endpoints: len(f.Endpoints) > 0, settings: f.Settings, otp: len(f.OTP) > 0}
	for _, g := range f.Groups {
		m.addGroup(g.URL, max(g.Servers, len(f.Servers[g.ID])))
		if m.profiles {
			break
		}
	}
	return m.sensitiveParts()
}

// putJSON stores compact JSON. Check for an absent, nil or empty list without decoding its entries.
func backupListPresent(data []byte) bool {
	return data != nil && !bytes.Equal(data, []byte("null")) && !bytes.Equal(data, []byte("[]"))
}

// BackupSensitiveParts previews the sections needing a warning without opening stored secrets.
// Sealing preserves empty strings, so only the presence of a value matters here.
func (e *Engine) BackupSensitiveParts() ([]string, error) {
	var m backupMetadata
	err := e.db.View(func(tx *bbolt.Tx) error {
		if data := tx.Bucket(bucketSettings).Get(keySettings); data != nil {
			m.settings = &Settings{}
			if err := json.Unmarshal(data, m.settings); err != nil {
				return err
			}
		}
		m.endpoints = backupListPresent(tx.Bucket(bucketEndpoints).Get(keyEndpoints))
		m.otp = backupListPresent(tx.Bucket(bucketOTP).Get(keyOTP))
		cursor := tx.Bucket(bucketGroups).Cursor()
		for key, data := cursor.First(); key != nil && !m.profiles; key, data = cursor.Next() {
			var group struct {
				URL     string `json:"url"`
				Servers int    `json:"servers"`
			}
			if err := json.Unmarshal(data, &group); err != nil {
				return err
			}
			m.addGroup(group.URL, group.Servers)
			if !m.profiles {
				m.profiles = backupListPresent(tx.Bucket(bucketServers).Get(key))
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return m.sensitiveParts(), nil
}
