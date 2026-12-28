package engine

import (
	"strings"
	"testing"
)

func TestPortableEngineProtectedRestore(t *testing.T) {
	const profilePasswordText = "test profile password"
	const backupPassword = "test backup password"
	dir := tempDir(t)
	e, _ := openTest(t, dir)
	if e.Info().ProfileProtection != profilePlain {
		t.Fatal("a new portable profile should start in plain mode")
	}
	f := fillSecrets(t, e)
	backup, err := e.CreateBackup(BackupParts{Parts: backupParts, Password: backupPassword})
	if err != nil {
		t.Fatal("could not export the original profile")
	}
	if err := e.Close(); err != nil {
		t.Fatal("could not close the original profile")
	}

	openProtected := func(access ProfileAccess) *Engine {
		t.Helper()
		current, session, err := OpenWithProfile(Config{DataDir: dir}, access)
		clear(session)
		if err != nil {
			t.Fatal("could not open the protected profile")
		}
		t.Cleanup(func() { current.Close() })
		if current.Info().ProfileProtection != profilePassword {
			t.Fatal("the engine did not report password protection")
		}
		if groups, err := current.Groups(); err != nil || len(groups) != 2 {
			t.Fatal("unexpected groups in the protected profile")
		}
		server, err := current.Server(ByID{ID: f.server})
		if err != nil || server.Profile.Trojan == nil || server.Profile.Trojan.Password != mineSecret {
			t.Fatal("the original server credential was lost")
		}
		custom, err := current.Server(ByID{ID: f.custom})
		if err != nil || custom.Profile.Custom == nil || !strings.Contains(string(custom.Profile.Custom.JSON), customPassword) {
			t.Fatal("the custom outbound was lost")
		}
		if link, err := current.revealSubscription(ByID{ID: f.sub}); err != nil || link.URL != f.provider.url {
			t.Fatal("the subscription link changed")
		}
		endpoint, err := current.EndpointEntry(f.endpoint)
		if err != nil || endpoint.Profile.OpenVPN == nil ||
			endpoint.Profile.OpenVPN.Password != endpointSecret || endpoint.Profile.OpenVPN.Key != f.key {
			t.Fatal("the endpoint credentials changed")
		}
		if otp, err := current.OTPEntry(f.otp); err != nil || otp.Lost || otp.Secret != otpSecret {
			t.Fatal("the OTP entry changed")
		}
		settings, err := current.Settings()
		if err != nil || settings.Server != f.server || settings.ProxyPassword != proxySecret || settings.WARPWireGuard.PrivateKey != warpKey {
			t.Fatal("the server selection or protected settings changed")
		}
		return current
	}

	protected := openProtected(ProfileAccess{Action: "change", Mode: profilePassword, Password: profilePasswordText})
	if err := errorsOf(protected.RemoveGroup(f.mine), protected.RemoveGroup(f.sub),
		protected.RemoveEndpoint(f.endpoint), protected.RemoveOTP(f.otp)); err != nil {
		t.Fatal("could not remove the original records before restore")
	}
	if _, err := protected.AddGroup(AddGroup{Name: "After backup"}); err != nil {
		t.Fatal("could not add a group after the backup")
	}
	if _, err := protected.SetSettings(DefaultSettings()); err != nil {
		t.Fatal("could not reset the settings before restore")
	}
	restore := BackupRestore{Text: backup.Text, Password: profilePasswordText}
	if _, err := protected.RestoreBackup(restore); reason(err) != ReasonBackupPasswordWrong {
		t.Fatal("the profile password must not open the independent backup")
	}
	restore.Password = backupPassword
	if _, err := protected.RestoreBackup(restore); err != nil {
		t.Fatal("could not restore the backup into the protected profile")
	}
	if err := protected.Close(); err != nil {
		t.Fatal("could not close the restored profile")
	}
	openProtected(ProfileAccess{Action: "unlock", Password: profilePasswordText})
}

func TestPortableProtectedMobileBackup(t *testing.T) {
	const master, password = "test profile password", "test backup password"
	dir := tempDir(t)
	initial, _ := openTest(t, dir)
	if err := initial.Close(); err != nil {
		t.Fatal("could not close the new portable profile")
	}
	access := ProfileAccess{Action: "change", Mode: profilePassword, Password: master}
	desktop, session, err := OpenWithProfile(Config{DataDir: dir}, access)
	clear(session)
	if err != nil {
		t.Fatal("could not enable portable profile protection")
	}
	defer desktop.Close()
	if desktop.Info().ProfileProtection != profilePassword {
		t.Fatal("expected a password-protected portable profile")
	}
	link := "trojan://" + mineSecret + "@proxy.example:443?sni=proxy.example#Home"
	added, err := desktop.AddServers(AddServers{NewGroup: "Mobile", Text: link})
	if err != nil || len(added.IDs) != 1 {
		t.Fatal("could not add the test server")
	}
	backup, err := desktop.CreateBackup(BackupParts{Parts: []string{BackupProfiles}, Password: password})
	if err != nil {
		t.Fatal("could not export the protected profile")
	}

	ring := profileTestKeyring{}
	cfg := Config{DataDir: tempDir(t), Keyring: ring}
	openMobile := func() *Engine {
		t.Helper()
		e, err := Open(cfg)
		if err != nil {
			t.Fatal("could not open the mobile profile")
		}
		t.Cleanup(func() { e.Close() })
		return e
	}
	mobile := openMobile()
	preview := func(pass string) (*MobilePreview, error) {
		return mobile.PreviewMobile(t.Context(), "backup", backup.Text, "", pass, "")
	}
	if _, err := preview(master); reason(err) != ReasonBackupPasswordWrong {
		t.Fatal("the profile password must not open the mobile backup")
	}
	ready, err := preview(password)
	if err != nil || ready.Count != 1 || ready.Unsupported != 0 {
		t.Fatal("expected one compatible server in the mobile preview")
	}
	if err := ready.Confirm(ready.Token, false); err != nil {
		t.Fatal("could not restore the mobile backup")
	}
	if err := mobile.Close(); err != nil {
		t.Fatal("could not close the restored mobile profile")
	}
	if len(ring) == 0 {
		t.Fatal("the mobile profile did not use the system keyring")
	}
	server, err := openMobile().Server(ByID{ID: added.IDs[0]})
	if err != nil || server.Profile.Trojan == nil || server.Profile.Trojan.Password != mineSecret {
		t.Fatal("the mobile profile lost the restored server credential")
	}
}
