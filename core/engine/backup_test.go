package engine

import (
	"encoding/json"
	"strings"
	"testing"
)

// backupSource is an engine with a group of the user's, a preset, a code of OTP and settings of its own.
func backupSource(t *testing.T) (*Engine, string, string, string) {
	t.Helper()
	e, _ := openTest(t, tempDir(t))
	server, preset, code := fillBackupSource(t, e)
	return e, server, preset, code
}

func fillBackupSource(t *testing.T, e *Engine) (string, string, string) {
	t.Helper()
	added, err := e.AddServers(AddServers{NewGroup: "Mine", Text: "trojan://pw@trojan.example.com:443?sni=example.com#Home"})
	if err != nil {
		t.Fatal(err)
	}
	rule := PresetRule{Conditions: []RuleCondition{{Kind: CondSuffix, Values: []string{"example.org"}}}, Action: ActionDirect}
	preset, err := e.SavePreset(PresetCopy{BasedOn: "all", Name: "Home", Rules: []PresetRule{rule}})
	if err != nil {
		t.Fatal(err)
	}
	code, err := e.SaveOTP(totp("GitHub", "JBSWY3DPEHPK3PXP"))
	if err != nil {
		t.Fatal(err)
	}
	settings, _ := e.Settings()
	settings.Server, settings.Preset, settings.LogLines = added.IDs[0], preset.ID, 700
	if _, err = e.SetSettings(settings); err != nil {
		t.Fatal(err)
	}
	return added.IDs[0], preset.ID, code.ID
}

func TestRestoreDiscardsResultsOnlyForProfileRestore(t *testing.T) {
	e, id, _, _ := backupSource(t)
	file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	e.latency.results[id] = -1
	for _, part := range []string{BackupSettings, BackupProfiles} {
		if _, err := e.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{part}}); err != nil {
			t.Fatal(err)
		}
		if (e.latencyOf(id) == 0) != (part == BackupProfiles) {
			t.Fatalf("unexpected result after restoring %s", part)
		}
	}
}

func TestVLESSVerificationMigration(t *testing.T) {
	dir := tempDir(t)
	e, err := Open(Config{DataDir: dir, Version: "0.8.1"})
	if err != nil {
		t.Fatal(err)
	}
	p := newProvider(t)
	link := "vless://" + testUUID + "@old.example.com:443?security=tls&sni=front.example"
	p.serve(200, link)
	sub, err := e.AddSubscription(t.Context(), AddSubscription{URL: p.url})
	if err != nil {
		e.Close()
		t.Fatal(err)
	}
	old, err := e.Servers(ServersQuery{})
	if err != nil || len(old) != 1 {
		e.Close()
		t.Fatal("legacy profile missing")
	}
	id := old[0].ID
	mine, err := e.AddServers(AddServers{NewGroup: "Mine", Text: vless("exit.example", "Exit")})
	if err != nil {
		e.Close()
		t.Fatal(err)
	}
	chain, err := e.SaveServer(SaveServer{GroupID: mine.Group.ID, Profile: chainProfile(id, mine.IDs[0])})
	if err != nil {
		e.Close()
		t.Fatal(err)
	}
	settings, _ := e.Settings()
	settings.Server = id
	if _, err = e.SetSettings(settings); err != nil {
		e.Close()
		t.Fatal(err)
	}
	e.Close()
	e, _ = openTest(t, dir)
	for _, names := range []string{"", "first.example,second.example"} {
		if names != "" {
			p.serve(200, link+"&vcn="+names)
			if _, err = e.UpdateSubscription(t.Context(), sub.Group.ID); err != nil {
				t.Fatal(err)
			}
		}
		for _, password := range []string{"", "test password"} {
			file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupSettings}, Password: password})
			if err != nil {
				t.Fatal(err)
			}
			if names == "" && password == "" && strings.Contains(file.Text, "verify_peer_cert_by_name") {
				t.Fatal("old profile should omit verification names")
			}
			target, _ := openTest(t, tempDir(t))
			if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Password: password}); err != nil {
				t.Fatal(err)
			}
			settings, err := target.Settings()
			if err != nil || settings.Server != id {
				t.Fatal("the selected server changed")
			}
			restored, err := target.Server(ByID{ID: chain.ID})
			if err != nil || restored.Profile.Chain == nil || strings.Join(restored.Profile.Chain.Servers, ",") != id+","+mine.IDs[0] {
				t.Fatal("chain order changed")
			}
			s, err := target.Server(ByID{ID: id})
			if err != nil || s.Profile.VLESS == nil || s.Profile.VLESS.UUID != testUUID || s.Profile.VLESS.NeedsXray() != (names != "") || strings.Join(s.Profile.VLESS.TLS.VerifyPeerCertByName, ",") != names {
				t.Fatalf("restored VLESS profile: %v", err)
			}
		}
	}
}

func TestBackupThereAndBack(t *testing.T) {
	source, serverID, presetID, codeID := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupOTP, BackupProfiles, BackupSettings, BackupRouting}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(file.Name, "poros-backup-") || !strings.HasSuffix(file.Name, ".json") {
		t.Errorf("name: %s", file.Name)
	}

	target, events := openTest(t, tempDir(t))
	info, err := target.InspectBackup(BackupText{Text: file.Text})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(info.Parts, ",") != "profiles,routing,settings,otp" || info.Groups != 1 || info.Servers != 1 || info.Presets != 1 || info.Codes != 1 || info.Created == 0 {
		t.Errorf("info: %+v", info)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text}); err != nil {
		t.Fatal(err)
	}
	if p, found, _ := target.serverProfile(serverID); !found || p.Server != "trojan.example.com" {
		t.Errorf("the server keeps its ID: %+v %t", p, found)
	}
	if groups, _ := target.Groups(); len(groups) != 1 || groups[0].Name != "Mine" || groups[0].Servers != 1 {
		t.Errorf("groups: %+v", groups)
	}
	if copy, err := target.PresetCopy(presetID); err != nil || copy.Name != "Home" || len(copy.Rules) != 1 {
		t.Errorf("preset: %+v %v", copy, err)
	}
	if entry, err := target.OTPEntry(codeID); err != nil || entry.Name != "GitHub" {
		t.Errorf("code: %+v %v", entry, err)
	}
	if settings, _ := target.Settings(); settings.Server != serverID || settings.Preset != presetID || settings.LogLines != 700 {
		t.Errorf("settings: %s %s %d", settings.Server, settings.Preset, settings.LogLines)
	}
	seen := map[string]bool{}
	for _, ev := range *events {
		seen[ev.method] = true
	}
	for _, method := range []string{EventGroupsChanged, EventServersChanged, EventPresetsChanged, EventSettingsChanged, EventOTPChanged} {
		if !seen[method] {
			t.Errorf("no %s after the restore", method)
		}
	}
}

func TestBackupLimitsThePreviewToDeclaredParts(t *testing.T) {
	source, _, _, _ := backupSource(t)
	export, err := source.CreateBackup(BackupParts{Parts: backupParts})
	if err != nil {
		t.Fatal(err)
	}
	var file backupFile
	if err := json.Unmarshal([]byte(export.Text), &file); err != nil {
		t.Fatal(err)
	}
	file.Parts = []string{BackupProfiles}
	file.Endpoints = []endpointRecord{{ID: "omitted"}}
	data, err := json.Marshal(file)
	if err != nil {
		t.Fatal(err)
	}

	e, _ := openTest(t, tempDir(t))
	check := func(info BackupInfo) {
		t.Helper()
		if len(info.Parts) != 1 || info.Parts[0] != BackupProfiles || info.Groups != 1 || info.Servers != 1 ||
			info.Presets != 0 || info.Endpoints != 0 || info.Codes != 0 {
			t.Errorf("unexpected summary for profiles alone: %+v", info)
		}
	}
	parsed, err := e.readBackup(string(data), "")
	if err != nil {
		t.Fatal(err)
	}
	if parsed.Settings != nil || parsed.OTP != nil || parsed.Presets != nil || parsed.Endpoints != nil {
		t.Error("the reader retained data from undeclared sections")
	}
	info, err := e.InspectBackup(BackupText{Text: string(data)})
	if err != nil {
		t.Fatal(err)
	}
	check(info)
	if _, err := e.RestoreBackup(BackupRestore{Text: string(data), Parts: []string{BackupOTP}}); reason(err) != ReasonInvalidBackup {
		t.Fatalf("undeclared OTP section: %v", err)
	}
	info, err = e.RestoreBackup(BackupRestore{Text: string(data)})
	if err != nil {
		t.Fatal(err)
	}
	check(info)

	sealed, err := sealBackup(file, "test backup")
	if err != nil {
		t.Fatal(err)
	}
	preview, err := e.PreviewMobile(t.Context(), "backup", string(sealed), "", "test backup", "")
	if err != nil || preview.Backup == nil || preview.Routing {
		t.Fatalf("profiles-only mobile preview: %v", err)
	}
	check(*preview.Backup)
	if err := preview.Confirm(preview.Token, true); err == nil {
		t.Error("mobile accepted an unlisted routing section")
	}
}

func TestBackupRestoresOnlyTheChosenParts(t *testing.T) {
	source, _, _, _ := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupRouting, BackupSettings, BackupOTP}})
	if err != nil {
		t.Fatal(err)
	}
	target, _ := openTest(t, tempDir(t))
	own, _ := target.SaveOTP(totp("Mail", "KRSXG5BAMFZXG5BA"))
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{BackupProfiles}}); err != nil {
		t.Fatal(err)
	}
	if codes, _ := target.OTPCodes(); len(codes) != 1 || codes[0].ID != own.ID {
		t.Errorf("the codes stay: %+v", codes)
	}
	if presets, _ := target.Presets(); len(presets) != 2 {
		t.Errorf("only the built-in presets: %+v", presets)
	}
	// The settings stayed, and their server, which the backup did not choose here, is none.
	if settings, _ := target.Settings(); settings.LogLines != DefaultSettings().LogLines || settings.Server != "" {
		t.Errorf("settings: %d %q", settings.LogLines, settings.Server)
	}
	// Settings without their preset take the standard one.
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{BackupSettings}}); err != nil {
		t.Fatal(err)
	}
	if settings, _ := target.Settings(); settings.Preset != standardPreset || settings.LogLines != 700 {
		t.Errorf("settings without their preset: %s %d", settings.Preset, settings.LogLines)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Parts: []string{"traffic"}}); reason(err) != ReasonInvalidBackup {
		t.Errorf("an unknown part: %v", err)
	}
}

// A backup that an earlier version made holds rights at sign-in: they are left out, and the rest comes back.
func TestBackupOfAnEarlierVersionWithRightsAtSignIn(t *testing.T) {
	source, serverID, _, _ := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupRouting, BackupSettings}})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err = json.Unmarshal([]byte(file.Text), &raw); err != nil {
		t.Fatal(err)
	}
	raw["settings"].(map[string]any)["adminAutostart"] = true
	raw["settings"].(map[string]any)["runAsAdmin"] = true
	raw["settings"].(map[string]any)["killSwitch"] = "always"
	raw["settings"].(map[string]any)["tun"] = true
	raw["settings"].(map[string]any)["systemProxy"] = true
	delete(raw["settings"].(map[string]any), "onboardingDone")
	earlier, _ := json.Marshal(raw)

	target, _ := openTest(t, tempDir(t))
	current := DefaultSettings()
	current.OnboardingDone = true
	if _, err := target.SetSettings(current); err != nil {
		t.Fatal(err)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: string(earlier), Parts: []string{BackupProfiles}}); err != nil || target.Info().KillSwitchMigrated || target.Info().ConnectionModeMigrated {
		t.Fatalf("restoring just profiles must not migrate settings: %v", err)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: string(earlier)}); err != nil {
		t.Fatal(err)
	}
	if settings, _ := target.Settings(); settings.KillSwitch != KillSwitchConnected || !target.Info().KillSwitchMigrated {
		t.Fatal("the restored legacy setting must migrate with a notice")
	}
	if settings, _ := target.Settings(); !settings.Tun || settings.SystemProxy || !target.Info().ConnectionModeMigrated {
		t.Fatal("only a restore that includes the old combined mode should select TUN and notify")
	}
	if settings, _ := target.Settings(); settings.Server != serverID || settings.LogLines != 700 {
		t.Errorf("settings: %s %d", settings.Server, settings.LogLines)
	}
	if settings, _ := target.Settings(); !settings.OnboardingDone {
		t.Error("restoring an older backup must not repeat first run")
	}
}

func TestBackupRequiresCompleteGroups(t *testing.T) {
	e, id, _, _ := backupSource(t)
	export, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles}})
	if err != nil {
		t.Fatal(err)
	}
	var file backupFile
	if err := json.Unmarshal([]byte(export.Text), &file); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, 2, 1} {
		file.Groups[0].Servers = count
		if count == 1 {
			file.Servers = nil
		}
		data, _ := json.Marshal(file)
		if _, err := e.InspectBackup(BackupText{Text: string(data)}); reason(err) != ReasonInvalidBackup {
			t.Errorf("inspection with count %d: %v", count, err)
		}
		if _, err := e.RestoreBackup(BackupRestore{Text: string(data)}); reason(err) != ReasonInvalidBackup {
			t.Errorf("restore with count %d: %v", count, err)
		}
		if _, found, err := e.serverProfile(id); err != nil || !found {
			t.Fatalf("original profile lost: %v", err)
		}
	}
	file.Groups[0].Servers = 0
	data, _ := json.Marshal(file)
	if info, err := e.RestoreBackup(BackupRestore{Text: string(data)}); err != nil || info.Servers != 0 || info.Groups != 1 {
		t.Fatalf("empty group: %+v, %v", info, err)
	}
}

func TestBackupRequiresPartsBeforeRestore(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	for _, text := range []string{
		`{"kind":"poros-backup","v":1}`,
		`{"kind":"poros-backup","v":1,"parts":[]}`,
	} {
		if _, err := e.InspectBackup(BackupText{Text: text}); reason(err) != ReasonInvalidBackup {
			t.Errorf("inspecting a backup without parts: %v", err)
		}
		if _, err := e.RestoreBackup(BackupRestore{Text: text}); reason(err) != ReasonInvalidBackup {
			t.Errorf("restoring a backup without parts: %v", err)
		}
	}
}

func TestBackupRestoresCheckedEndpoints(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	entry := testEndpoint(t, " Office ")
	entry.Profile.OpenVPN.Password = ""
	record := endpointRecord{
		ID: "office", On: true, Profile: entry.Profile, Need: []string{SignInPassword},
		Rules: []PresetRule{
			rule(CondSuffix, "example.org", ActionEndpoint),
			rule(CondSuffix, "wiki.example.org", ActionEndpoint),
		},
	}
	file := backupFile{Kind: backupKind, V: backupVersion, Parts: []string{BackupRouting}, Endpoints: []endpointRecord{record}}
	text := func() string {
		data, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	if _, err := e.RestoreBackup(BackupRestore{Text: text()}); err != nil {
		t.Fatal(err)
	}
	got, err := e.EndpointEntry(record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Profile.Name != "Office" || len(got.Rules) != 2 || got.Rules[0].Conditions[0].Values[0] != "wiki.example.org" {
		t.Error("restored endpoint differs from the checked name or rule order")
	}
	if !got.On || len(got.Need) != 1 || got.Need[0] != SignInPassword || got.Profile.OpenVPN.Password != "" {
		t.Error("restoring a pending endpoint changed its activation or sign-in requirements")
	}

	other := record
	other.ID = "other"
	other.Profile.Name = "OFFICE"
	file.Endpoints = append(file.Endpoints, other)
	if _, err := e.InspectBackup(BackupText{Text: text()}); reason(err) != ReasonInvalidBackup {
		t.Errorf("inspection with conflicting endpoint names: %v", err)
	}
	if _, err := e.RestoreBackup(BackupRestore{Text: text()}); reason(err) != ReasonInvalidBackup {
		t.Errorf("restore with conflicting endpoint names: %v", err)
	}
	if list, err := e.Endpoints(); err != nil || len(list) != 1 || list[0].ID != record.ID {
		t.Error("invalid backup replaced the original endpoint")
	}
}

func TestBackupRestoresNormalizedRules(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	record := copyRecord{ID: "custom", Name: "Work", AddedAt: 123, Rules: []PresetRule{
		rule(CondSuffix, "example.org", ActionDirect), rule(CondSuffix, "a.example.org", ActionProxy),
		rule(CondIP, "192.0.2.0/24", ActionDirect), rule(CondIP, "192.0.2.7/32", ActionProxy),
	}}
	file := backupFile{Kind: backupKind, V: backupVersion, Parts: []string{BackupRouting}, Presets: []copyRecord{record}}
	data, _ := json.Marshal(file)
	if _, err := e.RestoreBackup(BackupRestore{Text: string(data)}); err != nil {
		t.Fatal(err)
	}
	got, found, err := e.copyRecord(record.ID)
	if err != nil || !found || got.AddedAt != record.AddedAt || len(got.Rules) != 4 ||
		got.Rules[0].Action != ActionProxy || got.Rules[2].Action != ActionProxy {
		t.Fatalf("restored rules: %+v, %v", got, err)
	}
	file.Presets[0].Rules = append(record.Rules, record.Rules[0])
	data, _ = json.Marshal(file)
	if _, err := e.InspectBackup(BackupText{Text: string(data)}); reason(err) != ReasonInvalidBackup {
		t.Errorf("duplicate rules: %v", err)
	}
}

func TestBackupSubscriptionURL(t *testing.T) {
	e, _ := openTest(t, tempDir(t))
	p := newProvider(t)
	p.serve(200, vless("example.org", "A"))
	url := strings.Replace(p.url, "http:", "HtTp:", 1) + "/Case?Name=Value"
	added, err := e.AddSubscription(t.Context(), AddSubscription{URL: url})
	if err != nil {
		t.Fatal(err)
	}
	for _, password := range []string{"", "test"} {
		file, err := e.CreateBackup(BackupParts{Parts: []string{BackupProfiles}, Password: password})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = e.RestoreBackup(BackupRestore{Text: file.Text, Password: password}); err != nil {
			t.Fatal(err)
		}
		if group, err := e.subscription(added.Group.ID); err != nil || group.URL != url {
			t.Fatalf("subscription URL changed: %v", err)
		}
	}
	if err := checkBackupServers(backupFile{Groups: []groupRecord{{ID: "g", Kind: GroupSubscription, URL: "https://"}}}); err == nil {
		t.Fatal("accepted a URL without a host")
	}
}

func TestBackupWithAWrongPartChangesNothing(t *testing.T) {
	source, _, _, _ := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: []string{BackupProfiles, BackupOTP}})
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err = json.Unmarshal([]byte(file.Text), &raw); err != nil {
		t.Fatal(err)
	}
	for _, list := range raw["servers"].(map[string]any) {
		server := list.([]any)[0].(map[string]any)
		server["profile"].(map[string]any)["server"] = ""
	}
	broken, _ := json.Marshal(raw)

	target, _ := openTest(t, tempDir(t))
	own, _ := target.SaveOTP(totp("Mail", "KRSXG5BAMFZXG5BA"))
	for name, text := range map[string]string{
		"a server without its address": string(broken),
		"no JSON":                      "poros",
		"another kind":                 `{"kind":"poros-route","v":1,"parts":[]}`,
		"a later version":              `{"kind":"poros-backup","v":2,"parts":[]}`,
	} {
		if _, err := target.RestoreBackup(BackupRestore{Text: text}); reason(err) != ReasonInvalidBackup {
			t.Errorf("%s: %v", name, err)
		}
	}
	if codes, _ := target.OTPCodes(); len(codes) != 1 || codes[0].ID != own.ID {
		t.Errorf("nothing changed: %+v", codes)
	}
	if groups, _ := target.Groups(); len(groups) != 0 {
		t.Errorf("no groups came: %+v", groups)
	}
}

// A backup with a password shows nothing of what it holds, and only its password opens it.
func TestBackupWithAPassword(t *testing.T) {
	source, serverID, _, codeID := backupSource(t)
	file, err := source.CreateBackup(BackupParts{Parts: backupParts, Password: "correct horse"})
	if err != nil {
		t.Fatal(err)
	}
	var outer map[string]json.RawMessage
	if err = json.Unmarshal([]byte(file.Text), &outer); err != nil || len(outer) != 3 || outer["sealed"] == nil {
		t.Fatalf("a sealed backup: %s, %v", file.Text, err)
	}
	for _, open := range []string{"trojan.example.com", "JBSWY3DPEHPK3PXP", "GitHub", "parts"} {
		if strings.Contains(file.Text, open) {
			t.Errorf("%s lies open in a sealed backup", open)
		}
	}

	target, _ := openTest(t, tempDir(t))
	if _, err = target.InspectBackup(BackupText{Text: file.Text}); reason(err) != ReasonBackupPassword {
		t.Errorf("without its password: %v", err)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Password: "correct horse "}); reason(err) != ReasonBackupPasswordWrong {
		t.Errorf("a wrong password: %v", err)
	}
	if groups, _ := target.Groups(); len(groups) != 0 {
		t.Fatalf("a refused restore changed the groups: %+v", groups)
	}
	info, err := target.InspectBackup(BackupText{Text: file.Text, Password: "correct horse"})
	if err != nil || info.Servers != 1 || info.Codes != 1 || len(info.Parts) != len(backupParts) {
		t.Fatalf("info: %+v, %v", info, err)
	}
	if _, err = target.RestoreBackup(BackupRestore{Text: file.Text, Password: "correct horse"}); err != nil {
		t.Fatal(err)
	}
	if p, found, _ := target.serverProfile(serverID); !found || p.Trojan.Password != "pw" {
		t.Errorf("the restored server: %+v %t", p, found)
	}
	if entry, err := target.OTPEntry(codeID); err != nil || entry.Secret != "JBSWY3DPEHPK3PXP" {
		t.Errorf("the restored code: %+v %v", entry, err)
	}

	// A password given for a backup without one is not needed.
	plain, err := source.CreateBackup(BackupParts{Parts: backupParts})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = target.InspectBackup(BackupText{Text: plain.Text, Password: "correct horse"}); err != nil {
		t.Errorf("a plain backup with a password: %v", err)
	}
}
