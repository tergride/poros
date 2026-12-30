package engine

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/logontask"
)

// DefaultSettings are what a new data folder starts with. TUN and System are both off: the first Start asks.
func DefaultSettings() Settings {
	return Settings{SettingsFields: SettingsFields{
		UIMode:                 "simple",
		Preset:                 "all",
		CheckIP:                true,
		RealityOnXray:          true,
		MuxProtocol:            "smux",
		MuxConcurrency:         defaultMuxConcurrency,
		NTPServer:              defaultNTPServer,
		NTPPort:                defaultNTPPort,
		NTPInterval:            defaultNTPInterval,
		NTPOutbound:            config.OutboundDirect,
		LogLines:               defaultLogLines,
		Stats:                  true,
		TrafficHistory:         true,
		TunMTU:                 defaultTunMTU,
		TunStrictRoute:         true,
		TunIPv4:                TunIPv4Default,
		TunIPv6:                TunIPv6Default,
		TunBypass:              TunBypassDefault,
		LatencyTimeout:         int(defaultLatencyTimeout / time.Millisecond),
		LatencyConcurrency:     defaultLatencyConcurrency,
		DNSRouting:             DNSRoutingAuto,
		DNSHosts:               true,
		DNSCache:               true,
		DNSCacheSize:           defaultDNSCacheSize,
		DNSTimeout:             defaultDNSTimeout,
		WARPMode:               WARPModeWireGuard,
		SubscriptionAutoUpdate: true,
		ShowChanges:            true,
		AutoConnect:            true,
		CloseToTray:            true,
		KillSwitch:             KillSwitchConnected,
		TextSize:               "normal",
		UpdateCheck:            true,
		SpeedTestMode:          SpeedTestFull,
		SpeedTestURL:           defaultSpeedTestURL,
		MenuKeys:               MenuKeys{Search: "Ctrl+K", Paste: "Ctrl+V"},
	}}
}

// defaultSpeedTestURL is a download of 25 MB that answers fast from everywhere.
const defaultSpeedTestURL = "https://speed.cloudflare.com/__down?bytes=25000000"

// maxUpdateHours is a week: a longer interval is as good as no updates.
const maxUpdateHours = 7 * 24

func (e *Engine) Settings() (Settings, error) {
	var settings Settings
	err := e.db.View(func(tx *profileTx) error {
		var err error
		settings, err = readSettings(tx)
		return err
	})
	return settings, err
}

func readSettings(tx *profileTx) (Settings, error) {
	settings := DefaultSettings()
	_, err := getJSON(tx, bucketSettings, keySettings, &settings)
	return settings, err
}

// SetSettings replaces the settings as a whole and announces the result.
func (e *Engine) SetSettings(settings Settings) (Settings, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.editSettingsLocked(func(record *Settings) error {
		*record = settings
		return nil
	})
}

func (e *Engine) patchSettings(_ context.Context, raw json.RawMessage) (any, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return settingsReply(e.editSettingsLocked(func(record *Settings) error {
		return jsonrpc.DecodeParams(raw, record)
	}))
}

// Apply assignments to the stored values so an omitted secret survives even
// when this computer cannot open it. An explicit empty string still clears it.
// The caller holds writeMu until the committed view has been published.
func (e *Engine) editSettingsLocked(edit func(*Settings) error) (Settings, error) {
	var previous, settings Settings
	if err := e.db.Update(func(tx *profileTx) error {
		stored := DefaultSettings()
		if _, err := decodeStoredJSON(tx, bucketSettings, keySettings, &stored); err != nil {
			return err
		}
		previous = stored
		if box := tx.fields; box != nil {
			openValue(box, &previous)
		}
		record := stored
		if err := edit(&record); err != nil {
			return err
		}
		record.OnboardingDone = previous.OnboardingDone || record.OnboardingDone
		settings = record
		if record.ProxyPassword == stored.ProxyPassword {
			settings.ProxyPassword = previous.ProxyPassword
		}
		if record.WARPWireGuard.PrivateKey == stored.WARPWireGuard.PrivateKey {
			settings.WARPWireGuard.PrivateKey = previous.WARPWireGuard.PrivateKey
		}
		if record.WARPMASQUE.PrivateKey == stored.WARPMASQUE.PrivateKey {
			settings.WARPMASQUE.PrivateKey = previous.WARPMASQUE.PrivateKey
		}
		if e.helperGuard() && settings.KillSwitch != previous.KillSwitch {
			if state := e.ConnectionState(); state.Tun || state.State == ConnectionStarting && settings.Tun {
				return jsonrpc.Failed(ReasonTunBusy, "disconnect TUN before changing system protection")
			}
		}
		if !e.helperGuard() && settings.Tun && settings.KillSwitch != KillSwitchOff && settings.KillSwitch != previous.KillSwitch {
			return jsonrpc.Failed(ReasonTunUnavailable, "system kill switch unavailable with TUN")
		}
		if err := e.validateSettingsTx(tx, settings); err != nil {
			return err
		}
		return putJSON(tx, bucketSettings, keySettings, record)
	}); err != nil {
		return Settings{}, err
	}
	e.settingsChanged(previous, settings)
	return settings, nil
}

func (e *Engine) writeSettings(tx *profileTx, settings Settings) error {
	if err := e.validateSettingsTx(tx, settings); err != nil {
		return err
	}
	return putJSON(tx, bucketSettings, keySettings, settings)
}

func (e *Engine) settingsChanged(previous, settings Settings) {
	if previous.UpdateBeta != settings.UpdateBeta {
		e.changeUpdateChannel(settings.UpdateBeta)
	}
	e.notify(EventSettingsChanged, settings.view())
	e.updateApplied(func(a *appliedConnection) {
		a.changed = connectionSettingsChanged(a.settings, settings)
		if a == e.conn.applied && e.conn.state.State == ConnectionStarting && startIntentChanged(a.settings, settings) {
			a.intentChanged = true
		}
	})
	// A browser can wait for minutes while the start owns the lifecycle. Let a
	// new protection policy take effect without waiting for the old approval.
	if startIntentChanged(previous, settings) {
		if login := e.ConnectionState().Login; login != nil {
			_, _ = e.finishBrowserLogin(browserResult{ID: login.ID, Status: "cancelled"})
		}
	}
	go e.syncSystemProxy()
	if settings.KillSwitch != previous.KillSwitch {
		go e.syncKillSwitch()
	} else if settings.Tun != previous.Tun || settings.Preset != previous.Preset || settings.AllowLAN != previous.AllowLAN || settings.IPv6 != previous.IPv6 ||
		dnsChanged(settings, previous) || proxyChanged(settings, previous) || tunChanged(settings, previous) {
		go e.restartRefusal()
	}
	switch {
	case settings.CheckIP && !previous.CheckIP:
		go e.requestNetworkCheck()
	case !settings.CheckIP && previous.CheckIP:
		e.clearNetworkCheck()
	}
}

var (
	keyKillSwitchNotice     = []byte("killSwitchNotice")
	keyConnectionModeNotice = []byte("connectionModeNotice")
	keyResumeServer         = []byte("resumeServer")
)

const legacyKillSwitch = "always"

// Work on the encoded fields so that secrets stay sealed and unknown settings survive.
func migrateSettings(tx *profileTx, dataDir string) error {
	data, err := tx.get(bucketSettings, keySettings)
	if err != nil || data == nil {
		return err
	}
	var fields map[string]json.RawMessage
	// Settings that do not decode are told by Settings.
	if json.Unmarshal(data, &fields) != nil {
		return nil
	}
	on, found := fields["adminAutostart"]
	_, runAsAdmin := fields["runAsAdmin"]
	combined := string(fields["tun"]) == "true" && string(fields["systemProxy"]) == "true"
	var mode string
	migrate := json.Unmarshal(fields["killSwitch"], &mode) == nil && mode == legacyKillSwitch
	var keys map[string]json.RawMessage
	removeWizard := json.Unmarshal(fields["menuKeys"], &keys) == nil && keys["wizard"] != nil
	if !found && !runAsAdmin && !migrate && !removeWizard && !combined {
		return nil
	}
	if combined {
		fields["systemProxy"] = json.RawMessage("false")
		if err := tx.mark(keyConnectionModeNotice, true); err != nil {
			return err
		}
	}
	if removeWizard {
		delete(keys, "wizard")
		raw, err := json.Marshal(keys)
		if err != nil {
			return err
		}
		fields["menuKeys"] = raw
	}
	if migrate {
		fields["killSwitch"], _ = json.Marshal(KillSwitchConnected)
		if err := tx.mark(keyKillSwitchNotice, true); err != nil {
			return err
		}
	}
	if string(on) == "true" {
		if err := logontask.MarkRemoval(dataDir); err != nil {
			return err
		}
	}
	delete(fields, "adminAutostart")
	delete(fields, "runAsAdmin")
	data, err = json.Marshal(fields)
	if err != nil {
		return err
	}
	return tx.put(bucketSettings, keySettings, data)
}

func (e *Engine) validateSettings(settings Settings) error {
	return e.db.View(func(tx *profileTx) error { return e.validateSettingsTx(tx, settings) })
}

func (e *Engine) validateSettingsTx(tx *profileTx, settings Settings) error {
	if settings.Tun && settings.SystemProxy {
		return jsonrpc.Failed(ReasonInvalidValue, "choose either TUN or the system proxy")
	}
	if !slices.Contains([]string{"simple", "advanced"}, settings.UIMode) {
		return jsonrpc.Failed(ReasonInvalidValue, "uiMode must be simple or advanced, not %q", settings.UIMode)
	}
	if !slices.Contains([]string{"", "en", "ru"}, settings.Language) {
		return jsonrpc.Failed(ReasonInvalidValue, "language must be empty, en or ru, not %q", settings.Language)
	}
	if _, found, err := e.presetTx(tx, settings.Preset); err != nil || !found {
		return jsonrpc.Failed(ReasonUnknownPreset, "there is no preset %q", settings.Preset)
	}
	if settings.Server != "" {
		if place, err := findServer(tx, settings.Server); err != nil || !place.found() {
			return jsonrpc.Failed(ReasonNotFound, "there is no server %q", settings.Server)
		}
	}
	if !slices.Contains([]string{KillSwitchOff, KillSwitchConnected}, settings.KillSwitch) {
		return jsonrpc.Failed(ReasonInvalidValue, "killSwitch must be off or connected, not %q", settings.KillSwitch)
	}
	if !slices.Contains([]string{"normal", "large"}, settings.TextSize) {
		return jsonrpc.Failed(ReasonInvalidValue, "textSize must be normal or large, not %q", settings.TextSize)
	}
	if settings.SubscriptionUpdateHours < 0 || settings.SubscriptionUpdateHours > maxUpdateHours {
		return jsonrpc.Failed(ReasonInvalidValue, "subscriptionUpdateHours must be from 0 to %d, not %d", maxUpdateHours, settings.SubscriptionUpdateHours)
	}
	if !slices.Contains([]string{"", "1.2", "1.3"}, settings.SubscriptionTLS) {
		return jsonrpc.Failed(ReasonInvalidValue, "subscriptionTls must be empty, 1.2 or 1.3, not %q", settings.SubscriptionTLS)
	}
	if !slices.Contains([]string{SpeedTestFull, SpeedTestDownload, SpeedTestUpload, SpeedTestSimple, SpeedTestCountry}, settings.SpeedTestMode) {
		return jsonrpc.Failed(ReasonInvalidValue, "unknown speed test mode %q", settings.SpeedTestMode)
	}
	badLatency := settings.LatencyURL != "" && !validHTTPURL(settings.LatencyURL)
	badSpeed := settings.SpeedTestMode == SpeedTestSimple && !validHTTPURL(settings.SpeedTestURL)
	if badLatency || badSpeed {
		// Earlier versions checked just the scheme. Let unrelated settings still be saved.
		previous, err := readSettings(tx)
		if err != nil {
			return err
		}
		if badLatency && settings.LatencyURL != previous.LatencyURL {
			return jsonrpc.Failed(ReasonInvalidValue, "the delay test needs a valid HTTP or HTTPS address")
		}
		if badSpeed && (settings.SpeedTestURL != previous.SpeedTestURL || settings.SpeedTestMode != previous.SpeedTestMode) {
			return jsonrpc.Failed(ReasonInvalidValue, "the simple speed test needs a valid HTTP or HTTPS address")
		}
	}
	if !slices.Contains([]string{"", "1.1"}, settings.SubscriptionHTTP) {
		return jsonrpc.Failed(ReasonInvalidValue, "subscriptionHttp must be empty or 1.1, not %q", settings.SubscriptionHTTP)
	}
	if err := validateWARP(settings); err != nil {
		return err
	}
	if err := validateInbound(settings); err != nil {
		return err
	}
	if err := validateTun(settings); err != nil {
		return err
	}
	if err := validateProtocols(settings); err != nil {
		return err
	}
	if err := validateNTP(settings); err != nil {
		return err
	}
	if _, err := parseDeviceData(settings.DeviceData); err != nil {
		return jsonrpc.Failed(ReasonInvalidValue, "deviceData: %v", err)
	}
	if settings.LogLines < minLogLines || settings.LogLines > maxLogLines {
		return jsonrpc.Failed(ReasonInvalidValue, "logLines must be from %d to %d, not %d", minLogLines, maxLogLines, settings.LogLines)
	}
	if err := checkKeys(settings.Hotkeys, settings.MenuKeys); err != nil {
		return err
	}
	return validateDNS(settings)
}
