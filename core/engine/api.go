package engine

import "PorosCore/profile"

// The types below are the contract with the interface: tygo turns them into src/platform/core-types.ts, and the
// server model of core/profile into src/platform/profile-types.ts.

// AppInfo describes the running core.
type AppInfo struct {
	SingBox string `json:"singBox"`
	Xray    string `json:"xray"`
	DataDir string `json:"dataDir"`
	// Only portable Windows profiles can switch between plain and password protection.
	ProfileProtection string `json:"profileProtection,omitempty" tstype:"'plain' | 'password'"`
	// ResumeServer is available only on launch, before the first connection request.
	ResumeServer           string `json:"resumeServer,omitempty"`
	KillSwitchMigrated     bool   `json:"killSwitchMigrated,omitempty"`
	ConnectionModeMigrated bool   `json:"connectionModeMigrated,omitempty"`
	// Capabilities belong to this session, independently of saved settings.
	Elevated bool `json:"elevated"`
	// CanElevate describes the shell action, independently of what TUN needs.
	CanElevate              bool `json:"canElevate"`
	TunSupported            bool `json:"tunSupported"`
	TunRequiresElevation    bool `json:"tunRequiresElevation"`
	TunStrictRouteSupported bool `json:"tunStrictRouteSupported"`
	WindowsFirewallPrompt   bool `json:"windowsFirewallPrompt"`
	SystemProxyWinInet      bool `json:"systemProxyWinInet"`
	// NativeGuard means the core can manage the system block without a network helper.
	NativeGuard bool `json:"nativeGuard"`
	// HelperGuard means the optional TUN helper can provide the system block.
	HelperGuard bool `json:"helperGuard"`
	// PFReset is required or allowed on Mac, absent on other platforms.
	PFReset string `json:"pfReset,omitempty"`
	// WindowsTunCore identifies a service build and its current unprivileged process.
	WindowsTunCore string `json:"windowsTunCore,omitempty" tstype:"'portable' | 'installed'"`
	// Empty without an optional helper. Windows also distinguishes a newer or unverifiable package.
	NetworkHelper          string `json:"networkHelper"`
	SystemProxySupported   bool   `json:"systemProxySupported"`
	ScreenScanSupported    bool   `json:"screenScanSupported"`
	GlobalHotkeysSupported bool   `json:"globalHotkeysSupported"`
	URLSchemeSupported     bool   `json:"urlSchemeSupported"`
}

type NetworkAction struct {
	Action string `json:"action"`
}

// Settings holds the full data used by the engine, persistence and explicit backups.
type Settings struct {
	SettingsFields `tstype:",extends"`
	ProxyPassword  string     `json:"proxyPassword"`
	WARPWireGuard  WARPDevice `json:"warpWireGuard"`
	WARPMASQUE     WARPDevice `json:"warpMasque"`
}

// SettingsView is shared by ordinary RPC responses and settings.changed.
type SettingsView struct {
	SettingsFields   `tstype:",extends"`
	HasProxyPassword bool           `json:"hasProxyPassword"`
	WARPWireGuard    WARPDeviceView `json:"warpWireGuard"`
	WARPMASQUE       WARPDeviceView `json:"warpMasque"`
}

type SettingsReveal struct {
	Field string `json:"field" tstype:"typeof SecretProxyPassword | typeof SecretWireGuard | typeof SecretMASQUE"`
}

type SettingSecret struct {
	Value string `json:"value"`
}

const (
	SecretProxyPassword = "proxyPassword"
	SecretWireGuard     = "warpWireGuard"
	SecretMASQUE        = "warpMasque"
)

// SettingsFields are shared between the full settings and their desktop view.
type SettingsFields struct {
	// UIMode is "simple" or "advanced".
	UIMode string `json:"uiMode"`
	// Language is "" to follow the system, or "en" or "ru".
	Language string `json:"language"`
	// OnboardingDone stays true in this data folder after the first setup, including after a restore.
	OnboardingDone bool `json:"onboardingDone"`
	// Tun and SystemProxy are exclusive. Both false selects the local proxy.
	Tun         bool `json:"tun"`
	SystemProxy bool `json:"systemProxy"`
	// TunMTU, TunStrictRoute and the addresses of the TUN. TunRouting sends the subnets of rules «Direct» around the
	// TUN by the routes of Windows; TunBypass are the ranges the TUN keeps out, a line each.
	TunMTU         int    `json:"tunMtu"`
	TunStrictRoute bool   `json:"tunStrictRoute"`
	TunRouting     bool   `json:"tunRouting"`
	TunIPv4        string `json:"tunIpv4"`
	TunIPv6        string `json:"tunIpv6"`
	TunBypass      string `json:"tunBypass"`
	// Server is the ID of the server to connect to, "" before one is chosen.
	Server string `json:"server"`
	// Preset is the ID of the routing preset in use.
	Preset   string `json:"preset"`
	CheckIP  bool   `json:"checkIp"`
	AllowLAN bool   `json:"allowLan"`
	// ProxyPort is the port of the local proxy, 0 for the default one, 2090. With ProxyAuth it asks programs for
	// ProxyUsername and ProxyPassword; the system proxy goes to a port of its own then, since Windows passes no
	// password to it.
	ProxyPort     int    `json:"proxyPort"`
	ProxyAuth     bool   `json:"proxyAuth"`
	ProxyUsername string `json:"proxyUsername"`
	// LatencyURL is what a delay test asks for through each server, "" for http://cp.cloudflare.com/;
	// LatencyTimeout is how many milliseconds it waits, LatencyConcurrency how many servers it tests at once.
	LatencyURL         string `json:"latencyUrl"`
	LatencyTimeout     int    `json:"latencyTimeout"`
	LatencyConcurrency int    `json:"latencyConcurrency"`
	// IPv6 lets connections use IPv6; off, names resolve to IPv4 only and IPv6 connections are refused.
	IPv6 bool `json:"ipv6"`
	// RealityOnXray runs VLESS with REALITY over TCP and gRPC on Xray rather than sing-box.
	RealityOnXray bool `json:"realityOnXray"`
	// The defaults of profiles that leave a choice «As by default»: the multiplex (MuxProtocol smux, yamux or h2mux,
	// MuxConcurrency streams a connection), split TLS handshakes, the uTLS fingerprint ("" none), and a handshake
	// forged with SpoofSNI that the server drops by SpoofMethod ("" the core's). Poros keeps these options when
	// a connection has to proceed without spoofing.
	MuxDefault         bool   `json:"muxDefault"`
	MuxProtocol        string `json:"muxProtocol"`
	MuxConcurrency     int    `json:"muxConcurrency"`
	FragmentDefault    bool   `json:"fragmentDefault"`
	FingerprintDefault string `json:"fingerprintDefault"`
	SpoofDefault       bool   `json:"spoofDefault"`
	SpoofSNI           string `json:"spoofSni"`
	SpoofMethod        string `json:"spoofMethod"`
	// QUIC and HTTP/2 of Hysteria, Hysteria2, TUIC and MASQUE: durations such as 30s, windows such as 8MB, "" and 0
	// for the core's own.
	QUICIdleTimeout       string `json:"quicIdleTimeout"`
	QUICKeepAlive         string `json:"quicKeepAlive"`
	QUICStreamWindow      string `json:"quicStreamWindow"`
	QUICConnectionWindow  string `json:"quicConnectionWindow"`
	QUICMaxStreams        int    `json:"quicMaxStreams"`
	QUICInitialPacketSize int    `json:"quicInitialPacketSize"`
	QUICDisablePMTUD      bool   `json:"quicDisablePmtud"`
	// NTP gives the core a clock of its own from NTPServer:NTPPort every NTPInterval minutes, through the server
	// or directly (NTPOutbound proxy or direct), for when the system's is wrong: certificates and time-bound
	// protocols check against it.
	NTP         bool   `json:"ntp"`
	NTPServer   string `json:"ntpServer"`
	NTPPort     int    `json:"ntpPort"`
	NTPInterval int    `json:"ntpInterval"`
	NTPOutbound string `json:"ntpOutbound"`
	// IgnoreTLSErrors skips the certificate check of Poros's own requests: subscriptions and the IP check. Updates
	// always check it, since what they download runs.
	IgnoreTLSErrors bool `json:"ignoreTlsErrors"`
	// XraySystemCerts has Xray trust the certificates of the system instead of its own list.
	XraySystemCerts bool `json:"xraySystemCerts"`
	// InsecureDefault skips the certificate check of servers on sing-box that do not skip it themselves; pins of a
	// profile still hold.
	InsecureDefault bool `json:"insecureDefault"`
	// DNSRemote is the DNS server of traffic through the server that presets with «By default» take: "" is
	// Google's DoH, otherwise https://, tls:// or a plain address. DNSDirect is that of direct traffic, past the
	// server: "" is the system's.
	DNSRemote string `json:"dnsRemote"`
	DNSDirect string `json:"dnsDirect"`
	// DNSRouting is which way names resolve: auto as their traffic goes, proxy all through the server, direct all
	// past it.
	DNSRouting string `json:"dnsRouting"`
	// FakeIP answers the names programs ask through the TUN with fake addresses, by which Poros knows the site.
	FakeIP bool `json:"fakeIp"`
	// FakeIPExceptions takes one name per line. A leading "*." includes the name itself and all its subdomains.
	FakeIPExceptions string `json:"fakeIpExceptions"`
	// Exceptions always use direct DNS. FakeIPCustomDNS limits them to FakeIPDNSServers (one IP address per line).
	FakeIPCustomDNS  bool   `json:"fakeIpCustomDns"`
	FakeIPDNSServers string `json:"fakeIpDnsServers"`
	// DNSHosts answers the names of the hosts file of Windows from it.
	DNSHosts bool `json:"dnsHosts"`
	// DNSAnswers answer names before the hosts file and the servers: a line each, a name and its addresses.
	DNSAnswers string `json:"dnsAnswers"`
	// DNSCache keeps answers: up to DNSCacheSize of them, for as long as they live unless DNSIgnoreTTL keeps them
	// until newer ones push them out. DNSOptimistic gives an outdated answer at once and asks for a fresh one.
	DNSCache      bool `json:"dnsCache"`
	DNSCacheSize  int  `json:"dnsCacheSize"`
	DNSIgnoreTTL  bool `json:"dnsIgnoreTtl"`
	DNSOptimistic bool `json:"dnsOptimistic"`
	// DNSTimeout is how many seconds a query waits for its server.
	DNSTimeout int `json:"dnsTimeout"`
	// DNSClientSubnet tells DNS servers the subnet queries come from (ECS); "" for none.
	DNSClientSubnet string `json:"dnsClientSubnet"`
	// DNSObject is an own dns object of sing-box as JSON, "" for none. It replaces the DNS settings above and the
	// DNS of presets.
	DNSObject string `json:"dnsObject"`
	// AddressFirst is which address of a site with both a connection takes first: "" as the core decides, ipv4 or
	// ipv6. Without IPv6 it is IPv4 alone.
	AddressFirst string `json:"addressFirst"`
	// WARP sends what rules send «Through WARP» out through Cloudflare WARP after the server, so that sites see an
	// address of Cloudflare; off, that traffic goes through the server. WARPMode is wireguard or masque, and each
	// mode keeps a device of its own: its keys are data, kept whether WARP is on or not.
	WARP     bool   `json:"warp"`
	WARPMode string `json:"warpMode"`
	// WARPHosts are the hosts of Cloudflare's API to register at, a line each, tried in turn; "" is
	// api.cloudflareclient.com.
	WARPHosts string `json:"warpHosts"`
	// SubscriptionAutoUpdate updates the subscriptions on a schedule, every SubscriptionUpdateHours hours; 0 hours
	// is what each provider advises, or 6 hours.
	SubscriptionAutoUpdate  bool `json:"subscriptionAutoUpdate"`
	SubscriptionUpdateHours int  `json:"subscriptionUpdateHours"`
	// SubscriptionViaProxy downloads subscriptions through the running connection, for providers whose site is
	// blocked. Without a connection they download directly.
	SubscriptionViaProxy bool `json:"subscriptionViaProxy"`
	// SubscriptionUserAgent replaces Poros's User-Agent when subscriptions download, for providers that serve a
	// format by it; "" keeps Poros's.
	SubscriptionUserAgent string `json:"subscriptionUserAgent"`
	// SubscriptionTLS is the TLS version subscriptions download with: "" for any, "1.2" or "1.3".
	// SubscriptionHTTP is "" for any HTTP version or "1.1" for HTTP/1.1 alone.
	SubscriptionTLS  string `json:"subscriptionTls"`
	SubscriptionHTTP string `json:"subscriptionHttp"`
	// SpeedTestMode is what a speed test measures: "full" for download and upload, "download", "upload",
	// "simple" for one download of SpeedTestURL, or "country" for the country of the test's server alone.
	SpeedTestMode string `json:"speedTestMode"`
	SpeedTestURL  string `json:"speedTestUrl"`
	// SendDeviceInfo sends providers a device ID and the system's version, for those that limit devices.
	SendDeviceInfo bool `json:"sendDeviceInfo"`
	// DeviceData replaces what Poros tells providers about the device, as "hwid=…, os=…, osVersion=…, model=…";
	// a group's own data replaces it in turn.
	DeviceData string `json:"deviceData"`
	// ShowChanges shows what a subscription update by hand added and removed.
	ShowChanges bool `json:"showChanges"`
	// AutoConnect restores a connection that was active when Poros last exited.
	AutoConnect bool `json:"autoConnect"`
	// Autostart, StartMinimized and CloseToTray are for the shell: start with Windows, start in the tray, hide to
	// the tray on close. poros:// links have no setting: the shell reads and changes what Windows holds.
	Autostart      bool `json:"autostart"`
	StartMinimized bool `json:"startMinimized"`
	CloseToTray    bool `json:"closeToTray"`
	// RunAsAdmin asks for rights through UAC as Poros starts, so TUN and the kill switch ask nothing later. Only the
	// core gets them, as always.
	RunAsAdmin bool `json:"runAsAdmin"`
	// KillSwitch is off or connected. Connected holds the traffic of a lost
	// connection until Stop, including while reconnecting.
	KillSwitch string `json:"killSwitch"`
	// TextSize is "normal" or "large".
	TextSize string `json:"textSize"`
	// UpdateCheck looks for a new Poros at launch and every 4 hours and downloads it; it installs only when the
	// user asks.
	UpdateCheck bool `json:"updateCheck"`
	// DebugLog adds every connection and more of what the core does to the log; errors are always there.
	DebugLog bool `json:"debugLog"`
	// Stats counts the traffic of each connection and finds its program: the speed, the traffic of servers, the
	// list of connections and the statistics come from it.
	Stats bool `json:"stats"`
	// TrafficHistory keeps the traffic by the hour, by profile and by program, for 90 days in a file of its own; it
	// works with the statistics.
	TrafficHistory bool `json:"trafficHistory"`
	// LogLines is how many of the last lines of the log the log screen shows.
	LogLines int `json:"logLines"`
	// UpdateBeta takes the newest release, a pre-release too; else only the newest full one.
	UpdateBeta bool `json:"updateBeta"`
	// Hotkeys are the shortcuts of Windows that act while Poros runs, its window hidden too; MenuKeys those of the
	// window's own actions, while it has the focus.
	Hotkeys  Hotkeys  `json:"hotkeys"`
	MenuKeys MenuKeys `json:"menuKeys"`
}

// WARPDeviceView excludes the private key even when the device is disabled.
type WARPDeviceView struct {
	Endpoint      string `json:"endpoint"`
	HasPrivateKey bool   `json:"hasPrivateKey"`
	PeerKey       string `json:"peerKey"`
	Addresses     string `json:"addresses"`
	Reserved      string `json:"reserved"`
	ServerName    string `json:"serverName"`
	HTTP          string `json:"http"`
	RegisteredAt  int64  `json:"registeredAt"`
}

// Hotkeys are shortcuts as "Ctrl+Alt+P": modifiers in the order Ctrl, Alt, Shift, Win, then the key; "" is none.
// A global one needs a modifier. Presets opens the menu of presets at the pointer, as the tray's.
type Hotkeys struct {
	Show    string `json:"show"`
	Presets string `json:"presets"`
	System  string `json:"system"`
	Tun     string `json:"tun"`
	Start   string `json:"start"`
}

// MenuKeys are the shortcuts of the window's actions, written as Hotkeys: Ctrl or Alt with a key, or a function key
// alone. Paste and TestGroup act on «Profiles».
type MenuKeys struct {
	Search     string `json:"search"`
	Paste      string `json:"paste"`
	NewProfile string `json:"newProfile"`
	ScanQR     string `json:"scanQr"`
	UpdateAll  string `json:"updateAll"`
	TestGroup  string `json:"testGroup"`
	StartStop  string `json:"startStop"`
	Reset      string `json:"reset"`
	Settings   string `json:"settings"`
	Logs       string `json:"logs"`
}

// Kinds of groups.
const (
	GroupSubscription = "subscription"
	GroupManual       = "manual"
)

// Group holds servers: a subscription brings them from a provider's link, a group of the user's holds those added by
// hand. Subscriptions come first, each kind in the order it was added.
type Group struct {
	ID string `json:"id"`
	// Kind is subscription or manual.
	Kind string `json:"kind"`
	// Name is the user's name for it; a subscription without one has the provider's title, else the host of the URL.
	Name string `json:"name"`
	// Host identifies a subscription's provider without its credentials, path or query.
	Host string `json:"host"`
	// AddedAt, UpdatedAt and Expire are Unix milliseconds. UpdatedAt is the last update of a subscription that
	// worked, Expire 0 is no end date.
	AddedAt   int64 `json:"addedAt"`
	UpdatedAt int64 `json:"updatedAt"`
	// Servers counts the servers it holds; Skipped the items of a subscription's last update that did not become
	// servers.
	Servers int `json:"servers"`
	Skipped int `json:"skipped"`
	// The rest is a subscription's, from its provider.
	// Upload and Download are the bytes used, Total the quota; Total 0 is no quota.
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	Total      int64  `json:"total"`
	Expire     int64  `json:"expire"`
	WebPageURL string `json:"webPageUrl"`
	SupportURL string `json:"supportUrl"`
	Announce   string `json:"announce"`
	// Error is the reason the last update failed, "" when it worked; ErrorText tells more, in English.
	Error     string        `json:"error"`
	ErrorText string        `json:"errorText"`
	Settings  GroupSettings `json:"settings"`
	// Need is ["url"] for a subscription whose link was saved on another computer and that this one cannot open: it
	// waits for the link, and an update fails with secrets_lost.
	Need []string `json:"need,omitempty"`
}

// GroupSettings change how the servers of a group connect and, for a subscription, how it downloads and updates.
type GroupSettings struct {
	// ServerAddress, when set, is dialled for every server of the group, such as an IP of a CDN in front of them;
	// each server keeps its own name as the TLS server name and the HTTP host.
	ServerAddress string `json:"serverAddress"`
	// FrontProxy is a server of another group that every server of this one is dialled through; LandingProxy one
	// the traffic leaves by after it. IDs, "" for none.
	FrontProxy   string `json:"frontProxy"`
	LandingProxy string `json:"landingProxy"`

	// The rest is a subscription's. The request: "" takes what the settings of all subscriptions say.
	UserAgent string `json:"userAgent"`
	// TLS is "", "auto", "1.2" or "1.3"; HTTP is "", "auto" or "1.1".
	TLS  string `json:"tls"`
	HTTP string `json:"http"`
	// DeviceInfo is "", "on" or "off", whether the provider is told the device; DeviceID, OS, OSVersion and
	// DeviceModel replace what Poros tells it.
	DeviceInfo  string `json:"deviceInfo"`
	DeviceID    string `json:"deviceId"`
	OS          string `json:"os"`
	OSVersion   string `json:"osVersion"`
	DeviceModel string `json:"deviceModel"`
	// Update is "" as the settings of all subscriptions say, "provider" as the provider advises, "hours" every
	// UpdateHours hours, or "never" for updates by hand only.
	Update      string `json:"update"`
	UpdateHours int    `json:"updateHours"`
	// What an update does after the download. KeepWorking keeps the servers the provider dropped whose last delay
	// test worked; RemoveDuplicates and RemoveInsecure leave out servers the subscription brings twice or that
	// protect the traffic poorly. Test measures the servers afterwards, and by its results RemoveUnavailable
	// removes those that did not answer and SortByLatency puts the fastest first.
	KeepWorking       bool `json:"keepWorking"`
	RemoveDuplicates  bool `json:"removeDuplicates"`
	RemoveInsecure    bool `json:"removeInsecure"`
	Test              bool `json:"test"`
	RemoveUnavailable bool `json:"removeUnavailable"`
	SortByLatency     bool `json:"sortByLatency"`
}

// Choices of GroupSettings.Update.
const (
	GroupUpdateDefault  = ""
	GroupUpdateProvider = "provider"
	GroupUpdateHours    = "hours"
	GroupUpdateNever    = "never"
)

// ConfigureGroup saves a group's settings, optional name and subscription URL together.
// An omitted name and an empty URL keep the current values. An empty name restores the provider's title.
type ConfigureGroup struct {
	ID       string        `json:"id"`
	Name     *string       `json:"name,omitempty"`
	URL      string        `json:"url"`
	Settings GroupSettings `json:"settings"`
}

// SubscriptionUpdate is what adding or updating a subscription did.
type SubscriptionUpdate struct {
	Group Group `json:"group"`
	// Added and Removed count the servers that came and went, and name up to 50 of each; Changed counts servers
	// that stayed with new settings.
	Added        int      `json:"added"`
	Removed      int      `json:"removed"`
	Changed      int      `json:"changed"`
	AddedNames   []string `json:"addedNames"`
	RemovedNames []string `json:"removedNames"`
	// Skips groups the skipped items by reason.
	Skips []SkipReason `json:"skips"`
}

// SkipReason is why some items of a subscription did not become servers.
type SkipReason struct {
	// Reason is in English. Unsupported is a server Poros cannot run, as opposed to a broken one.
	Reason      string `json:"reason"`
	Unsupported bool   `json:"unsupported"`
	Count       int    `json:"count"`
	// Names are up to three of the items.
	Names []string `json:"names"`
}

// Server is one server of a group.
type Server struct {
	ID      string `json:"id"`
	GroupID string `json:"groupId"`
	Name    string `json:"name"`
	// Protocol is the type of its profile: vless, vmess, trojan, shadowsocks, hysteria2, tuic, socks, http, anytls,
	// wireguard, hysteria, naive, ssh, snell, openvpn, openvpn-by, openconnect, masque, chain, custom or direct. A
	// chain, Direct and a custom outbound have no host or port.
	Protocol string `json:"protocol"`
	Host     string `json:"host"`
	Port     int    `json:"port"`
	// Country is the ISO 3166 code of a flag in the name, "" without one.
	Country string `json:"country"`
	// Latency is the last delay test in milliseconds: 0 before a test, -1 when the server did not answer.
	Latency int `json:"latency"`
	// Security is "" for a server that protects the traffic, "weak" for an old cipher or TLS that checks no
	// certificate, "none" for plain text; a server on a private address is never insecure.
	Security string `json:"security"`
	// Upload and Download count the bytes that went through it since it came or its traffic was reset.
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
	// SpeedDown and SpeedUp are the last speed test, "" before one; ExitIP and ExitCountry the last IP test.
	SpeedDown   string `json:"speedDown"`
	SpeedUp     string `json:"speedUp"`
	ExitIP      string `json:"exitIp"`
	ExitCountry string `json:"exitCountry"`
	// Need names the secrets of the profile, such as trojan.password, that were saved on another computer and that
	// this one cannot open: the server waits for them, and a start with it fails with secrets_lost.
	Need []string `json:"need,omitempty"`
}

// ServerLatency is a delay test result: Latency in milliseconds, -1 for a failed probe, 0 for no reliable result.
type ServerLatency struct {
	ServerID string `json:"serverId"`
	Latency  int    `json:"latency"`
}

// ServersTested brings delay test results as they come; Done is the last report of a test. The delay of the server
// in use comes now and then too while the connection runs, without Done.
type ServersTested struct {
	// Reason explains why the final report could not confirm all results.
	Reason  string          `json:"reason,omitempty"`
	Results []ServerLatency `json:"results"`
	Done    bool            `json:"done"`
}

// TrafficQuery asks for the history of the last Hours hours.
type TrafficQuery struct {
	Hours int `json:"hours"`
}

// TrafficItem is the traffic of a profile, Key its server ID, or of a program, Key its file name ("" the system).
type TrafficItem struct {
	Key      string `json:"key"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

// TrafficHistory is the traffic of a period by profile, through the server alone, and by program, the most first.
type TrafficHistory struct {
	Profiles []TrafficItem `json:"profiles"`
	Apps     []TrafficItem `json:"apps"`
}

// StatsNow is what «Statistics → Now» takes from the core.
type StatsNow struct {
	// Core runs the server, with its version; "" while there is no connection.
	Core string `json:"core"`
	// Memory is the bytes the core took from the system, Uptime the milliseconds it works, Databases the bytes of
	// its data files.
	Memory    int64 `json:"memory"`
	Uptime    int64 `json:"uptime"`
	Databases int64 `json:"databases"`
	// Online tells that the system has a network to go out by; Network is the name of its adapter.
	Online  bool   `json:"online"`
	Network string `json:"network"`
	// The open connections through the server, directly and elsewhere (endpoints, WARP), while the statistics are
	// on.
	ThroughServer int `json:"throughServer"`
	Direct        int `json:"direct"`
	Other         int `json:"other"`
	// NextSubscriptionUpdate is when the schedule updates a subscription next, Unix milliseconds; 0 is never.
	NextSubscriptionUpdate int64 `json:"nextSubscriptionUpdate"`
}

// Connection is one open connection through Poros while the statistics are on.
type Connection struct {
	ID string `json:"id"`
	// Start is when it opened, in Unix milliseconds.
	Start int64 `json:"start"`
	// Network is tcp or udp, Protocol what sing-box recognized in it (tls, http, quic, dns…) or "".
	Network  string `json:"network"`
	Protocol string `json:"protocol"`
	// Process is the file name of the program, ProcessPath its whole path; "" when Windows did not tell.
	Process     string `json:"process"`
	ProcessPath string `json:"processPath"`
	Source      string `json:"source"`
	// Destination is host:port, with the name the program asked for when there is one.
	Destination string `json:"destination"`
	// Inbound and Outbound are tags of the connection's config: the TUN or the local proxy; the server (proxy),
	// direct, an endpoint (endpoint-1 is the first of ConnectionState.Endpoints) or WARP. Rule is the rule that sent it
	// there, "" for the default, with the program as its file is named.
	Inbound  string `json:"inbound"`
	Outbound string `json:"outbound"`
	Rule     string `json:"rule"`
	// Upload and Download are bytes in all.
	Upload   int64 `json:"upload"`
	Download int64 `json:"download"`
}

// ConnectionList is the open connections; Tracked is false while there is no connection or no statistics.
type ConnectionList struct {
	Connections []Connection `json:"connections"`
	Tracked     bool         `json:"tracked"`
}

// LogsQuery asks for the lines of the log written after the byte After; 0 asks for the last ones, as many as the
// settings say.
type LogsQuery struct {
	After int64 `json:"after"`
}

// LogsChunk is lines of the log and the byte the next query starts after. Reset says the lines do not follow those
// before, as when the log began anew.
type LogsChunk struct {
	Lines []string `json:"lines"`
	Next  int64    `json:"next"`
	Reset bool     `json:"reset"`
}

// Traffic is the traffic through the server: bytes per second over the last second, and in all since the start.
type Traffic struct {
	Upload        int64 `json:"upload"`
	Download      int64 `json:"download"`
	TotalUpload   int64 `json:"totalUpload"`
	TotalDownload int64 `json:"totalDownload"`
}

// Connection states.
const (
	ConnectionIdle     = "idle"
	ConnectionStarting = "starting"
	ConnectionRunning  = "running"
	ConnectionStopping = "stopping"
)

// ConnectionStart without a target is an explicit Start or Restart.
type ConnectionStart struct {
	Target *ConnectionTarget `json:"target,omitempty"`
	// WithoutSpoof confirms a single start with the saved selection and current request ID, including idle.
	WithoutSpoof *ConnectionTarget `json:"withoutSpoof,omitempty"`
}

// ConnectionTarget applies an already saved selection to a specific attempt.
// A newer Start, Stop or a different saved selection makes this request a no-op.
type ConnectionTarget struct {
	RequestID   uint64 `json:"requestId"`
	Server      string `json:"server"`
	Preset      string `json:"preset"`
	Tun         bool   `json:"tun"`
	SystemProxy bool   `json:"systemProxy"`
}

// ConnectionState is the connection as it is.
type ConnectionState struct {
	// State is idle, starting, running or stopping.
	State string `json:"state"`
	// RequestID identifies the latest Start or Stop within this core process.
	RequestID uint64 `json:"requestId,omitempty"`
	// ServerID, Tun and SystemProxy are what the connection runs with; the settings may already say otherwise.
	ServerID    string `json:"serverId"`
	Tun         bool   `json:"tun"`
	SystemProxy bool   `json:"systemProxy"`
	// ProxyReleaseFailed survives unrelated connection errors until recovery succeeds.
	ProxyReleaseFailed bool `json:"proxyReleaseFailed,omitempty"`
	// Servers are all the servers the connection goes through: the chosen one, the links of a chain and the proxies
	// of its group. A change of any of them waits for a restart.
	Servers []string `json:"servers,omitempty"`
	// Endpoints are the IDs of the endpoints the connection runs with, in the order of their outbounds: endpoint-1
	// is the first.
	Endpoints []string `json:"endpoints,omitempty"`
	// Preset is the ID of the preset the connection is built of, told as a start reads it; the settings may choose
	// another by now. What is saved of it from then on waits for a restart.
	Preset string `json:"preset,omitempty"`
	// RestartRequired means saved settings or routes have not been applied to this running connection.
	RestartRequired bool `json:"restartRequired,omitempty"`
	// Login requests approval in the main window. The URL and the reply stay on the native channel.
	Login *BrowserLogin `json:"login,omitempty"`
	// Since is when the connection came up, Unix milliseconds.
	Since int64 `json:"since"`
	// Error is the reason the last start failed or a running connection lost a part, such as system_proxy_failed;
	// ErrorText tells more, in English.
	Error     string `json:"error"`
	ErrorText string `json:"errorText"`
}

type BrowserLogin struct {
	ID      string `json:"id"`
	Gateway string `json:"gateway"`
	Opened  bool   `json:"opened"`
	// BeforeBlock means the connected-mode kill switch is waiting for sign-in.
	BeforeBlock bool `json:"beforeBlock,omitempty"`
}

// Modes of a speed test.
const (
	SpeedTestFull     = "full"
	SpeedTestDownload = "download"
	SpeedTestUpload   = "upload"
	SpeedTestSimple   = "simple"
	SpeedTestCountry  = "country"
)

// Kill switch modes.
const (
	KillSwitchOff       = "off"
	KillSwitchConnected = "connected"
)

// KillSwitchState is what the kill switch holds.
type KillSwitchState struct {
	// A system block is being installed but is not yet confirmed.
	Activating bool `json:"activating,omitempty"`
	// The control channel went away. Stop must look up this window's guard before reporting release.
	GuardUnknown bool `json:"guardUnknown,omitempty"`
	// On confirms proxy protection or a live system block. A TUN alone does not count.
	On bool `json:"on"`
	// Tunnel confirms a system block covering the running tunnel.
	Tunnel bool `json:"tunnel,omitempty"`
	// Full is the system block while the tunnel is down.
	Full bool `json:"full"`
	// Compatible is the block of Windows next to WinDivert, the driver of zapret and GoodbyeDPI: it lets out the
	// packets the driver sends on, which Windows takes for raw ones of its System process.
	Compatible bool `json:"compatible"`
	// Error is why the requested protection or its removal could not be confirmed.
	Error     string `json:"error"`
	ErrorText string `json:"errorText"`
}

// Update states.
const (
	UpdateIdle        = "idle"
	UpdateChecking    = "checking"
	UpdateDownloading = "downloading"
	UpdateReady       = "ready"
)

// Reasons of an install that failed, as the updater gives them.
const (
	// InstallBusy is a file of Poros that could not be replaced, most likely held by another program.
	InstallBusy = "busy"
	// InstallDamaged is an archive that is no release the updater installs.
	InstallDamaged = "damaged"
	InstallFailed  = "failed"
)

// UpdateNotes holds the two language sections of a release's changelog.
type UpdateNotes struct {
	RU string `json:"ru"`
	EN string `json:"en"`
}

// UpdateState is what Poros knows of its own updates.
type UpdateState struct {
	// Available is a build that updates itself: one with a version and updater.exe next to it.
	Available bool   `json:"available"`
	Current   string `json:"current"`
	// State is idle, checking, downloading or ready; Version is the release downloading or ready to install.
	State   string `json:"state"`
	Version string `json:"version"`
	// Notes are present only for a ready release whose feed supplied them.
	Notes *UpdateNotes `json:"notes,omitempty"`
	// CheckedAt is the last check that worked, Unix milliseconds, 0 before one.
	CheckedAt int64 `json:"checkedAt"`
	// Error is update_failed when the last check or download did not work; ErrorText tells why, in English.
	Error     string `json:"error"`
	ErrorText string `json:"errorText"`
	// InstallError is why the install of InstallVersion failed before this start: busy, damaged or failed. The
	// updater put the old files back, and Poros runs as before.
	InstallError   string `json:"installError"`
	InstallVersion string `json:"installVersion"`
}

// UpdateChoice names the ready release the user chose. The core owns its archive path.
type UpdateChoice struct {
	Version string `json:"version"`
}

// UpdateInstall is the downloaded release, checked once more, for the updater.
type UpdateInstall struct {
	Archive string `json:"archive"`
}

// IPInfo is what outside services know about the addresses of a way out: IP is the IPv4 address, IPv6 the IPv6 one,
// either empty when the way out has none. The place and the provider are those of the IPv4 address when there is one.
type IPInfo struct {
	IP   string `json:"ip"`
	IPv6 string `json:"ipv6"`
	// CountryCode is ISO 3166; the interface names the country.
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	// ASN is the provider's autonomous system, 0 when unknown.
	ASN int `json:"asn"`
}

// DNSServer is a server that resolved the names of a leak test.
type DNSServer struct {
	IP          string `json:"ip"`
	CountryCode string `json:"countryCode"`
	City        string `json:"city"`
	ISP         string `json:"isp"`
	ASN         int    `json:"asn"`
	// Home is a server of the user's own provider: the names went past the VPN.
	Home bool `json:"home"`
}

// Leak results.
const (
	// LeakUnknown is no leak test: no connection, or the test failed.
	LeakUnknown = ""
	LeakNone    = "none"
	LeakFound   = "leak"
)

// NetworkState is what outside services saw at the last check.
type NetworkState struct {
	Checking bool `json:"checking"`
	// Direct are the addresses without the VPN; Proxy the ones through it, empty without a connection.
	Direct IPInfo      `json:"direct"`
	Proxy  IPInfo      `json:"proxy"`
	DNS    []DNSServer `json:"dns"`
	// Leak is "", none or leak.
	Leak string `json:"leak"`
	// CheckedAt is Unix milliseconds, 0 before the first check.
	CheckedAt int64 `json:"checkedAt"`
	// Error is check_failed when a part did not work; ErrorText tells which, in English.
	Error     string `json:"error"`
	ErrorText string `json:"errorText"`
}

// / Preset is a routing preset: which traffic goes through the server.
type Preset struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Builtin bool   `json:"builtin"`
	// BasedOn is the built-in preset a copy started from, "" for a preset made from scratch, which runs on the
	// standard rules: all traffic through the server.
	BasedOn string `json:"basedOn"`
	// Advanced is a preset of the advanced kind: more kinds of conditions, rules of several conditions, a direct DNS.
	Advanced bool `json:"advanced"`
	// Rules counts the user's rules of a copy, and all the rules of a built-in preset.
	Rules int `json:"rules"`
}

// Where the traffic of a rule goes. ActionWARP belongs to an advanced preset and goes out through WARP after the
// server. ActionEndpoint is the one action of the rules of an endpoint: through that endpoint.
const (
	ActionProxy    = "proxy"
	ActionDirect   = "direct"
	ActionBlock    = "block"
	ActionWARP     = "warp"
	ActionEndpoint = "endpoint"
)

// Kinds of a condition of a preset rule. They are the prefixes of the lists window too.
const (
	// CondSuffix is a domain with its subdomains.
	CondSuffix = "suffix"
	// CondIP is an address or a subnet of the destination.
	CondIP = "ip"
	// CondProcessName is the file name of a program, CondProcessPath its full path.
	CondProcessName = "processName"
	CondProcessPath = "processPath"
	// CondDomain and the kinds below belong to the advanced preset. CondDomain is a domain without its subdomains.
	CondDomain           = "domain"
	CondKeyword          = "keyword"
	CondRegex            = "regex"
	CondProcessPathRegex = "processPathRegex"
	// CondPort is a port or a range, 8000-8080.
	CondPort = "port"
	// CondProtocol is a protocol sing-box recognizes: tls, http, quic, dns, stun, bittorrent, dtls, ssh, rdp, ntp.
	CondProtocol = "protocol"
	// CondNetwork is tcp or udp, CondIPVersion 4 or 6.
	CondNetwork   = "network"
	CondIPVersion = "ipVersion"
	// CondSourceIP is an address or a subnet of the source, as of a device in the local network.
	CondSourceIP = "sourceIP"
	// CondPrivate is the private networks; it takes no values and has no line in the lists window.
	CondPrivate = "private"
)

// RuleCondition is a condition of a preset rule: it matches by any of its values.
type RuleCondition struct {
	Kind   string   `json:"kind"`
	Values []string `json:"values"`
}

// PresetRule is a rule of a user's preset: it matches when every condition does. A rule of a simple preset has one
// condition of a simple kind with one value.
type PresetRule struct {
	// Name is the rule's own name in an advanced preset, "" for none.
	Name       string          `json:"name"`
	Conditions []RuleCondition `json:"conditions"`
	// Invert takes what the conditions do not match; Off keeps the rule out of the connection. Both are advanced.
	Invert bool   `json:"invert"`
	Off    bool   `json:"off"`
	Action string `json:"action"`
}

// RuleProblem is the data of an error about a rule of a preset: which rule, condition and value.
type RuleProblem struct {
	// Reason is invalid_entry for a value that is not of its kind, invalid_value for an unknown kind or action,
	// no_condition, empty_condition for a condition without values, advanced_only for what a simple preset cannot
	// have, and duplicate for a rule that repeats the rule Other.
	Reason string `json:"reason"`
	// Rule counts the rules from 0, Line the values of the condition of Kind from 1.
	Rule  int    `json:"rule"`
	Kind  string `json:"kind"`
	Line  int    `json:"line"`
	Value string `json:"value"`
	Other int    `json:"other"`
}

// InheritedRule is a rule a user's preset keeps from its built-in preset or the standard rules.
type InheritedRule struct {
	// Name is in English; the interface translates the names it knows.
	Name string `json:"name"`
	// Action is proxy, direct or block, and dns for the rule of DNS queries, which Poros answers.
	Action string `json:"action"`
	// First is a rule before the user's rules; the others come after them.
	First bool `json:"first"`
}

// PresetCopy is a preset as the editor shows it. An empty ID is a new preset, an empty BasedOn one made from
// scratch. A built-in preset comes with Builtin set and no rules of its own; it is never saved.
type PresetCopy struct {
	ID       string       `json:"id"`
	Builtin  bool         `json:"builtin"`
	BasedOn  string       `json:"basedOn"`
	Name     string       `json:"name"`
	Advanced bool         `json:"advanced"`
	Rules    []PresetRule `json:"rules"`
	// DNS is the remote DNS server: "" is the default one, otherwise https://, tls:// or a plain address.
	DNS string `json:"dns"`
	// DirectDNS is the DNS server of direct traffic of an advanced preset: "" is the default one, local the
	// system's, otherwise https://, tls:// or a plain address.
	DirectDNS string `json:"directDns"`
	// Default is where the traffic goes that no rule takes: proxy, direct or block. "" keeps the one of the
	// built-in preset.
	Default   string          `json:"default"`
	Inherited []InheritedRule `json:"inherited"`
}

// The TUN of Poros as it comes: its addresses and the ranges it keeps out.
const (
	TunIPv4Default   = "172.19.1.1/24"
	TunIPv6Default   = "fdfe:dcba:9877::1/96"
	TunBypassDefault = "10.0.0.0/8\n172.16.0.0/12\n192.168.0.0/16\n169.254.0.0/16\n224.0.0.0/4\nfc00::/7\nfe80::/10\nff00::/8"
)

// Which way names resolve, Settings.DNSRouting.
const (
	DNSRoutingAuto   = "auto"
	DNSRoutingProxy  = "proxy"
	DNSRoutingDirect = "direct"
)

// Which address of a site a connection takes first, Settings.AddressFirst; "" is as the core decides.
const (
	AddressFirstIPv4 = "ipv4"
	AddressFirstIPv6 = "ipv6"
)

// WARPDevice is a device of Cloudflare WARP: what registration gives, or what the user types in.
type WARPDevice struct {
	// Endpoint is host:port.
	Endpoint string `json:"endpoint"`
	// PrivateKey is the device's: WireGuard's key in base64, or MASQUE's ECDSA key in base64 DER. PeerKey is the
	// server's public key, written the same way.
	PrivateKey string `json:"privateKey"`
	PeerKey    string `json:"peerKey"`
	// Addresses are those of the device, split by commas.
	Addresses string `json:"addresses"`
	// Reserved are WireGuard's three reserved bytes, split by commas.
	Reserved string `json:"reserved"`
	// ServerName is MASQUE's SNI, "" for Cloudflare's. HTTP is MASQUE's version of HTTP: "" HTTP/3 and then
	// HTTP/2, h3 or h2 alone.
	ServerName string `json:"serverName"`
	HTTP       string `json:"http"`
	// RegisteredAt is when Cloudflare gave the device, Unix milliseconds; 0 for one typed in.
	RegisteredAt int64 `json:"registeredAt"`
}

// Modes of WARP and versions of HTTP of MASQUE.
const (
	WARPModeWireGuard = "wireguard"
	WARPModeMASQUE    = "masque"
	WARPHTTP3         = "h3"
	WARPHTTP2         = "h2"
)

// WARPRegister asks Cloudflare for a new device of a mode.
type WARPRegister struct {
	Mode string `json:"mode"`
}

// FakeIPProblem describes an invalid entry of fakeIpExceptions or fakeIpDnsServers.
// Line counts from 1, or is 0 for an empty list of custom servers.
type FakeIPProblem struct {
	Reason    string `json:"reason"`
	Field     string `json:"field"`
	Line      int    `json:"line"`
	Duplicate bool   `json:"duplicate"`
}

// DNSObject is an own dns object of sing-box as JSON.
type DNSObject struct {
	Object string `json:"object"`
}

// DNSLocal is the system's DNS as the direct DNS of a preset.
const DNSLocal = "local"

// PresetRules are the rules of a preset of a kind, or of an endpoint: presets.check gives them back checked, with
// every value as the core reads it and narrower rules over wider ones. The rules of an endpoint take the kinds of an
// advanced preset and the action endpoint alone.
type PresetRules struct {
	Advanced bool         `json:"advanced"`
	Endpoint bool         `json:"endpoint,omitempty"`
	Rules    []PresetRule `json:"rules"`
}

// PresetLists are the rules of a preset as the lists window shows them: a text per action (proxy, direct, block,
// warp; endpoint alone for an endpoint) with a line per rule, each starting with the prefix of its kind.
type PresetLists struct {
	Lists map[string]string `json:"lists"`
}

// PresetListsInput is the text of the lists window and the rules it was written from, of a preset or an endpoint.
type PresetListsInput struct {
	Advanced bool              `json:"advanced"`
	Endpoint bool              `json:"endpoint,omitempty"`
	Rules    []PresetRule      `json:"rules"`
	Lists    map[string]string `json:"lists"`
}

// PresetListProblem is a line of the lists window that became no rule.
type PresetListProblem struct {
	// Action names the tab, Line counts from 1 on it, Text is the line without the spaces around it.
	Action string `json:"action"`
	Line   int    `json:"line"`
	Text   string `json:"text"`
	// Reason is no_prefix, advanced_only for a kind of the advanced preset in a simple one, invalid_entry for a value
	// that is not of its kind, and duplicate for a line already on the tab Other.
	Reason string `json:"reason"`
	Other  string `json:"other"`
}

// PresetListsRead is what the lists window holds: the rules with its lines, and the lines that are none. The rules
// the window has a line for keep their places, those without one stay, and new lines come last; then narrower rules
// rise over wider ones.
type PresetListsRead struct {
	Rules    []PresetRule        `json:"rules"`
	Problems []PresetListProblem `json:"problems"`
}

// PresetLink is a preset as a poros://route/ link. MethodPresetsImport takes the text of a preset file there too.
type PresetLink struct {
	Link string `json:"link"`
}

// PresetPreview is the preset of a link or a file, read before it is imported.
type PresetPreview struct {
	Preset PresetCopy `json:"preset"`
	// Same is the user's preset of that name, whatever its case, for MethodPresetsReplace to replace; none when the
	// name is free or a built-in preset's.
	Same *PresetCopy `json:"same,omitempty"`
	// NewName is the name MethodPresetsImport gives it: its own, or with a number when that is taken.
	NewName string `json:"newName"`
}

// PresetReplace puts the preset of a link or the text of a file in the place of the user's preset ID of the same
// name: it keeps the ID, so it stays chosen and in its place in the list, and an advanced one stays advanced.
type PresetReplace struct {
	ID   string `json:"id"`
	Link string `json:"link"`
}

// PresetFile is a preset as a file of JSON: its name, from the preset's, and its text.
type PresetFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// RunningProgram is a program running now, for a rule by program: the name of its file and its whole path, "" when
// the system does not tell it. System is a program of the system itself, from its folder or without a path.
type RunningProgram struct {
	Name   string `json:"name"`
	Path   string `json:"path"`
	System bool   `json:"system"`
}

// OutsideLink is a link that came from outside Poros, such as a browser.
type OutsideLink struct {
	Link string `json:"link"`
}

// LinkInfo is what a poros:// link from outside asks to add; nothing is added until the user agrees.
type LinkInfo struct {
	// Kind is subscription, preset or server.
	Kind string `json:"kind"`
	// A known subscription is identified by GroupID instead of repeating its URL.
	// A new link supplies its URL and optional name to prefill the add dialog.
	GroupID string `json:"groupId,omitempty"`
	URL     string `json:"url"`
	Name    string `json:"name"`
	// Preset is the copy a preset link adds.
	Preset *PresetCopy `json:"preset,omitempty"`
	// Server is the server a server link adds, without an ID or a group yet; servers.add takes the link itself.
	// Profile is its whole profile, for the editor to change before it is added.
	Server  *Server          `json:"server,omitempty"`
	Profile *profile.Profile `json:"profile,omitempty"`
}

// Kinds of LinkInfo.
const (
	LinkSubscription = "subscription"
	LinkPreset       = "preset"
	LinkServer       = "server"
)

// RenameGroup gives a group the user's name. An empty one takes a subscription back to the provider's title; a group
// of the user's needs a name.
type RenameGroup struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// AddGroup creates a group of the user's.
type AddGroup struct {
	Name string `json:"name"`
}

// AddServers adds the servers of a text to a group of the user's: share links one per line, base64 of them, Clash
// YAML, sing-box or Xray JSON, poros://add/ links.
type AddServers struct {
	// GroupID is the group to add to; empty, NewGroup names a group of the user's to create for them.
	GroupID  string `json:"groupId"`
	NewGroup string `json:"newGroup"`
	Text     string `json:"text"`
}

// ServersAdded is what adding servers did.
type ServersAdded struct {
	Group Group `json:"group"`
	// IDs are the added servers in the order of the text.
	IDs []string `json:"ids"`
	// Skips groups the items of the text that did not become servers by reason.
	Skips []SkipReason `json:"skips"`
	// Draft is an .ovpn that reads keys, certificates or its sign-in from files of their own, added as nothing yet:
	// the profile of it without them, for the editor to fill in and save.
	Draft *profile.Profile `json:"draft,omitempty"`
}

// ServerProfile is a server with all of its settings.
type ServerProfile struct {
	Server  Server          `json:"server"`
	Profile profile.Profile `json:"profile"`
}

// SaveServer updates the server with ID in its current group. A new server goes
// to GroupID or creates the manual group named by NewGroup in the same write.
type SaveServer struct {
	ID       string          `json:"id"`
	GroupID  string          `json:"groupId"`
	NewGroup string          `json:"newGroup,omitempty"`
	Profile  profile.Profile `json:"profile"`
}

// ServerForms is what the profile editor draws: the form of each type of profile and the choices of «New profile».
type ServerForms struct {
	Forms []profile.ProfileForm `json:"forms"`
	New   []profile.NewProfile  `json:"new"`
}

// ServerCheck is what the editor tells of a profile before it is saved.
type ServerCheck struct {
	// Core is the core that would run it with the current settings: sing-box or xray.
	Core string `json:"core"`
	// Problem is why it would not run; none when it would.
	Problem *profile.Problem `json:"problem,omitempty"`
	// Link is its share link once it would run; a chain has none.
	Link string `json:"link"`
}

// ServerIDs names servers, in the order given.
type ServerIDs struct {
	IDs []string `json:"ids"`
}

// ServerLinks are links of servers, in the order they were asked for.
type ServerLinks struct {
	Links []string `json:"links"`
}

// ServerConfig is a server as the core that runs it reads it, for the user to copy.
type ServerConfig struct {
	// Core is sing-box or xray.
	Core string `json:"core"`
	// JSON is the core's outbound, indented.
	JSON string `json:"json"`
}

// Cores of ServerConfig.
const (
	CoreSingBox = "sing-box"
	CoreXray    = "xray"
)

// MoveServers appends servers to GroupID or creates NewGroup with the batch.
// Servers from subscriptions are copied so the provider can still update the originals.
type MoveServers struct {
	IDs      []string `json:"ids"`
	GroupID  string   `json:"groupId"`
	NewGroup string   `json:"newGroup,omitempty"`
}

// SubscriptionLink is returned only for an explicit copy or reveal.
type SubscriptionLink struct {
	URL string `json:"url"`
}

// AddSubscription asks to add a subscription. An empty name takes the provider's title or the host of the URL.
type AddSubscription struct {
	URL  string `json:"url"`
	Name string `json:"name"`
	// SelectIfEmpty selects the first imported server only if there is no selection at commit time.
	SelectIfEmpty bool `json:"selectIfEmpty,omitempty"`
}

// ByID names one object.
type ByID struct {
	ID string `json:"id"`
}

// ServersQuery picks servers: those IDs names, else those of one group, or of all with an empty GroupID.
type ServersQuery struct {
	GroupID string   `json:"groupId"`
	IDs     []string `json:"ids,omitempty"`
}

// ServerSpeed is a speed test of a server: the rates as the test writes them, such as "84.2 Mbps", "" for a
// direction the mode leaves out, and the country of the test's server; Error tells why it failed, in English.
type ServerSpeed struct {
	ServerID string `json:"serverId"`
	Download string `json:"download"`
	Upload   string `json:"upload"`
	Country  string `json:"country"`
	Error    string `json:"error"`
}

// ServersSpeedTested brings speed test results as they come; Done is the last report of a test.
type ServersSpeedTested struct {
	Results []ServerSpeed `json:"results"`
	Done    bool          `json:"done"`
}

// ServerIP is the address sites see a server's traffic come from, with its country; Error tells why the test failed.
type ServerIP struct {
	ServerID string `json:"serverId"`
	IP       string `json:"ip"`
	Country  string `json:"country"`
	Error    string `json:"error"`
}

// ServersIPTested brings IP test results; Done is the last report of a test.
type ServersIPTested struct {
	Results []ServerIP `json:"results"`
	Done    bool       `json:"done"`
}

// ServersResolved counts the servers whose host names were replaced by the addresses they resolve to.
type ServersResolved struct {
	Resolved int `json:"resolved"`
}

// CleanServers removes servers of a group, or of all: those that did not answer their last delay test, the second
// and later of servers that are the same but for the name, and those that protect the traffic poorly.
type CleanServers struct {
	GroupID     string `json:"groupId"`
	Unavailable bool   `json:"unavailable"`
	Duplicates  bool   `json:"duplicates"`
	Insecure    bool   `json:"insecure"`
}

// ServersChanged tells which group's servers changed.
type ServersChanged struct {
	GroupID string `json:"groupId"`
}

// Kinds and algorithms of codes of OTP.
const (
	OTPKindTOTP  = "totp"
	OTPKindHOTP  = "hotp"
	OTPSHA1      = "SHA1"
	OTPSHA256    = "SHA256"
	OTPSHA512    = "SHA512"
	OTPMinDigits = 4
	OTPMaxDigits = 10
	OTPMinPeriod = 1
	OTPMaxPeriod = 3600
)

// OTPEntry is a code of the user's sign-ins in «Tools → OTP». TOTP counts steps of Period seconds; HOTP counts with
// Counter, the counter of its next code, which grows with each one. Secret is base32, upper case and without
// padding. A new entry has no ID.
type OTPEntry struct {
	ID string `json:"id"`
	// Name is the service, Account the user's name there.
	Name      string `json:"name"`
	Account   string `json:"account"`
	Secret    string `json:"secret"`
	Kind      string `json:"kind"`
	Algorithm string `json:"algorithm"`
	Digits    int    `json:"digits"`
	Period    int    `json:"period"`
	Counter   uint64 `json:"counter"`
	// Lost is a secret saved on another computer that this one cannot open: Secret is empty and the entry gives no
	// codes until a secret is saved again.
	Lost bool `json:"lost,omitempty"`
}

// OTPCode is an entry as the list shows it, without its secret. A TOTP code comes with the time it gives way to the
// next one; a HOTP code comes from otp.code alone, since each one moves the counter of the server.
type OTPCode struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Account string `json:"account"`
	Kind    string `json:"kind"`
	Digits  int    `json:"digits"`
	Period  int    `json:"period"`
	Code    string `json:"code"`
	// Until is when Code stops, in Unix milliseconds; 0 without a code.
	Until int64 `json:"until"`
	// Lost is an entry whose secret was saved on another computer: it has no code.
	Lost bool `json:"lost,omitempty"`
}

// OTPText is text with codes: otpauth:// and otpauth-migration:// links and bare base32 secrets by line, or JSON.
type OTPText struct {
	Text string `json:"text"`
}

// OTPProblem is why an entry or a line of text cannot be taken: Line counts from 1, 0 for JSON and for an entry being
// saved. Reason is no_secret, bad_secret, short_secret, bad_kind, bad_algorithm, bad_digits, bad_period,
// bad_counter, bad_link, bad_json or unknown (a line that is no link, JSON or secret); Value is the wrong value,
// never a secret.
type OTPProblem struct {
	Line   int    `json:"line"`
	Name   string `json:"name"`
	Reason string `json:"reason"`
	Value  string `json:"value"`
}

// OTPFailure is the data of an entry otp.save refuses: Reason is invalid_otp, Problem tells why.
type OTPFailure struct {
	Reason  string     `json:"reason"`
	Problem OTPProblem `json:"problem"`
}

// OTPParsed is what text holds, before anything is added; the entries have no IDs.
type OTPParsed struct {
	Entries  []OTPEntry   `json:"entries"`
	Problems []OTPProblem `json:"problems"`
}

// OTPImported counts the entries added from text; one Poros has already is skipped as a duplicate.
type OTPImported struct {
	Added      int          `json:"added"`
	Duplicates int          `json:"duplicates"`
	Problems   []OTPProblem `json:"problems"`
}

// OTPMove moves an entry up (-1) or down (1) the list.
type OTPMove struct {
	ID     string `json:"id"`
	Offset int    `json:"offset"`
}

// OTPLink is an entry as an otpauth:// link, for an authenticator app.
type OTPLink struct {
	Link string `json:"link"`
}

// Endpoint runs alongside the server with any preset. Its rules and any networks its server announces
// take precedence over the preset's rules. WireGuard peers have only explicit rules.
type Endpoint struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Type is openvpn, openvpn-by, openconnect or wireguard.
	Type  string `json:"type"`
	On    bool   `json:"on"`
	Rules int    `json:"rules"`
	// Need is the data for signing in its file came without, which it waits for before it can be on.
	Need []string `json:"need"`
}

// EndpointEntry is an endpoint as its editor shows it and endpoints.save takes it; an empty ID is a new one. The
// profile is its connection, and the profile's name is its name. Its rules have the action endpoint.
type EndpointEntry struct {
	ID      string          `json:"id"`
	On      bool            `json:"on"`
	Profile profile.Profile `json:"profile"`
	Rules   []PresetRule    `json:"rules"`
	// Need is kept from the file the endpoint came from, less what has been filled in since.
	Need []string `json:"need"`
}

// Data for signing in that an endpoint can come without, as Endpoint.Need names them: left out of the file of an
// endpoint, or read by an .ovpn from files of their own. SignInWrapKey is the key of the control channel's
// protection; SignInOTP is a code of «Tools → OTP» to choose for {otp}.
const (
	SignInUsername     = "username"
	SignInPassword     = "password"
	SignInCA           = "ca"
	SignInCert         = "cert"
	SignInKey          = "key"
	SignInKeyPassword  = "keyPassword"
	SignInWrapKey      = "wrapKey"
	SignInOTP          = "otp"
	SignInPrivateKey   = "privateKey"
	SignInPreSharedKey = "preSharedKey"
)

// EndpointMove moves an endpoint up (-1) or down (1) the list.
type EndpointMove struct {
	ID     string `json:"id"`
	Offset int    `json:"offset"`
}

// EndpointExport asks for the file of an endpoint, with the data for signing in or without it.
type EndpointExport struct {
	ID     string `json:"id"`
	SignIn bool   `json:"signIn"`
}

// EndpointFile is an endpoint as a file of JSON: a name for the file, from the endpoint's, and its text.
type EndpointFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// EndpointText is the text of a file to import an endpoint from: a file of an endpoint, or an .ovpn file.
type EndpointText struct {
	Text string `json:"text"`
}

// QRText is text to draw as a QR code.
type QRText struct {
	Text string `json:"text"`
}

// QRCode is the modules of a QR code, a row of '1' and '0' each, without the quiet zone around it.
type QRCode struct {
	Rows []string `json:"rows"`
}

// QRImage is a picture to read QR codes from: a PNG, JPEG or GIF file in base64.
type QRImage struct {
	Image string `json:"image"`
}

// QRScan is what the QR codes on the screen or a picture hold, each text once; none found is no error.
type QRScan struct {
	Texts []string `json:"texts"`
}

// Parts of a backup: profiles are the groups with their settings and servers, routing the user's presets and the
// endpoints, settings all settings of the core, otp the codes of «Tools → OTP».
const (
	BackupProfiles = "profiles"
	BackupRouting  = "routing"
	BackupSettings = "settings"
	BackupOTP      = "otp"
)

// BackupParts picks the parts of a backup. With a password the whole file is sealed: AES-256-GCM under the key
// Argon2id derives from it. Without one it holds the secrets as plain text.
type BackupParts struct {
	Parts    []string `json:"parts"`
	Password string   `json:"password,omitempty"`
	// Refuse a plaintext export that gained secrets since the last preview.
	RequireNoSecrets bool `json:"requireNoSecrets,omitempty"`
}

// BackupFile is a backup to save: its JSON and a name for the file.
type BackupFile struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// BackupText is a backup read from a file, with its password if it is sealed.
type BackupText struct {
	Text     string `json:"text"`
	Password string `json:"password,omitempty"`
}

// BackupRestore is a backup read from a file and the parts of it to put in place of the current ones; no parts are
// all it has. A sealed backup needs its password.
type BackupRestore struct {
	Text     string   `json:"text"`
	Parts    []string `json:"parts"`
	Password string   `json:"password,omitempty"`
}

// BackupInfo is what a backup holds: when and by which Poros it was made, its parts and how much of each.
type BackupInfo struct {
	// Created is in Unix milliseconds.
	Created   int64    `json:"created"`
	Version   string   `json:"version"`
	Parts     []string `json:"parts"`
	Groups    int      `json:"groups"`
	Servers   int      `json:"servers"`
	Presets   int      `json:"presets"`
	Endpoints int      `json:"endpoints"`
	Codes     int      `json:"codes"`
}

// CleanupItem is a trace this copy of Poros left in Windows outside its folder: cleanup.scan tells what there is,
// cleanup.run what stays. The folder itself, the program and its data, is never one.
type CleanupItem struct {
	// Kind is one of the Cleanup kinds; the shell has kinds of its own, autostart and urlScheme.
	Kind string `json:"kind"`
	// Count is how many there are, as shortcuts or rules of the firewall.
	Count int `json:"count"`
	// Rights is a trace only a core with administrator rights removes.
	Rights bool `json:"rights,omitempty"`
	// Error marks an incomplete scan or explains why cleanup.run left a trace.
	Error string `json:"error,omitempty"`
}

// CleanupReport is what cleanup.scan found or cleanup.run left.
type CleanupReport struct {
	Items []CleanupItem `json:"items"`
}

// Kinds of the traces of the core.
const (
	// CleanupSystemProxy is the proxy of Windows pointing at Poros; it gets the user's settings back.
	CleanupSystemProxy = "systemProxy"
	// CleanupProxyRecovery is the entry that gives the proxy of Windows back at the next sign-in after a crash.
	CleanupProxyRecovery = "proxyRecovery"
	// CleanupShortcuts are shortcuts that start this Poros, on the desktop and in the Start menu.
	CleanupShortcuts = "shortcuts"
	// CleanupTempFiles are files Poros left in the Temp folders.
	CleanupTempFiles = "tempFiles"
	// CleanupLogonTask is the task of the Task Scheduler that earlier versions made for rights at sign-in.
	CleanupLogonTask = "logonTask"
	// CleanupTunDevice is the device of the TUN adapter a run left behind.
	CleanupTunDevice = "tunDevice"
	// CleanupFirewall are rules of the Windows firewall for the programs of the folder.
	CleanupFirewall = "firewall"
	// CleanupNetworks are the networks of the TUN adapter that Windows remembers.
	CleanupNetworks = "networks"
	// CleanupProfile stands for the traces in the user's profile, which a core with the rights of another account
	// does not see: a core without rights finds them.
	CleanupProfile = "profile"
)

// Methods the core answers.
const (
	MethodAppInfo = "app.info"
	// MethodAppElevation lets the shell check liveness and rights without opening the network package.
	MethodAppElevation                 = "app.elevation"
	MethodAppAcknowledgeKillSwitch     = "app.acknowledgeKillSwitch"
	MethodAppAcknowledgeConnectionMode = "app.acknowledgeConnectionMode"
	MethodNetworkHelper                = "network.helper"
	// MethodAppDebugInfo gives the versions, the system and the settings as text for a report, without links,
	// keys and the user's addresses.
	MethodAppDebugInfo = "app.debugInfo"
	// MethodAppHandOver preserves the connection guard for an ordinary replacement.
	// A protection change requires a separate reservation with a confirmed stop.
	MethodAppHandOver = "app.handOver"
	MethodSettingsGet = "settings.get"
	// MethodSettingsReveal returns one saved credential for an explicit user action.
	MethodSettingsReveal = "settings.reveal"
	// MethodSettingsSet applies only the supplied fields and returns a SettingsView.
	MethodSettingsSet  = "settings.set"
	MethodGroupsList   = "groups.list"
	MethodGroupsAdd    = "groups.add"
	MethodGroupsRename = "groups.rename"
	MethodGroupsRemove = "groups.remove"
	// MethodGroupsConfigure changes a group and its subscription URL atomically.
	MethodGroupsConfigure     = "groups.configure"
	MethodSubscriptionsAdd    = "subscriptions.add"
	MethodSubscriptionsUpdate = "subscriptions.update"
	// MethodSubscriptionsReveal reads the saved link of one subscription.
	MethodSubscriptionsReveal = "subscriptions.reveal"
	MethodServersList         = "servers.list"
	// MethodServersAdd adds the servers of a text to a group of the user's.
	MethodServersAdd = "servers.add"
	// MethodServersGet gives a server with its whole profile, MethodServersSave stores a changed or new one.
	MethodServersGet    = "servers.get"
	MethodServersSave   = "servers.save"
	MethodServersRemove = "servers.remove"
	// MethodServersClone puts a copy of each server right after it and answers with the IDs of the copies.
	MethodServersClone = "servers.clone"
	// MethodServersMove answers with the IDs the servers have in the group they went to.
	MethodServersMove = "servers.move"
	// MethodServersLinks gives the share links of servers: the link of the protocol, which other clients read, or
	// poros://add/ for a server such a link cannot carry whole.
	MethodServersLinks = "servers.links"
	// MethodServersDeepLinks gives servers as poros://add/ links, which carry all of their settings.
	MethodServersDeepLinks = "servers.deepLinks"
	// MethodServersExport gives a server as the outbound of the core that runs it.
	MethodServersExport = "servers.export"
	// MethodServersForms gives what the profile editor draws.
	MethodServersForms = "servers.forms"
	// MethodServersCheck tells, of a profile not saved yet, which core would run it, why it would not run, and its
	// share link; it takes servers.save's parameters.
	MethodServersCheck = "servers.check"
	MethodPresetsList  = "presets.list"
	// MethodConnectionNeedsTLSConsent checks the selected route before replacing a process.
	// A true result requires confirmation to connect without TLS spoofing.
	MethodConnectionNeedsTLSConsent = "connection.needsTLSConsent"
	// MethodConnectionStart accepts an optional ConnectionStart and returns the state immediately.
	// The result of an accepted start arrives in connection.changed.
	MethodConnectionStart = "connection.start"
	MethodConnectionStop  = "connection.stop"
	// Native shell only. The interface approves the ID, never the URL or session values.
	MethodBrowserLogin  = "vpn.browserLogin"
	MethodBrowserResult = "vpn.browserResult"
	// MethodConnectionsList lists the open connections; MethodConnectionsClose closes one by its ID, or all of them
	// without one.
	MethodConnectionsList  = "connections.list"
	MethodConnectionsClose = "connections.close"
	// MethodStatsNow gives what «Statistics → Now» takes from the core; MethodStatsTraffic the history of traffic.
	MethodStatsNow        = "stats.now"
	MethodStatsTraffic    = "stats.traffic"
	MethodConnectionState = "connection.state"
	// MethodNetworkCheck starts a check of the addresses and DNS at once; network.changed brings the result.
	MethodNetworkCheck = "network.check"
	MethodNetworkState = "network.state"
	// MethodServersTest measures the delay of servers; servers.tested brings the results.
	MethodServersTest = "servers.test"
	// MethodServersSpeedTest measures the speed of servers one by one, as speedTestMode says; servers.speedTested
	// brings the results.
	MethodServersSpeedTest = "servers.speedTest"
	// MethodServersIPTest finds the address sites see each server's traffic come from; servers.ipTested brings it.
	MethodServersIPTest = "servers.ipTest"
	// MethodServersResolve replaces the host names of servers by the addresses they resolve to;
	// TLS and HTTP keep the names.
	MethodServersResolve = "servers.resolve"
	// MethodServersClearResults forgets the delay, speed and IP tests of servers; MethodServersStopTests stops the
	// tests that run.
	MethodServersClearResults = "servers.clearResults"
	MethodServersStopTests    = "servers.stopTests"
	MethodServersResetTraffic = "servers.resetTraffic"
	// MethodServersClean removes servers as CleanServers says and answers with their IDs.
	MethodServersClean = "servers.clean"
	// MethodPresetsGet gives a preset for the editor; a built-in one comes with Builtin set, to show and to copy.
	MethodPresetsGet = "presets.get"
	// MethodPresetsSave stores a user's preset, a new one when it has no ID; its rules are checked as by
	// MethodPresetsCheck.
	MethodPresetsSave   = "presets.save"
	MethodPresetsRemove = "presets.remove"
	MethodPresetsExport = "presets.export"
	// MethodPresetsFile gives a preset as a file, which MethodPresetsImport reads as it does a link.
	MethodPresetsFile   = "presets.file"
	MethodPresetsImport = "presets.import"
	// MethodPresetsRead reads what MethodPresetsImport takes without adding it; MethodPresetsReplace takes it in
	// place of the user's preset of the same name.
	MethodPresetsRead    = "presets.read"
	MethodPresetsReplace = "presets.replace"
	// MethodPresetsCheck checks the rules of a preset without saving them; a wrong one fails with a RuleProblem as
	// the data of the error.
	MethodPresetsCheck = "presets.check"
	// MethodDNSCheck has sing-box read an own dns object in a connection, as settings.set does, without saving it.
	MethodDNSCheck = "dns.check"
	// MethodWARPRegister registers a new device of WARP at Cloudflare, through the running connection when there is
	// one, and keeps it in the settings for its mode: the settings come back.
	MethodWARPRegister = "warp.register"
	// MethodPresetsWriteLists gives the rules of a preset as the text of the lists window, MethodPresetsReadLists
	// the rules with that text and the lines it could not read; neither saves anything.
	MethodPresetsWriteLists = "presets.writeLists"
	MethodPresetsReadLists  = "presets.readLists"
	// MethodProgramsRunning gives the programs running now, each file once: those of the user by name, then those of
	// the system.
	MethodProgramsRunning = "programs.running"
	// MethodLinksParse reads a poros:// link without adding anything.
	MethodLinksParse = "links.parse"
	// MethodLogsGet gives the lines of the core's log after a byte, or the last ones.
	MethodLogsGet = "logs.get"
	// MethodKillSwitchState gives what the kill switch holds; the setting, Start and Stop change it.
	MethodKillSwitchState = "killSwitch.state"
	// MethodUpdatesCheck looks for a new release and downloads it in the background; it answers at once, and
	// updates.changed tells how it went.
	MethodUpdatesCheck = "updates.check"
	MethodUpdatesState = "updates.state"
	// The shell reserves installation only while disconnected. If the
	// updater cannot start, it releases the reservation.
	MethodUpdatesInstall       = "updates.install"
	MethodUpdatesCancelInstall = "updates.cancelInstall"
	// MethodOTPList gives the codes of «Tools → OTP» in their order; MethodOTPGet one entry with its secret.
	MethodOTPList = "otp.list"
	MethodOTPGet  = "otp.get"
	// MethodOTPParse reads text with codes without adding anything; MethodOTPImport adds what it reads.
	MethodOTPParse  = "otp.parse"
	MethodOTPImport = "otp.import"
	// MethodOTPSave adds an entry without an ID at the end, or replaces the one with its ID.
	MethodOTPSave   = "otp.save"
	MethodOTPRemove = "otp.remove"
	MethodOTPMove   = "otp.move"
	// MethodOTPCode gives the code to use now: TOTP's of the moment, or HOTP's next one, which moves its counter.
	MethodOTPCode = "otp.code"
	MethodOTPLink = "otp.link"
	// MethodQREncode draws text as a QR code; MethodQRScan reads the QR codes on all monitors. The window of Poros
	// keeps itself out of the snapshot while it scans. MethodQRRead reads the QR codes on a picture.
	MethodQREncode = "qr.encode"
	MethodQRScan   = "qr.scan"
	MethodQRRead   = "qr.read"
	// MethodBackupSensitiveParts lists sections that need a plaintext warning, without returning their contents.
	MethodBackupSensitiveParts = "backup.sensitiveParts"
	// MethodBackupCreate gives a backup of the parts asked for; MethodBackupInspect tells what a backup holds, and
	// MethodBackupRestore checks it whole, stops the connection and puts its parts in place, each whole.
	MethodBackupCreate  = "backup.create"
	MethodBackupInspect = "backup.inspect"
	MethodBackupRestore = "backup.restore"
	// MethodEndpointsList gives the endpoints in the user's order; MethodEndpointsSave keeps one, a new one at the end.
	MethodEndpointsList   = "endpoints.list"
	MethodEndpointsGet    = "endpoints.get"
	MethodEndpointsSave   = "endpoints.save"
	MethodEndpointsRemove = "endpoints.remove"
	MethodEndpointsMove   = "endpoints.move"
	// MethodEndpointsExport gives the file of an endpoint; MethodEndpointsImport adds one, off, from such a file or an
	// .ovpn file.
	MethodEndpointsExport = "endpoints.export"
	MethodEndpointsImport = "endpoints.import"
	// MethodCleanupScan finds traces of this copy outside its folder.
	// MethodCleanupRun requires a confirmed disconnect before disabling autostart
	// and removing those traces. It reports any items left behind.
	MethodCleanupScan = "cleanup.scan"
	MethodCleanupRun  = "cleanup.run"
)

// Events the core sends without a request.
const (
	EventSettingsChanged    = "settings.changed"
	EventGroupsChanged      = "groups.changed"
	EventServersChanged     = "servers.changed"
	EventConnectionChanged  = "connection.changed"
	EventNetworkChanged     = "network.changed"
	EventServersTested      = "servers.tested"
	EventServersSpeedTested = "servers.speedTested"
	EventServersIPTested    = "servers.ipTested"
	// EventConnectionTraffic comes every second while the connection runs.
	EventConnectionTraffic = "connection.traffic"
	EventPresetsChanged    = "presets.changed"
	EventKillSwitchChanged = "killSwitch.changed"
	EventUpdatesChanged    = "updates.changed"
	// EventOTPChanged brings the list of codes, as otp.list gives it, after an entry changed.
	EventOTPChanged = "otp.changed"
	// EventEndpointsChanged brings the list of endpoints, as endpoints.list gives it, after one changed.
	EventEndpointsChanged = "endpoints.changed"
)

// Reasons in the data of a failed request, and in Group.Error, for the interface to translate.
const (
	ReasonInvalidURL          = "invalid_url"
	ReasonDuplicate           = "duplicate"
	ReasonNotFound            = "not_found"
	ReasonUnknownPreset       = "unknown_preset"
	ReasonInvalidValue        = "invalid_value"
	ReasonSubscriptionChanged = "subscription_changed"
	// ReasonSingleServer is a link to one server where a subscription was asked for.
	ReasonSingleServer       = "single_server"
	ReasonTestNetworkChanged = "test_network_changed"
	ReasonTestIncomplete     = "test_incomplete"
	// ReasonFetchFailed is a subscription that did not download: no network, an error page, a timeout.
	ReasonFetchFailed    = "fetch_failed"
	ReasonDeviceRequired = "device_required"
	ReasonDeviceLimit    = "device_limit"
	ReasonDeviceBlocked  = "device_blocked"
	// ReasonWARPFailed is a registration of WARP that Cloudflare did not complete; ErrorText says why.
	ReasonWARPFailed = "warp_failed"
	// ReasonInvalidSubscription is a download that is no subscription format Poros reads.
	ReasonInvalidSubscription = "invalid_subscription"
	// ReasonNoServers is a subscription, or a text to add servers from, without a server Poros can run.
	ReasonNoServers = "no_servers"
	// ReasonSubscriptionURL is a subscription's link where servers were to be added: it is added as a subscription.
	ReasonSubscriptionURL = "subscription_url"
	// ReasonNotManual is a subscription where a group of the user's was asked for: servers are added and moved only
	// there.
	ReasonNotManual = "not_manual"
	// ReasonNoServer is a start before a server is chosen, or after it left its group.
	ReasonNoServer = "no_server"
	// ReasonServerUnsupported is a server neither core runs.
	ReasonServerUnsupported = "server_unsupported"
	// ReasonNeedsElevation is TUN in a core without administrator rights.
	ReasonNeedsElevation = "needs_elevation"
	// ReasonSpoofUnavailable leaves the current session intact until the caller explicitly confirms a retry.
	ReasonSpoofUnavailable = "spoof_unavailable"
	// ReasonKillSwitchNeedsElevation is the kill switch in a core without administrator rights.
	ReasonKillSwitchNeedsElevation = "kill_switch_needs_elevation"
	// ReasonKillSwitchFailed is a block of the kill switch that did not turn on or went away.
	ReasonKillSwitchFailed = "kill_switch_failed"
	// ReasonKillSwitchReleaseFailed means a Stop did not confirm removal of this window's system block.
	ReasonKillSwitchReleaseFailed = "kill_switch_release_failed"
	// ReasonPortBusy is the port of the mixed inbound held by another program.
	ReasonPortBusy = "port_busy"
	// ReasonPortPoros is the port of the mixed inbound held by another Poros on this computer, as of another Windows
	// user.
	ReasonPortPoros = "port_poros"
	// ReasonTunTaken is a TUN asked for while another Poros on this computer has its own on: Windows has one set of
	// routes for every user.
	ReasonTunTaken               = "tun_taken"
	ReasonTunUnavailable         = "tun_unavailable"
	ReasonSystemProxyUnavailable = "system_proxy_unavailable"
	// ReasonKillSwitchTaken is a block of the kill switch asked for while another Poros on this computer holds one.
	ReasonKillSwitchTaken = "kill_switch_taken"
	// ReasonStartFailed is a core that refused to start; ErrorText has its words.
	ReasonStartFailed    = "start_failed"
	ReasonLoginCancelled = "login_cancelled"
	ReasonLoginFailed    = "login_failed"
	ReasonLoginBlocked   = "login_blocked"
	ReasonLoginTimeout   = "login_timeout"
	ReasonLoginBeforeTun = "login_before_tun"
	// ReasonEndpointFailed is an endpoint that is on and did not connect; ErrorText names it.
	ReasonEndpointFailed = "endpoint_failed"
	// ReasonEndpointNameTaken is an endpoint saved under the name of another one.
	ReasonEndpointNameTaken = "endpoint_name_taken"
	// ReasonSignInMissing is an endpoint turned on while the data for signing in its file came without is missing.
	ReasonSignInMissing = "sign_in_missing"
	// ReasonKeyPassword is a server or an endpoint of OpenVPN|BY whose key its password does not open, or one without
	// the password it needs; ErrorText names it.
	ReasonKeyPassword = "key_password"
	// ReasonSecretsLost is a server, an endpoint, a subscription, a code of OTP or a setting whose secrets were saved
	// on another computer, which this one cannot open; ErrorText names it. They wait to be typed in again or to come
	// back from a backup.
	ReasonSecretsLost = "secrets_lost"
	// ReasonSystemProxyFailed is a connection that runs without the system proxy, which could not be set.
	ReasonSystemProxyFailed = "system_proxy_failed"
	// ReasonSystemProxyReleaseFailed asks the user to retry restoring the previous OS settings.
	ReasonSystemProxyReleaseFailed = "system_proxy_release_failed"
	// ReasonStopFailed reports an engine or network session that did not confirm shutdown.
	ReasonStopFailed = "stop_failed"
	// ReasonStopTimeout is a connection that did not close in time; the core has to restart to let go of it.
	ReasonStopTimeout = "stop_timeout"
	// ReasonTunBusy is a TUN adapter of an earlier core that Windows has not removed yet.
	ReasonTunBusy = "tun_busy"
	// ReasonCheckOff is a check asked for while the user has it turned off.
	ReasonCheckOff = "check_off"
	// ReasonCheckFailed is a check of which a part did not work: a service did not answer.
	ReasonCheckFailed = "check_failed"
	// ReasonInvalidEntry is a value of a preset rule that is not of its kind: no site, address, port or program.
	ReasonInvalidEntry = "invalid_entry"
	// ReasonNoPrefix is a line of the lists window without the prefix of its kind.
	ReasonNoPrefix = "no_prefix"
	// ReasonAdvancedOnly is what only an advanced preset has, found in a simple one: a kind, several conditions or
	// values, an inverted or switched-off rule, a direct DNS.
	ReasonAdvancedOnly = "advanced_only"
	// ReasonNoCondition is a preset rule without conditions, ReasonEmptyCondition a condition without values.
	ReasonNoCondition    = "no_condition"
	ReasonEmptyCondition = "empty_condition"
	// ReasonInvalidLink is a preset or poros:// link Poros cannot read.
	ReasonInvalidLink = "invalid_link"
	// ReasonUpdateFailed is a check or download of an update that did not work.
	ReasonUpdateFailed = "update_failed"
	// ReasonUpdateUnavailable is a build that does not update itself: it has no version or no updater.exe.
	ReasonUpdateUnavailable = "update_unavailable"
	ReasonUpdateDisconnect  = "update_disconnect"
	ReasonUpdateInstalling  = "update_installing"
	// ReasonUpdateNotReady means the selected release is no longer ready or its archive changed.
	ReasonUpdateNotReady = "update_not_ready"
	// ReasonPresetNameTaken is a preset saved under the name of another one: the tray and the lists would not tell
	// them apart.
	ReasonPresetNameTaken = "preset_name_taken"
	// ReasonOTPMissing is a server whose sign-in has {otp} but no code of «Tools → OTP» chosen, or one that is
	// gone.
	ReasonOTPMissing = "otp_missing"
	// ReasonInvalidOTP is an entry of OTP that cannot be saved; the data is an OTPFailure.
	ReasonInvalidOTP = "invalid_otp"
	// ReasonQRTooLong is text longer than the largest QR code holds.
	ReasonQRTooLong = "qr_too_long"
	// ReasonScanUnsupported is a scan of the screen on a system Poros cannot take a snapshot on yet,
	// ReasonScanFailed one the system refused.
	ReasonScanUnsupported = "scan_unsupported"
	ReasonScanFailed      = "scan_failed"
	// ReasonBadPicture is a picture to read QR codes from that is no PNG, JPEG or GIF, is damaged or too large.
	ReasonBadPicture = "bad_picture"
	// ReasonInvalidBackup is a file that is no backup of Poros, or one with a part that cannot be taken; the message
	// says what.
	ReasonInvalidBackup = "invalid_backup"
	// ReasonBackupChanged means a plaintext export now needs a warning.
	ReasonBackupChanged = "backup_changed"
	// ReasonRestoreInProgress prevents a new connection, install or restore while data is being replaced.
	ReasonRestoreInProgress = "restore_in_progress"
	// ReasonCleanupInProgress reserves the disconnected session until trace removal finishes.
	ReasonCleanupInProgress = "cleanup_in_progress"
	// ReasonProfileBusy prevents a protection change from racing an active connection.
	ReasonProfileBusy = "profile_busy"
	// ReasonBackupPassword is a backup sealed with a password, asked for without one; ReasonBackupPasswordWrong one
	// that the password does not open.
	ReasonBackupPassword      = "backup_password"
	ReasonBackupPasswordWrong = "backup_password_wrong"
)
