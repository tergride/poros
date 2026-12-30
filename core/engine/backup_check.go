package engine

import (
	"slices"
	"strings"
)

func (e *Engine) checkBackup(file backupFile) error {
	if file.has(BackupProfiles) {
		if err := checkBackupServers(file); err != nil {
			return err
		}
	}
	if file.has(BackupRouting) {
		if err := e.checkBackupPresets(file.Presets); err != nil {
			return err
		}
		if err := checkBackupEndpoints(file.Endpoints); err != nil {
			return err
		}
	}
	if file.has(BackupSettings) {
		if file.Settings == nil {
			return invalidBackup("the settings are missing")
		}
		// Whether the preset and the server are there is settled when the parts are in place.
		check := *file.Settings
		if check.Tun {
			check.SystemProxy = false
		}
		if check.KillSwitch == legacyKillSwitch {
			check.KillSwitch = KillSwitchConnected
		}
		check.Preset, check.Server = standardPreset, ""
		if err := e.validateSettings(check); err != nil {
			return invalidBackup("settings: %v", err)
		}
	}
	if file.has(BackupOTP) {
		ids := map[string]bool{}
		for _, entry := range file.OTP {
			if entry.ID == "" || ids[entry.ID] {
				return invalidBackup("a code of OTP has no ID or the ID of another")
			}
			ids[entry.ID] = true
			if entry.Lost && entry.Secret == "" {
				continue
			}
			if problem := entry.entry().Check(); problem != nil {
				return invalidBackup("OTP: %v", problem)
			}
		}
	}
	return nil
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
		// Only secrets lost on another computer leave an endpoint on with data it needs: it comes as it is.
		entry := record.entry()
		entry.On = entry.On && len(entry.Need) == 0
		checked, err := checkEndpoint(entry)
		if err != nil {
			return invalidBackup("the endpoint %q: %v", record.Profile.Name, err)
		}
		if nameTakenBy(endpoints[:i], checked.Profile.Name, record.ID) {
			return invalidBackup("two endpoints are named %q", checked.Profile.Name)
		}
		// Keep the saved On and Need together so a pending endpoint stays out of the active set.
		endpoints[i].Profile = checked.Profile
		endpoints[i].Rules = checked.Rules
	}
	return nil
}
