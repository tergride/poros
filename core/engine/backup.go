package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/secrets"
)

const (
	backupKind    = "poros-backup"
	backupVersion = 1
	// stopWait bounds the stop of the connection before a restore.
	stopWait = 20 * time.Second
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
	for _, p := range parts {
		if !slices.Contains(backupParts, p) {
			return invalidBackup("there is no part %q", p)
		}
	}
	return nil
}

// CreateBackup writes the parts asked for, in the order of backupParts.
func (e *Engine) CreateBackup(p BackupParts) (BackupFile, error) {
	if err := checkParts(p.Parts); err != nil {
		return BackupFile{}, err
	}
	if len(p.Parts) == 0 {
		return BackupFile{}, invalidBackup("a backup needs a part")
	}
	now := e.now()
	file := backupFile{Kind: backupKind, V: backupVersion, Version: e.UpdatesState().Current, Created: now.UnixMilli()}
	for _, part := range backupParts {
		if slices.Contains(p.Parts, part) {
			file.Parts = append(file.Parts, part)
		}
	}
	has := func(part string) bool { return slices.Contains(file.Parts, part) }
	err := e.db.View(func(tx *bbolt.Tx) error {
		if has(BackupSettings) {
			settings, err := readSettings(tx)
			if err != nil {
				return err
			}
			file.Settings = &settings
		}
		if has(BackupProfiles) {
			store, err := loadServers(tx)
			if err != nil {
				return err
			}
			file.Groups, file.Servers = store.groups, store.servers
		}
		if has(BackupRouting) {
			file.Presets = []copyRecord{}
			if err := tx.Bucket(bucketPresets).ForEach(func(key, _ []byte) error {
				var record copyRecord
				_, err := getJSON(tx, bucketPresets, key, &record)
				file.Presets = append(file.Presets, record)
				return err
			}); err != nil {
				return err
			}
			endpoints, err := loadEndpoints(tx)
			if err != nil {
				return err
			}
			file.Endpoints = nonNil(endpoints)
		}
		if has(BackupOTP) {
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
	data, err := json.MarshalIndent(file, "", "  ")
	if err == nil && p.Password != "" {
		data, err = sealBackup(file, p.Password)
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
	has := func(part string) bool { return slices.Contains(file.Parts, part) }
	if has(BackupProfiles) {
		if err := checkBackupServers(file); err != nil {
			return file, err
		}
	}
	if has(BackupRouting) {
		if err := e.checkBackupPresets(file.Presets); err != nil {
			return file, err
		}
		if err := checkBackupEndpoints(file.Endpoints); err != nil {
			return file, err
		}
	}
	if has(BackupSettings) {
		if file.Settings == nil {
			return file, invalidBackup("the settings are missing")
		}
		// Whether the preset and the server are there is settled when the parts are in place.
		check := *file.Settings
		if check.KillSwitch == legacyKillSwitch {
			check.KillSwitch = KillSwitchConnected
		}
		check.Preset, check.Server = standardPreset, ""
		if err := e.validateSettings(check); err != nil {
			return file, invalidBackup("settings: %v", err)
		}
	}
	if has(BackupOTP) {
		ids := map[string]bool{}
		for _, entry := range file.OTP {
			if entry.ID == "" || ids[entry.ID] {
				return file, invalidBackup("a code of OTP has no ID or the ID of another")
			}
			ids[entry.ID] = true
			if entry.Lost && entry.Secret == "" {
				continue
			}
			if problem := entry.entry().Check(); problem != nil {
				return file, invalidBackup("OTP: %v", problem)
			}
		}
	}
	return file, nil
}

func checkBackupServers(file backupFile) error {
	groups, servers := map[string]bool{}, map[string]bool{}
	for _, g := range file.Groups {
		switch {
		case g.ID == "" || groups[g.ID]:
			return invalidBackup("a group has no ID or the ID of another")
		case g.Kind != GroupSubscription && g.Kind != GroupManual:
			return invalidBackup("the group %q is of no known kind", g.ID)
		case g.Servers != len(file.Servers[g.ID]):
			return invalidBackup("the profile count of group %q does not match its list", g.ID)
		case g.Kind == GroupSubscription && (g.URL != "" || len(g.Lost) == 0) && checkSubscriptionURL(g.URL) != nil:
			return invalidBackup("the subscription %q has no valid link", g.ID)
		}
		groups[g.ID] = true
	}
	for groupID, list := range file.Servers {
		if !groups[groupID] {
			return invalidBackup("servers of the group %q, which is not in the backup", groupID)
		}
		for _, s := range list {
			if s.ID == "" || servers[s.ID] {
				return invalidBackup("a server has no ID or the ID of another")
			}
			servers[s.ID] = true
			// What lost its secrets on another computer comes as it is, and is checked when they are typed in again.
			if len(stillLost(s.Profile, s.Lost)) > 0 {
				continue
			}
			if err := s.Profile.Validate(); err != nil {
				return invalidBackup("the server %q: %v", s.Profile.Name, err)
			}
		}
	}
	return nil
}

func (e *Engine) checkBackupPresets(presets []copyRecord) error {
	ids, names := map[string]bool{}, map[string]bool{}
	for i, record := range presets {
		name := strings.ToLower(strings.TrimSpace(record.Name))
		switch {
		case record.ID == "" || ids[record.ID]:
			return invalidBackup("a preset has no ID or the ID of another")
		case name == "" || names[name]:
			return invalidBackup("a preset has no name or the name of another")
		}
		if _, ok := e.builtin(record.ID); ok {
			return invalidBackup("the preset %q has the ID of a built-in one", record.Name)
		}
		ids[record.ID], names[name] = true, true
		checked, err := e.checkedCopy(PresetCopy{
			ID: record.ID, Name: record.Name, BasedOn: record.BasedOn, Advanced: record.Advanced,
			Rules: record.Rules, DNS: record.DNS, DirectDNS: record.DirectDNS, Default: record.Default,
		})
		if err != nil {
			return invalidBackup("the preset %q: %v", record.Name, err)
		}
		checked.AddedAt = record.AddedAt
		presets[i] = checked
	}
	return nil
}

// checkBackupEndpoints checks each endpoint as its save would, and that IDs and names do not repeat.
func checkBackupEndpoints(endpoints []endpointRecord) error {
	for i, record := range endpoints {
		if record.ID == "" || slices.ContainsFunc(endpoints[:i], func(r endpointRecord) bool { return r.ID == record.ID }) {
			return invalidBackup("an endpoint has no ID or the ID of another")
		}
		if nameTakenBy(endpoints[:i], record.Profile.Name, record.ID) {
			return invalidBackup("two endpoints are named %q", record.Profile.Name)
		}
		// Only secrets lost on another computer leave an endpoint on with data it needs: it comes as it is.
		entry := record.entry()
		entry.On = entry.On && len(entry.Need) == 0
		if _, err := checkEndpoint(entry); err != nil {
			return invalidBackup("the endpoint %q: %v", record.Profile.Name, err)
		}
	}
	return nil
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

// RestoreBackup puts the chosen parts of a backup in place of the current ones, each whole, and leaves the rest. The
// connection stops first: its server and preset may go. The chosen server and preset that are gone afterwards give
// way to none and to the standard preset. Rights at sign-in in a backup of an earlier version are left out.
func (e *Engine) RestoreBackup(p BackupRestore) (BackupInfo, error) {
	file, err := e.readBackup(p.Text, p.Password)
	if err != nil {
		return BackupInfo{}, err
	}
	return e.restoreFile(file, p.Parts, nil)
}

// restoreFile accepts a validated backup. A reviewed import also carries the
// revision of the catalog against which its summary was calculated.
func (e *Engine) restoreFile(file backupFile, parts []string, reviewed *uint64) (BackupInfo, error) {
	if len(parts) == 0 {
		parts = file.Parts
	}
	for _, part := range parts {
		if !slices.Contains(file.Parts, part) {
			return BackupInfo{}, invalidBackup("the backup has no part %q", part)
		}
	}
	if reviewed != nil && *reviewed != e.catalogRevision.Load() {
		return BackupInfo{}, previewExpired()
	}
	has := func(part string) bool { return slices.Contains(parts, part) }
	if err := e.reserveRestore(); err != nil {
		return BackupInfo{}, err
	}
	defer e.finishRestore()
	if err := e.stopForRestore(); err != nil {
		return BackupInfo{}, err
	}

	// Commit the restored data and any repaired selection before notifying readers.
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if reviewed != nil && *reviewed != e.catalogRevision.Load() {
		return BackupInfo{}, previewExpired()
	}
	var previous, settings Settings
	err := e.db.Update(func(tx *bbolt.Tx) error {
		var err error
		if previous, err = readSettings(tx); err != nil {
			return err
		}
		if has(BackupProfiles) {
			for _, bucket := range [][]byte{bucketGroups, bucketServers} {
				if err := clearBucket(tx, bucket); err != nil {
					return err
				}
			}
			for i := range file.Groups {
				servers := nonNil(file.Servers[file.Groups[i].ID])
				if err := storeGroup(tx, &file.Groups[i], servers); err != nil {
					return err
				}
			}
		}
		if has(BackupRouting) {
			if err := clearBucket(tx, bucketPresets); err != nil {
				return err
			}
			for _, record := range file.Presets {
				if err := putJSON(tx, bucketPresets, []byte(record.ID), record); err != nil {
					return err
				}
			}
			if err := putJSON(tx, bucketEndpoints, keyEndpoints, nonNil(file.Endpoints)); err != nil {
				return err
			}
		}
		if has(BackupOTP) {
			if err := putJSON(tx, bucketOTP, keyOTP, nonNil(file.OTP)); err != nil {
				return err
			}
		}
		settings = previous
		if has(BackupSettings) {
			settings = *file.Settings
			settings.OnboardingDone = previous.OnboardingDone || settings.OnboardingDone
			if settings.KillSwitch == legacyKillSwitch {
				settings.KillSwitch = KillSwitchConnected
				if err := tx.Bucket(bucketMeta).Put(keyKillSwitchNotice, []byte{1}); err != nil {
					return err
				}
			}
		}
		if _, found, err := e.presetTx(tx, settings.Preset); err != nil {
			return err
		} else if !found {
			settings.Preset = standardPreset
		}
		if settings.Server != "" {
			if place, err := findServer(tx, settings.Server); err != nil {
				return err
			} else if !place.found() {
				settings.Server = ""
			}
		}
		if has(BackupSettings) {
			err = e.writeSettings(tx, settings)
		} else if err = e.validateSettingsTx(tx, settings); err == nil {
			err = storeSelection(tx, previous, settings)
		}
		if err != nil {
			return fmt.Errorf("the settings after the restore: %w", err)
		}
		return nil
	})
	if err != nil {
		return BackupInfo{}, err
	}
	if has(BackupProfiles) {
		e.profileGeneration.Add(1)
		e.catalogRevision.Add(1)
		e.forgetResults(nil, true)
	}
	e.settingsChanged(previous, settings)
	if groups, err := e.Groups(); err == nil {
		e.notify(EventGroupsChanged, groups)
	}
	e.notify(EventServersChanged, ServersChanged{})
	e.announcePresets()
	e.announceEndpoints()
	e.announceOTP()
	log.Printf("backup: restored %s from a backup of %s", strings.Join(parts, ", "), time.UnixMilli(file.Created).Format(time.DateTime))
	return backupInfo(file), nil
}

func clearBucket(tx *bbolt.Tx, name []byte) error {
	if err := tx.DeleteBucket(name); err != nil && !errors.Is(err, bbolt.ErrBucketNotFound) {
		return err
	}
	_, err := tx.CreateBucket(name)
	return err
}

// Reserve before checking idle. Waiting for Stop must not hold writeMu or lifecycle.
func (e *Engine) reserveRestore() error {
	e.conn.mu.Lock()
	defer e.conn.mu.Unlock()
	if err := e.conn.reservationError(); err != nil {
		return err
	}
	e.conn.restoring = true
	if e.conn.state.State == ConnectionIdle && e.conn.cancelStart != nil {
		// A canceled login may still have a continuation in the window.
		e.nextRequest()
		e.setState(e.conn.state)
	}
	return nil
}

func (e *Engine) finishRestore() {
	e.conn.mu.Lock()
	e.conn.restoring = false
	e.conn.mu.Unlock()
}

// stopForRestore stops the connection and waits for it to be down.
func (e *Engine) stopForRestore() error {
	if e.ConnectionState().State != ConnectionIdle {
		if _, err := e.StopConnection(); err != nil {
			return err
		}
	}
	deadline := time.Now().Add(stopWait)
	for {
		state := e.ConnectionState()
		if state.State == ConnectionIdle {
			if e.KillSwitchState().Error == ReasonKillSwitchReleaseFailed {
				return jsonrpc.Failed(ReasonKillSwitchReleaseFailed, "system block removal is not confirmed")
			}
			switch state.Error {
			case ReasonStopTimeout, ReasonKillSwitchReleaseFailed:
				return jsonrpc.Failed(state.Error, "could not confirm that the connection stopped")
			}
			return nil
		}
		if time.Now().After(deadline) {
			return jsonrpc.Failed(ReasonStopTimeout, "the connection did not stop for the restore")
		}
		time.Sleep(50 * time.Millisecond)
	}
}
