package engine

import (
	"fmt"
	"log"
	"strings"
	"time"

	"PorosCore/internal/jsonrpc"
)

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
		if !file.has(part) {
			return BackupInfo{}, invalidBackup("the backup has no part %q", part)
		}
	}
	if reviewed != nil && *reviewed != e.catalogRevision.Load() {
		return BackupInfo{}, previewExpired()
	}
	info := backupInfo(file)
	file = file.only(parts)
	if err := e.reserveDataChange(ReasonRestoreInProgress, true); err != nil {
		return BackupInfo{}, err
	}
	defer e.finishDataChange(ReasonRestoreInProgress)
	if err := e.stopForDataChange(false); err != nil {
		return BackupInfo{}, err
	}
	if e.KillSwitchState().GuardUnknown {
		return BackupInfo{}, jsonrpc.Failed(ReasonKillSwitchReleaseFailed, "stop the connection to verify system block removal before restoring data")
	}

	// Commit the restored data and any repaired selection before notifying readers.
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	if reviewed != nil && *reviewed != e.catalogRevision.Load() {
		return BackupInfo{}, previewExpired()
	}
	var previous, settings Settings
	err := e.db.Update(func(tx *profileTx) error {
		var err error
		if previous, err = readSettings(tx); err != nil {
			return err
		}
		if err = file.restoreRecords(tx); err != nil {
			return err
		}
		settings, err = e.restoreSettings(tx, previous, file.Settings)
		return err
	})
	if err != nil {
		return BackupInfo{}, err
	}
	if file.has(BackupProfiles) {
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
	return info, nil
}

func (file backupFile) restoreRecords(tx *profileTx) error {
	if file.has(BackupProfiles) {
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
	if file.has(BackupRouting) {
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
	if file.has(BackupOTP) {
		return putJSON(tx, bucketOTP, keyOTP, nonNil(file.OTP))
	}
	return nil
}

// Without a settings section, repair only references to records replaced in this transaction.
func (e *Engine) restoreSettings(tx *profileTx, previous Settings, incoming *Settings) (Settings, error) {
	settings := previous
	if incoming != nil {
		settings = *incoming
		if settings.Tun && settings.SystemProxy {
			settings.SystemProxy = false
			if err := tx.mark(keyConnectionModeNotice, true); err != nil {
				return Settings{}, err
			}
		}
		settings.OnboardingDone = previous.OnboardingDone || settings.OnboardingDone
		if settings.KillSwitch == legacyKillSwitch {
			settings.KillSwitch = KillSwitchConnected
			if err := tx.mark(keyKillSwitchNotice, true); err != nil {
				return Settings{}, err
			}
		}
	}
	if _, found, err := e.presetTx(tx, settings.Preset); err != nil {
		return Settings{}, err
	} else if !found {
		settings.Preset = standardPreset
	}
	if settings.Server != "" {
		if place, err := findServer(tx, settings.Server); err != nil {
			return Settings{}, err
		} else if !place.found() {
			settings.Server = ""
		}
	}
	var err error
	if incoming != nil {
		err = e.writeSettings(tx, settings)
	} else if err = e.validateSettingsTx(tx, settings); err == nil {
		err = storeSelection(tx, previous, settings)
	}
	if err != nil {
		return Settings{}, fmt.Errorf("the settings after the restore: %w", err)
	}
	return settings, nil
}
