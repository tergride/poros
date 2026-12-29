package engine

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/secrets"
)

const (
	backupKind    = "poros-backup"
	backupVersion = 1
)

var backupParts = []string{BackupProfiles, BackupRouting, BackupSettings, BackupOTP}

// backupFile is a backup as written: the parts it has, each as the core stores it. The traffic history, the logs and
// the results of tests are not in it.
type backupFile struct {
	Kind      string                    `json:"kind"`
	V         int                       `json:"v"`
	Version   string                    `json:"version"`
	Created   int64                     `json:"created"`
	Parts     []string                  `json:"parts"`
	Groups    []groupRecord             `json:"groups,omitempty"`
	Servers   map[string][]serverRecord `json:"servers,omitempty"`
	Presets   []copyRecord              `json:"presets,omitempty"`
	Endpoints []endpointRecord          `json:"endpoints,omitempty"`
	Settings  *Settings                 `json:"settings,omitempty"`
	OTP       []OTPEntry                `json:"otp,omitempty"`
}

// sealedBackup is a backup sealed with a password: only its kind and version are open.
type sealedBackup struct {
	Kind   string                  `json:"kind"`
	V      int                     `json:"v"`
	Sealed *secrets.PasswordSealed `json:"sealed,omitempty"`
}

func invalidBackup(format string, args ...any) error {
	return jsonrpc.Failed(ReasonInvalidBackup, format, args...)
}

func checkParts(parts []string) error {
	if len(parts) == 0 {
		return invalidBackup("a backup needs a part")
	}
	for _, p := range parts {
		if !slices.Contains(backupParts, p) {
			return invalidBackup("there is no part %q", p)
		}
	}
	return nil
}

func (file backupFile) has(part string) bool {
	return slices.Contains(file.Parts, part)
}

// Keep the same sections for the summary, the retained mobile preview and the transaction.
func (file backupFile) only(parts []string) backupFile {
	file.Parts = parts
	if !file.has(BackupProfiles) {
		file.Groups, file.Servers = nil, nil
	}
	if !file.has(BackupRouting) {
		file.Presets, file.Endpoints = nil, nil
	}
	if !file.has(BackupSettings) {
		file.Settings = nil
	}
	if !file.has(BackupOTP) {
		file.OTP = nil
	}
	return file
}

// CreateBackup writes the parts asked for, in the order of backupParts.
func (e *Engine) CreateBackup(p BackupParts) (BackupFile, error) {
	if err := checkParts(p.Parts); err != nil {
		return BackupFile{}, err
	}
	now := e.now()
	file := backupFile{Kind: backupKind, V: backupVersion, Version: e.UpdatesState().Current, Created: now.UnixMilli()}
	for _, part := range backupParts {
		if slices.Contains(p.Parts, part) {
			file.Parts = append(file.Parts, part)
		}
	}
	err := e.db.View(func(tx *profileTx) error {
		if file.has(BackupSettings) {
			settings, err := readSettings(tx)
			if err != nil {
				return err
			}
			file.Settings = &settings
		}
		if file.has(BackupProfiles) {
			store, err := loadServers(tx)
			if err != nil {
				return err
			}
			file.Groups, file.Servers = store.groups, store.servers
		}
		if file.has(BackupRouting) {
			file.Presets = []copyRecord{}
			for key := range tx.keys(bucketPresets) {
				var record copyRecord
				if _, err := getJSON(tx, bucketPresets, key, &record); err != nil {
					return err
				}
				file.Presets = append(file.Presets, record)
			}
			endpoints, err := loadEndpoints(tx)
			if err != nil {
				return err
			}
			file.Endpoints = nonNil(endpoints)
		}
		if file.has(BackupOTP) {
			entries, err := loadOTP(tx)
			file.OTP = nonNil(entries)
			return err
		}
		return nil
	})
	if err != nil {
		return BackupFile{}, err
	}
	if p.RequireNoSecrets && p.Password == "" && len(file.sensitiveParts()) != 0 {
		return BackupFile{}, jsonrpc.Failed(ReasonBackupChanged, "the selected backup parts now contain sensitive data")
	}
	var data []byte
	if p.Password != "" {
		data, err = sealBackup(file, p.Password)
	} else {
		data, err = json.MarshalIndent(file, "", "  ")
	}
	if err != nil {
		return BackupFile{}, err
	}
	return BackupFile{Name: "poros-backup-" + now.Format("2006-01-02") + ".json", Text: string(data)}, nil
}

func sealBackup(file backupFile, password string) ([]byte, error) {
	data, err := json.Marshal(file)
	if err != nil {
		return nil, err
	}
	sealed, err := secrets.SealWithPassword(data, password, backupKind)
	if err != nil {
		return nil, err
	}
	return json.MarshalIndent(sealedBackup{Kind: backupKind, V: backupVersion, Sealed: &sealed}, "", "  ")
}

// openBackup gives the JSON of a backup: a sealed one opened with its password, any other as it is, for readBackup
// to tell what is wrong with it.
func openBackup(text, password string) ([]byte, error) {
	data := []byte(strings.TrimSpace(text))
	var sealed sealedBackup
	if json.Unmarshal(data, &sealed) != nil || sealed.Sealed == nil || sealed.Kind != backupKind || sealed.V != backupVersion {
		return data, nil
	}
	if password == "" {
		return nil, jsonrpc.Failed(ReasonBackupPassword, "the backup is sealed with a password")
	}
	plain, err := sealed.Sealed.OpenWithPassword(password, backupKind)
	switch {
	case errors.Is(err, secrets.ErrWrongPassword):
		return nil, jsonrpc.Failed(ReasonBackupPasswordWrong, "the password does not open the backup")
	case err != nil:
		return nil, invalidBackup("%v", err)
	}
	return plain, nil
}

// readBackup reads a backup and checks the parts it has, each as its own save would: a backup with a part that
// cannot be taken is refused whole.
func (e *Engine) readBackup(text, password string) (backupFile, error) {
	var file backupFile
	data, err := openBackup(text, password)
	if err != nil {
		return file, err
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return file, invalidBackup("the file is no JSON of a backup: %v", err)
	}
	if file.Kind != backupKind {
		return file, invalidBackup("the file is no backup of Poros")
	}
	if file.V != backupVersion {
		return file, invalidBackup("the backup is of version %d, and this Poros reads version %d", file.V, backupVersion)
	}
	if err := checkParts(file.Parts); err != nil {
		return file, err
	}
	file = file.only(file.Parts)
	if err := e.checkBackup(file); err != nil {
		return backupFile{}, err
	}
	return file, nil
}

func backupInfo(file backupFile) BackupInfo {
	info := BackupInfo{Created: file.Created, Version: file.Version, Parts: nonNil(file.Parts), Groups: len(file.Groups), Presets: len(file.Presets),
		Endpoints: len(file.Endpoints), Codes: len(file.OTP)}
	for _, list := range file.Servers {
		info.Servers += len(list)
	}
	return info
}

// InspectBackup tells what a backup holds, after the same checks as a restore.
func (e *Engine) InspectBackup(p BackupText) (BackupInfo, error) {
	file, err := e.readBackup(p.Text, p.Password)
	if err != nil {
		return BackupInfo{}, err
	}
	return backupInfo(file), nil
}
