package engine

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"time"

	"github.com/sagernet/bbolt"

	"PorosCore/config"
	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/logontask"
)

// DefaultSettings are what a new data folder starts with. TUN and System are both off: the first Start asks.
func DefaultSettings() Settings {
	return Settings{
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
	}
}

// defaultSpeedTestURL is a download of 25 MB that answers fast from everywhere.
const defaultSpeedTestURL = "https://speed.cloudflare.com/__down?bytes=25000000"

// maxUpdateHours is a week: a longer interval is as good as no updates.
const maxUpdateHours = 7 * 24

func (e *Engine) Settings() (Settings, error) {
	var settings Settings
	err := e.db.View(func(tx *bbolt.Tx) error {
		var err error
		settings, err = readSettings(tx)
		return err
	})
	return settings, err
}

func readSettings(tx *bbolt.Tx) (Settings, error) {
	settings := DefaultSettings()
	_, err := getJSON(tx, bucketSettings, keySettings, &settings)
	return settings, err
}

// SetSettings replaces the settings as a whole and announces the result.
func (e *Engine) SetSettings(settings Settings) (Settings, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	return e.setSettings(settings)
}

// setSettings is SetSettings for a caller that holds writeMu. The check holds it too: a server or preset removed
// between the check and the write would stay chosen.
func (e *Engine) setSettings(settings Settings) (Settings, error) {
	var previous Settings
	if err := e.db.Update(func(tx *bbolt.Tx) error {
		var err error
		if previous, err = readSettings(tx); err != nil {
			return err
		}
		if e.helperGuard() && settings.KillSwitch != previous.KillSwitch {
			if state := e.ConnectionState(); state.Tun || state.State == ConnectionStarting && settings.Tun {
				return jsonrpc.Failed(ReasonTunBusy, "disconnect TUN before changing system protection")
			}
		}
		if !windowsTun && !e.helperGuard() && settings.Tun && settings.KillSwitch != KillSwitchOff && settings.KillSwitch != previous.KillSwitch {
			return jsonrpc.Failed(ReasonTunUnavailable, "system kill switch unavailable with TUN")
		}
		return e.writeSettings(tx, settings)
	}); err != nil {
		return Settings{}, err
	}
	e.settingsChanged(previous, settings)
	return settings, nil
}

func (e *Engine) patchSettings(_ context.Context, raw json.RawMessage) (any, error) {
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	settings, err := e.Settings()
	if err != nil {
		return nil, err
	}
	if err = jsonrpc.DecodeParams(raw, &settings); err != nil {
		return nil, err
	}
	return e.setSettings(settings)
}

func (e *Engine) writeSettings(tx *bbolt.Tx, settings Settings) error {
	if err := e.validateSettingsTx(tx, settings); err != nil {
		return err
	}
	return putJSON(tx, bucketSettings, keySettings, settings)
}

func (e *Engine) settingsChanged(previous, settings Settings) {
	e.notify(EventSettingsChanged, settings)
	go e.syncSystemProxy()
	if settings.KillSwitch != previous.KillSwitch {
		go e.syncKillSwitch(previous.KillSwitch)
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

// dropAdminAutostart takes rights at sign-in out of the stored settings: earlier versions had that setting and made a
// task of the Task Scheduler for it. A task that may be there is marked for removal, which the core it starts at the
// next sign-in does, or the cleanup. The other settings stay as they were stored, secrets sealed.
func dropAdminAutostart(db *bbolt.DB, dataDir string) error {
	return db.Update(func(tx *bbolt.Tx) error {
		bucket := tx.Bucket(bucketSettings)
		data := bucket.Get(keySettings)
		if data == nil {
			return nil
		}
		var fields map[string]json.RawMessage
		// Settings that do not decode are told by Settings.
		if json.Unmarshal(data, &fields) != nil {
			return nil
		}
		on, found := fields["adminAutostart"]
		if !found {
			return nil
		}
		if string(on) == "true" {
			if err := logontask.MarkRemoval(dataDir); err != nil {
				return err
			}
		}
		delete(fields, "adminAutostart")
		data, err := json.Marshal(fields)
		if err != nil {
			return err
		}
		return bucket.Put(keySettings, data)
	})
}

func (e *Engine) validateSettings(settings Settings) error {
	return e.db.View(func(tx *bbolt.Tx) error { return e.validateSettingsTx(tx, settings) })
}

func (e *Engine) validateSettingsTx(tx *bbolt.Tx, settings Settings) error {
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
	if !slices.Contains([]string{KillSwitchOff, KillSwitchConnected, KillSwitchAlways}, settings.KillSwitch) {
		return jsonrpc.Failed(ReasonInvalidValue, "killSwitch must be off, connected or always, not %q", settings.KillSwitch)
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
	if settings.SpeedTestMode == SpeedTestSimple && !strings.HasPrefix(settings.SpeedTestURL, "http://") && !strings.HasPrefix(settings.SpeedTestURL, "https://") {
		return jsonrpc.Failed(ReasonInvalidValue, "the simple speed test downloads an http:// or https:// address")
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
