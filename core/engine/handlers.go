package engine

import (
	"context"
	"encoding/json"
	"runtime"

	C "github.com/sagernet/sing-box/constant"
	"github.com/xtls/xray-core/core"

	"PorosCore/internal/jsonrpc"
	"PorosCore/internal/marker"
	"PorosCore/internal/network"
	"PorosCore/internal/qr"
	"PorosCore/profile"
)

const windowsTun = runtime.GOOS == "windows"
const nativeWindowsTun = windowsTun && !serviceTun

type pfPermission interface {
	resetAllowed() bool
	allowReset(bool) error
}

func (e *Engine) pfReset() string {
	p, ok := e.guard.(pfPermission)
	if !ok {
		return ""
	}
	if p.resetAllowed() {
		return "allowed"
	}
	return "required"
}

func (e *Engine) helperGuard() bool {
	_, helper, _ := e.guardCapabilities()
	return helper
}

func (e *Engine) guardCapabilities() (native, helper bool, pfReset string) {
	_, usesHelper := e.guard.(interface{ usesNetworkHelper() })
	pfReset = e.pfReset()
	return nativeWindowsTun && e.guard != nil && !usesHelper, usesHelper && pfReset != "required", pfReset
}

func (e *Engine) Info() AppInfo {
	helper := network.Status()
	nativeGuard, helperGuard, pfReset := e.guardCapabilities()
	systemProxy := e.sysProxy.Supported()
	e.conn.mu.Lock()
	resume := e.conn.resumeServer
	e.conn.mu.Unlock()
	var migrated, modeMigrated bool
	var protection string
	_ = e.db.View(func(tx *profileTx) error {
		migrated = tx.flag(keyKillSwitchNotice)
		modeMigrated = tx.flag(keyConnectionModeNotice)
		if tx.records != nil {
			protection = profilePassword
		} else if tx.fields == nil {
			protection = profilePlain
		}
		return nil
	})
	return AppInfo{
		ResumeServer: resume, ProfileProtection: protection,
		KillSwitchMigrated: migrated, ConnectionModeMigrated: modeMigrated,
		SingBox: C.Version, Xray: core.Version(), DataDir: e.dataDir,
		Elevated: elevated(), CanElevate: nativeWindowsTun,
		TunSupported: windowsTun || helper != "", NetworkHelper: helper, WindowsTunCore: network.WorkerRole(),
		TunRequiresElevation: nativeWindowsTun, TunStrictRouteSupported: windowsTun,
		WindowsFirewallPrompt: runtime.GOOS == "windows",
		SystemProxyWinInet:    runtime.GOOS == "windows" && systemProxy,
		SystemProxySupported:  systemProxy,
		NativeGuard:           nativeGuard, HelperGuard: helperGuard, PFReset: pfReset,
		ScreenScanSupported:    qr.ScreenSupported,
		GlobalHotkeysSupported: runtime.GOOS == "windows",
		URLSchemeSupported:     runtime.GOOS == "windows",
	}
}

// The caller holds the connection lifecycle. A proxy-only refusal does not use the helper.
func (e *Engine) helperInUse() bool {
	if e.conn.running != nil && e.conn.running.tun {
		return true
	}
	e.ks.mu.Lock()
	defer e.ks.mu.Unlock()
	return e.ks.mayHaveSystemBlock()
}

func (e *Engine) networkHelper(ctx context.Context, p NetworkAction) (AppInfo, error) {
	if p.Action == "allowPFReset" || p.Action == "denyPFReset" {
		permission, ok := e.guard.(pfPermission)
		if !ok {
			return AppInfo{}, jsonrpc.Failed(ReasonInvalidValue, "PF unavailable")
		}
		if !e.conn.lifecycle.TryLock() {
			return AppInfo{}, jsonrpc.Failed(ReasonTunBusy, "connection busy")
		}
		defer e.conn.lifecycle.Unlock()
		if e.helperInUse() {
			return AppInfo{}, jsonrpc.Failed(ReasonTunBusy, "stop system protection first")
		}
		if err := permission.allowReset(p.Action == "allowPFReset"); err != nil {
			return AppInfo{}, jsonrpc.Failed(ReasonKillSwitchFailed, "could not save PF permission")
		}
		return e.Info(), nil
	}
	if p.Action != "check" && p.Action != "install" && p.Action != "remove" {
		return AppInfo{}, jsonrpc.Failed(ReasonInvalidValue, "unknown network action")
	}
	if !serviceTun && network.Status() == "" {
		return AppInfo{}, jsonrpc.Failed(ReasonTunUnavailable, "network helper unavailable")
	}
	if p.Action != "remove" {
		if serviceTun && marker.Taken(marker.Tun) {
			return AppInfo{}, startRefusal(tunTaken())
		}
		s, err := e.Settings()
		if err != nil {
			return AppInfo{}, err
		}
		if problems := tunPreflight(s); problems != "" {
			return AppInfo{}, jsonrpc.Failed(ReasonTunUnavailable, "%s", problems)
		}
	}
	if p.Action != "check" {
		if !e.conn.lifecycle.TryLock() {
			return AppInfo{}, jsonrpc.Failed(ReasonTunBusy, "connection busy")
		}
		defer e.conn.lifecycle.Unlock()
		if e.helperInUse() {
			return AppInfo{}, jsonrpc.Failed(ReasonTunBusy, "disconnect TUN first")
		}
		if err := network.Manage(ctx, p.Action); err != nil {
			return AppInfo{}, jsonrpc.Failed(ReasonTunUnavailable, "%v", err)
		}
	}
	return e.Info(), nil
}

// Handlers is the full native RPC surface. The shell checks window access before forwarding a call.
func (e *Engine) Handlers() map[string]jsonrpc.Handler {
	return joinHandlers(
		e.appHandlers(),
		e.catalogHandlers(),
		e.routingHandlers(),
		e.connectionHandlers(),
		e.diagnosticsHandlers(),
		e.dataHandlers(),
		e.shellHandlers(),
	)
}

func joinHandlers(groups ...map[string]jsonrpc.Handler) map[string]jsonrpc.Handler {
	handlers := make(map[string]jsonrpc.Handler)
	for _, group := range groups {
		for method, handler := range group {
			if _, exists := handlers[method]; exists {
				panic("duplicate RPC method: " + method)
			}
			handlers[method] = handler
		}
	}
	return handlers
}

func (e *Engine) acknowledgeNotice(key []byte) jsonrpc.Handler {
	return noParams(func() (any, error) {
		return nil, e.db.Update(func(tx *profileTx) error {
			return tx.mark(key, false)
		})
	})
}

func (e *Engine) appHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodAppInfo:                      noParams(func() (AppInfo, error) { return e.Info(), nil }),
		MethodAppAcknowledgeKillSwitch:     e.acknowledgeNotice(keyKillSwitchNotice),
		MethodAppAcknowledgeConnectionMode: e.acknowledgeNotice(keyConnectionModeNotice),
		MethodNetworkHelper:                withContext(e.networkHelper),
		MethodAppDebugInfo:                 noParams(e.DebugInfo),
		MethodSettingsGet:                  noParams(func() (SettingsView, error) { return settingsReply(e.Settings()) }),
		MethodSettingsReveal:               withParams(e.revealSetting),
		MethodSettingsSet:                  e.patchSettings,
		MethodDNSCheck:                     withParams(func(p DNSObject) (any, error) { return nil, checkDNSObject(p.Object) }),
		MethodWARPRegister: withContext(func(ctx context.Context, p WARPRegister) (SettingsView, error) {
			return settingsReply(e.RegisterWARP(ctx, p))
		}),
		MethodCleanupScan:     noParams(func() (CleanupReport, error) { return e.ScanCleanup(), nil }),
		MethodCleanupRun:      noParams(e.RunCleanup),
		MethodUpdatesState:    noParams(func() (UpdateState, error) { return e.UpdatesState(), nil }),
		MethodUpdatesCheck:    noParams(e.CheckUpdates),
		MethodProgramsRunning: noParams(RunningPrograms),
	}
}

func (e *Engine) catalogHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodGroupsList:          noParams(e.Groups),
		MethodGroupsAdd:           withParams(e.AddGroup),
		MethodGroupsRename:        withParams(e.RenameGroup),
		MethodGroupsRemove:        withParams(func(p ByID) (any, error) { return nil, e.RemoveGroup(p.ID) }),
		MethodGroupsConfigure:     withParams(e.ConfigureGroup),
		MethodSubscriptionsAdd:    withContext(e.AddSubscription),
		MethodSubscriptionsUpdate: withContext(func(ctx context.Context, p ByID) (SubscriptionUpdate, error) { return e.UpdateSubscription(ctx, p.ID) }),
		MethodSubscriptionsReveal: withParams(e.revealSubscription),
		MethodServersList:         withParams(e.Servers),
		MethodServersAdd:          withParams(e.AddServers),
		MethodServersGet:          withParams(e.Server),
		MethodServersSave:         withParams(e.SaveServer),
		MethodServersRemove:       withParams(func(p ServerIDs) (any, error) { return nil, e.RemoveServers(p) }),
		MethodServersClone:        withParams(e.CloneServers),
		MethodServersMove:         withParams(e.MoveServers),
		MethodServersLinks:        withParams(e.ShareLinks),
		MethodServersDeepLinks:    withParams(e.DeepLinks),
		MethodServersExport:       withParams(e.ExportServer),
		MethodServersForms: noParams(func() (ServerForms, error) {
			return ServerForms{Forms: profile.Forms(), New: profile.NewProfiles()}, nil
		}),
		MethodServersCheck: withParams(e.CheckServer),
		MethodLinksParse:   withParams(e.linkView),
		MethodServersClean: withParams(e.CleanServers),
	}
}

func (e *Engine) routingHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodPresetsList:       noParams(e.Presets),
		MethodPresetsGet:        withParams(func(p ByID) (PresetCopy, error) { return e.PresetCopy(p.ID) }),
		MethodPresetsSave:       withParams(e.SavePreset),
		MethodPresetsRemove:     withParams(func(p ByID) (any, error) { return nil, e.RemovePreset(p.ID) }),
		MethodPresetsExport:     withParams(func(p ByID) (PresetLink, error) { return e.ExportPreset(p.ID) }),
		MethodPresetsFile:       withParams(func(p ByID) (PresetFile, error) { return e.ExportPresetFile(p.ID) }),
		MethodPresetsImport:     withParams(e.ImportPreset),
		MethodPresetsRead:       withParams(e.ReadPreset),
		MethodPresetsReplace:    withParams(e.ReplacePreset),
		MethodPresetsCheck:      withParams(CheckPresetRules),
		MethodPresetsWriteLists: withParams(WritePresetLists),
		MethodPresetsReadLists:  withParams(ReadPresetLists),
		MethodEndpointsList:     noParams(e.Endpoints),
		MethodEndpointsGet:      withParams(func(p ByID) (EndpointEntry, error) { return e.EndpointEntry(p.ID) }),
		MethodEndpointsSave:     withParams(e.SaveEndpoint),
		MethodEndpointsRemove:   withParams(func(p ByID) (any, error) { return nil, e.RemoveEndpoint(p.ID) }),
		MethodEndpointsMove:     withParams(func(p EndpointMove) (any, error) { return nil, e.MoveEndpoint(p) }),
		MethodEndpointsExport:   withParams(e.ExportEndpoint),
		MethodEndpointsImport:   withParams(e.ImportEndpoint),
	}
}

func (e *Engine) connectionHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodConnectionStart: withParams(e.requestConnection),
		MethodConnectionStop:  noParams(e.StopConnection),
		MethodConnectionState: noParams(func() (ConnectionState, error) { return e.ConnectionState(), nil }),
		MethodNetworkCheck:    noParams(e.CheckNetwork),
		MethodNetworkState:    noParams(func() (NetworkState, error) { return e.NetworkState(), nil }),
		MethodKillSwitchState: noParams(func() (KillSwitchState, error) { return e.KillSwitchState(), nil }),
	}
}

func (e *Engine) diagnosticsHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodServersTest:         withParams(e.TestServers),
		MethodServersSpeedTest:    withParams(e.SpeedTestServers),
		MethodServersIPTest:       withParams(e.IPTestServers),
		MethodServersResolve:      withContext(e.resolveServers),
		MethodServersClearResults: withParams(func(p ServersQuery) (any, error) { return nil, e.ClearResults(p) }),
		MethodServersStopTests:    noParams(func() (any, error) { e.tests.stopAll(); return nil, nil }),
		MethodServersResetTraffic: withParams(func(p ServersQuery) (any, error) { return nil, e.ResetTraffic(p) }),
		MethodLogsGet:             withParams(e.Logs),
		MethodConnectionsList:     noParams(e.Connections),
		MethodStatsNow:            noParams(e.StatsNow),
		MethodStatsTraffic:        withParams(e.TrafficHistory),
		MethodConnectionsClose:    withParams(func(p ByID) (any, error) { return nil, e.CloseConnections(p) }),
	}
}

func (e *Engine) dataHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodOTPList:              noParams(e.OTPCodes),
		MethodOTPGet:               withParams(func(p ByID) (OTPEntry, error) { return e.OTPEntry(p.ID) }),
		MethodOTPParse:             withParams(e.ParseOTP),
		MethodOTPImport:            withParams(e.ImportOTP),
		MethodOTPSave:              withParams(e.SaveOTP),
		MethodOTPRemove:            withParams(func(p ByID) (any, error) { return nil, e.RemoveOTP(p.ID) }),
		MethodOTPMove:              withParams(func(p OTPMove) (any, error) { return nil, e.MoveOTP(p) }),
		MethodOTPCode:              withParams(func(p ByID) (OTPCode, error) { return e.OTPCodeNow(p.ID) }),
		MethodOTPLink:              withParams(func(p ByID) (OTPLink, error) { return e.OTPLink(p.ID) }),
		MethodQREncode:             withParams(e.EncodeQR),
		MethodQRScan:               noParams(e.ScanQR),
		MethodQRRead:               withParams(e.ReadQR),
		MethodBackupSensitiveParts: noParams(e.BackupSensitiveParts),
		MethodBackupCreate:         withParams(e.CreateBackup),
		MethodBackupInspect:        withParams(e.InspectBackup),
		MethodBackupRestore:        withParams(e.RestoreBackup),
	}
}

// These methods belong to the native shell and are unavailable to the window.
func (e *Engine) shellHandlers() map[string]jsonrpc.Handler {
	return map[string]jsonrpc.Handler{
		MethodAppElevation:         noParams(func() (bool, error) { return elevated(), nil }),
		MethodAppHandOver:          withParams(e.prepareHandover),
		MethodBrowserLogin:         withParams(e.claimBrowserLogin),
		MethodBrowserResult:        withParams(e.finishBrowserLogin),
		MethodUpdatesInstall:       withParams(e.InstallUpdate),
		MethodUpdatesCancelInstall: noParams(func() (any, error) { e.cancelInstall(); return nil, nil }),
	}
}

func noParams[R any](f func() (R, error)) jsonrpc.Handler {
	return func(context.Context, json.RawMessage) (any, error) { return f() }
}

func withParams[P, R any](f func(P) (R, error)) jsonrpc.Handler {
	return withContext(func(_ context.Context, params P) (R, error) { return f(params) })
}

// withContext is for methods that wait on the network: the request's context ends with the host's connection.
func withContext[P, R any](f func(context.Context, P) (R, error)) jsonrpc.Handler {
	return func(ctx context.Context, raw json.RawMessage) (any, error) {
		var params P
		if err := jsonrpc.DecodeParams(raw, &params); err != nil {
			return nil, err
		}
		return f(ctx, params)
	}
}
