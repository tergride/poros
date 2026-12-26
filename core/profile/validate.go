package profile

import (
	"bytes"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"math"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"golang.org/x/net/idna"
)

var shadowsocksMethods = []string{
	"2022-blake3-aes-128-gcm", "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305", "none",
	"aes-128-gcm", "aes-192-gcm", "aes-256-gcm", "chacha20-ietf-poly1305", "xchacha20-ietf-poly1305",
	"aes-128-ctr", "aes-192-ctr", "aes-256-ctr", "aes-128-cfb", "aes-192-cfb", "aes-256-cfb",
	"rc4-md5", "chacha20-ietf", "xchacha20",
}

var shadowsocksPlugins = []string{"", "obfs-local", "v2ray-plugin"}

// sing-quic refuses to hop ports more often.
const minHopInterval = 5 * time.Second

// Validate checks what every core needs to start the profile: its type and part, the server, the credentials and
// TLS settings a core would start with.
func (p Profile) Validate() error {
	if err := p.validatePart(); err != nil {
		return err
	}
	// The compound profiles have no address of their own.
	switch p.Type {
	case TypeChain:
		return p.Chain.validate()
	case TypeCustom:
		return p.Custom.validate()
	case TypeDirect:
		return nil
	}
	if strings.TrimSpace(p.Server) == "" {
		return NewProblem(ProblemMissing, "the server address is missing").In("server")
	}
	for _, m := range []*Multiplex{p.muxOf(TypeVLESS), p.muxOf(TypeVMess), p.muxOf(TypeTrojan), p.muxOf(TypeShadowsocks)} {
		if m != nil && m.Mode != "" && m.Mode != SwitchOn && m.Mode != SwitchOff {
			return NewProblem(ProblemUnsupportedValue, "the multiplex must be on, off or empty, not %q", m.Mode).In("mux.mode").About(m.Mode)
		}
	}
	if p.ServerPort < 1 || p.ServerPort > 65535 {
		return NewProblem(ProblemPortRange, "the server port %d is not from 1 to 65535", p.ServerPort).In("port").About(p.ServerPort)
	}
	switch p.Type {
	case TypeVLESS:
		if err := requiredField(p.VLESS.UUID, "uuid", "the VLESS UUID"); err != nil {
			return err
		}
		if err := p.VLESS.XrayMultiplex.validate(); err != nil {
			return err
		}
		if p.VLESS.Transport.Type == TransportXHTTP {
			if err := validateXHTTP(p.VLESS.Transport.XHTTP); err != nil {
				return err
			}
		}
		if err := p.VLESS.TLS.validateVerification(); err != nil {
			return err
		}
		if err := p.VLESS.TLS.validateTLS(p.VLESS.Transport.Type); err != nil {
			return err
		}
		if p.VLESS.NeedsXray() {
			if t := p.VLESS.Transport.Type; t == TransportHTTP || t == TransportQUIC {
				return NewProblem(ProblemXrayTransport, "Xray no longer runs the %s transport", t).In("transport.type").About(t).AsUnsupported()
			}
			return p.VLESS.TLS.validateXray()
		}
		return nil
	case TypeVMess:
		if err := requiredField(p.VMess.UUID, "uuid", "the VMess UUID"); err != nil {
			return err
		}
		if err := p.VMess.Transport.validateSingBox(p.VMess.TLS.Enabled); err != nil {
			return err
		}
		return p.VMess.TLS.validate(p.VMess.Transport.Type)
	case TypeTrojan:
		if err := requiredField(p.Trojan.Password, "password", "the Trojan password"); err != nil {
			return err
		}
		if err := p.Trojan.Transport.validateSingBox(p.Trojan.TLS.Enabled); err != nil {
			return err
		}
		return p.Trojan.TLS.validate(p.Trojan.Transport.Type)
	case TypeShadowsocks:
		return p.Shadowsocks.validate()
	case TypeHysteria2:
		return p.Hysteria2.validate()
	case TypeTUIC:
		if !isUUID(strings.TrimSpace(p.TUIC.UUID)) {
			// The value stays out of the message: a TUIC v4 server puts its token there.
			return NewProblem(ProblemTUICVersion, "the TUIC UUID is not a UUID; only TUIC v5 servers work").In("uuid").AsUnsupported()
		}
		return p.TUIC.TLS.validate("")
	case TypeHTTP:
		return p.HTTP.TLS.validate("")
	case TypeAnyTLS:
		if err := requiredField(p.AnyTLS.Password, "password", "the AnyTLS password"); err != nil {
			return err
		}
		return p.AnyTLS.TLS.validate("")
	case TypeWireGuard:
		return p.WireGuard.validate()
	case TypeHysteria:
		return p.Hysteria.validate()
	case TypeNaive:
		return p.Naive.validate()
	case TypeSSH:
		return p.SSH.validate()
	case TypeSnell:
		return p.Snell.validate()
	case TypeOpenVPN:
		return p.OpenVPN.validate(false)
	case TypeOpenVPNBY:
		return p.OpenVPN.validate(true)
	case TypeOpenConnect:
		return p.OpenConnect.validate()
	case TypeMASQUE:
		return p.MASQUE.validate()
	}
	return nil
}

var openVPNNetworks = []string{"", "udp", "udp4", "udp6", "tcp", "tcp4", "tcp6"}

// The cryptography of OpenVPN|BY that Poros runs: the BTLS suites of STB 34.101.65, DWP first as OpenVPN|BY lists
// them, the belt ciphers of the data channel and the digests of its HMAC.
var (
	btlsSuites = []string{
		"DHE-BIGN-WITH-BELT-DWP-HBELT", "DHT-BIGN-WITH-BELT-DWP-HBELT", "DHE-BIGN-WITH-BELT-CTR-MAC-HBELT", "DHT-BIGN-WITH-BELT-CTR-MAC-HBELT",
	}
	beltCiphers = []string{"belt-cbc256", "belt-cfb256", "belt-cbc192", "belt-cfb192", "belt-cbc128", "belt-cfb128"}
	bashDigests = []string{"bash512", "bash384", "bash256", "belt-hash"}
)

// validate checks the choices against what sing-box's OpenVPN takes and that the keys are PEM blocks; by is
// OpenVPN|BY, which runs its own cryptography alone.
func (o *OpenVPN) validate(by bool) error {
	if err := o.validateCryptography(by); err != nil {
		return err
	}
	choices := []struct {
		value, what, label string
		allowed            []string
	}{
		{o.Network, "network", "openvpn.network", openVPNNetworks},
		{o.ControlWrap.Type, "control channel protection", "openvpn.wrap", []string{"", "tls_auth", "tls_crypt", "tls_crypt_v2"}},
		{o.ControlWrap.Direction, "tls-auth direction", "openvpn.wrapDirection", []string{"", "server", "client"}},
		{o.VerifyNameType, "verify-x509-name type", "openvpn.verifyNameType", []string{"", "subject", "name", "name-prefix"}},
		{o.RemoteCertTLS, "remote-cert-tls", "openvpn.remoteCertTls", []string{"", "server", "client", "none"}},
		{o.TLSVersionMin, "minimum TLS version", "tls.minVersion", []string{"", "1.0", "1.1", "1.2", "1.3"}},
		{o.TLSVersionMax, "maximum TLS version", "tls.maxVersion", []string{"", "1.0", "1.1", "1.2", "1.3"}},
		{o.Compression, "compression", "openvpn.compression", []string{"", "none", "no", "lz4", "lz4-v2", "stub", "stub-v2", "disabled", "off"}},
		{o.CompressionLZO, "LZO compression", "openvpn.lzo", []string{"", "none", "no", "yes", "adaptive", "asym", "disabled", "off"}},
	}
	for _, c := range choices {
		if !slices.Contains(c.allowed, c.value) {
			return NewProblem(ProblemUnsupportedValue, "OpenVPN's %s %q is not supported", c.what, c.value).In(c.label).About(c.value).AsUnsupported()
		}
	}
	// allow-compression has no field of its own.
	if !slices.Contains([]string{"", "no", "asym", "yes"}, o.AllowCompression) {
		return NewProblem(ProblemAllowCompression, "OpenVPN's allow-compression %q is not supported", o.AllowCompression).About(o.AllowCompression).AsUnsupported()
	}
	for _, r := range o.Remotes {
		if strings.TrimSpace(r.Server) == "" || r.Port < 1 || r.Port > 65535 || !slices.Contains(openVPNNetworks, r.Network) {
			return NewProblem(ProblemOpenVPNRemote, "the OpenVPN remote %q is not a server with a port from 1 to 65535", r.Server).About(r.Server)
		}
	}
	durations := []struct{ text, label string }{
		{o.PingInterval, "openvpn.ping"}, {o.PingRestart, "openvpn.pingRestart"}, {o.RenegotiateInterval, "openvpn.renegotiate"},
	}
	for _, d := range durations {
		if d.text != "" && goDuration(d.text) == "" {
			return NewProblem(ProblemNotDuration, "%q is not a duration such as 10s", d.text).In(d.label).About(d.text)
		}
	}
	pems := []struct{ text, marker, what, label string }{
		{o.CA, "CERTIFICATE-----", "the OpenVPN CA", "pem.ca"},
		{o.Cert, "CERTIFICATE-----", "the OpenVPN client certificate", "pem.cert"},
		{o.Key, "PRIVATE KEY-----", "the OpenVPN client key", "pem.key"},
		{o.ControlWrap.Key, "-----BEGIN OpenVPN", "the key of " + strings.ReplaceAll(o.ControlWrap.Type, "_", "-"), "openvpn.wrapKey"},
	}
	for _, p := range pems {
		if p.text != "" && !strings.Contains(p.text, p.marker) {
			return NewProblem(ProblemNotPEM, "%s is not a PEM block", p.what).In(p.label)
		}
	}
	switch {
	case (o.Cert == "") != (o.Key == ""):
		return certKeyPair("the OpenVPN client certificate and its key go together", o.Cert)
	case o.ControlWrap.Type != "" && o.ControlWrap.Key == "":
		return NewProblem(ProblemMissing, "the key of the control channel protection is missing").In("openvpn.wrapKey")
	case o.CA == "" && len(o.PeerFingerprint) == 0:
		return NewProblem(ProblemOpenVPNCA, "OpenVPN needs the CA of the server's certificate or its fingerprint").In("pem.ca")
	}
	return nil
}

// certKeyPair is a client certificate without its key, or a key without its certificate: the field left empty.
func certKeyPair(text, cert string) error {
	label := "pem.key"
	if cert == "" {
		label = "pem.cert"
	}
	return NewProblem(ProblemCertKeyPair, "%s", text).In(label)
}

func mtuRange(mtu int) error {
	return NewProblem(ProblemMTURange, "the MTU %d is not from 576 to 65535", mtu).In("mtu").About(mtu)
}

// validateCryptography keeps OpenVPN|BY to the cryptography it runs, BTLS over TLS 1.2 with belt and bash, and the
// settings of it out of plain OpenVPN.
func (o *OpenVPN) validateCryptography(by bool) error {
	if !by {
		if len(o.TLSCipher) > 0 || o.KeyPassword != "" {
			label := "pem.keyPassword"
			if len(o.TLSCipher) > 0 {
				label = "openvpn.tlsCipher"
			}
			return NewProblem(ProblemOpenVPNBYOnly, "the TLS suites and the password of the key are settings of OpenVPN|BY").In(label).AsUnsupported()
		}
		return nil
	}
	if len(o.TLSCipher) == 0 {
		return NewProblem(ProblemMissing, "OpenVPN|BY needs the BTLS suites of its control channel").In("openvpn.tlsCipher")
	}
	for _, suite := range o.TLSCipher {
		if !slices.Contains(btlsSuites, suite) {
			return NewProblem(ProblemBTLSSuite, "OpenVPN|BY runs the BTLS suites alone, not %q", suite).In("openvpn.tlsCipher").About(suite).AsUnsupported()
		}
	}
	for _, v := range []string{o.TLSVersionMin, o.TLSVersionMax} {
		if v != "" && v != "1.2" {
			return NewProblem(ProblemBTLSVersion, "BTLS is defined for TLS 1.2 alone, not %s", v).About(v).AsUnsupported()
		}
	}
	ciphers := append(slices.Clone(o.DataCiphers), o.Cipher, o.DataCiphersFallback)
	if !slices.ContainsFunc(ciphers, func(c string) bool { return c != "" }) {
		return NewProblem(ProblemBeltCipherMissing, "OpenVPN|BY needs a belt cipher of its data channel").In("openvpn.dataCiphers")
	}
	for _, c := range ciphers {
		if c != "" && !slices.Contains(beltCiphers, strings.ToLower(c)) {
			return NewProblem(ProblemBeltCipher, "OpenVPN|BY runs the belt ciphers alone, not %q", c).About(c).AsUnsupported()
		}
	}
	switch {
	case o.Auth == "":
		return NewProblem(ProblemMissing, "OpenVPN|BY needs the digest of its HMAC: bash256, bash384, bash512 or belt-hash").In("openvpn.auth")
	case !slices.Contains(bashDigests, strings.ToLower(o.Auth)):
		return NewProblem(ProblemBashDigest, "OpenVPN|BY runs the HMAC of bash256, bash384, bash512 or belt-hash, not %q", o.Auth).In("openvpn.auth").About(o.Auth).AsUnsupported()
	}
	return nil
}

var openConnectFlavors = []string{"", "anyconnect", "gp", "fortinet", "f5", "pulse", "nc"}

func (o *OpenConnect) validate() error {
	switch {
	case !slices.Contains(openConnectFlavors, o.Flavor):
		return NewProblem(ProblemUnsupportedValue, "the OpenConnect gateway %q is not supported", o.Flavor).In("openconnect.flavor").About(o.Flavor).AsUnsupported()
	case o.SAML && (o.Flavor != "f5" || o.Insecure):
		return NewProblem(ProblemF5SAML, "SAML requires an F5 gateway with certificate verification").In("openconnect.saml")
	case o.Path != "" && !strings.HasPrefix(o.Path, "/"):
		return NewProblem(ProblemPathSlash, "the gateway's path starts with /").In("transport.path")
	case (o.Cert == "") != (o.Key == ""):
		return certKeyPair("the OpenConnect client certificate and its key go together", o.Cert)
	case o.CA != "" && !strings.Contains(o.CA, "CERTIFICATE-----"):
		return NewProblem(ProblemNotPEM, "the OpenConnect CA is not a PEM block").In("pem.ca")
	case o.MTU != 0 && (o.MTU < 576 || o.MTU > 65535):
		return mtuRange(o.MTU)
	}
	return nil
}

func (m *MASQUE) validate() error {
	switch {
	case !m.TLS.Enabled:
		return NewProblem(ProblemNeedsTLS, "MASQUE needs TLS").About("MASQUE")
	case m.Version < 0 || m.Version > 3:
		return NewProblem(ProblemMASQUEHTTP, "MASQUE over HTTP/%d is not supported", m.Version).In("masque.version").About(m.Version).AsUnsupported()
	case m.Path != "" && !strings.HasPrefix(m.Path, "/"):
		return NewProblem(ProblemPathSlash, "the MASQUE path starts with /").In("transport.path")
	case m.MTU != 0 && (m.MTU < 576 || m.MTU > 65535):
		return mtuRange(m.MTU)
	}
	return m.TLS.validate("")
}

func (t TLS) validate(transport string) error {
	if t.needsXrayVerification() {
		return NewProblem(ProblemVerificationMode, "additional certificate checks require VLESS with Xray").AsUnsupported()
	}
	return t.validateTLS(transport)
}

func (t TLS) needsXrayVerification() bool {
	return t.UseSystemCA || t.Reality.MLDSA65Verify != "" || len(t.VerifyPeerCertByName) > 0
}

func (t TLS) validateVerification() error {
	if t.UseSystemCA && (!t.Enabled || t.Reality.Enabled) {
		return NewProblem(ProblemVerificationMode, "system roots require TLS without REALITY").In("tls.useSystemCA")
	}
	if key := t.Reality.MLDSA65Verify; key != "" {
		if !t.Enabled || !t.Reality.Enabled {
			return NewProblem(ProblemVerificationMode, "ML-DSA-65 verification requires REALITY").In("tls.mldsa65Verify")
		}
		if len(key) != base64.RawURLEncoding.EncodedLen(1952) {
			return invalidMLDSAKey()
		}
		if raw, err := base64.RawURLEncoding.Strict().DecodeString(key); err != nil || len(raw) != 1952 {
			return invalidMLDSAKey()
		}
	}
	if len(t.VerifyPeerCertByName) != 0 {
		if !t.Enabled || t.Reality.Enabled {
			return NewProblem(ProblemVerificationMode, "checking certificate names requires TLS without REALITY").In("tls.verifyPeerCertByName")
		}
		for _, name := range t.VerifyPeerCertByName {
			if addr, err := netip.ParseAddr(name); err == nil && addr.Zone() == "" {
				continue
			}
			ascii, err := idna.Lookup.ToASCII(name)
			if err != nil || ascii == "" || len(strings.TrimSuffix(ascii, ".")) > 253 || strings.HasPrefix(ascii, ".") || strings.Contains(ascii, "..") {
				return invalidPeerNames()
			}
			for _, label := range strings.Split(strings.TrimSuffix(ascii, "."), ".") {
				if len(label) > 63 {
					return invalidPeerNames()
				}
			}
		}
	}
	return nil
}

func (t TLS) validateTLS(transport string) error {
	if transport == TransportQUIC {
		if !t.Enabled {
			return NewProblem(ProblemNeedsTLS, "the QUIC transport needs TLS").In("transport.type").About("QUIC")
		}
		if t.Reality.Enabled {
			return NewProblem(ProblemRealityQUIC, "REALITY does not work over the QUIC transport").In("transport.type")
		}
	}
	if t.MinVersion != "" && t.MaxVersion != "" && t.MinVersion > t.MaxVersion {
		return NewProblem(ProblemTLSVersions, "the minimum TLS version is above the maximum").In("tls.minVersion")
	}
	for name, value := range map[string]string{"fragment": t.Fragment, "spoof": t.Spoof} {
		if value != "" && value != SwitchOn && value != SwitchOff {
			return NewProblem(ProblemUnsupportedValue, "the TLS %s must be on, off or empty, not %q", name, value).In("tls." + name).About(value)
		}
	}
	if t.Spoof == SwitchOn && t.DisableSNI {
		return NewProblem(ProblemSpoofNoSNI, "a forged TLS handshake needs the server name that disable_sni leaves out").In("tls.disableSni")
	}
	if t.Spoof == SwitchOn && t.SpoofSNI != "" && strings.EqualFold(t.SpoofSNI, t.ServerName) {
		return NewProblem(ProblemSpoofSameSNI, "the forged server name must differ from the real one").In("tls.spoofSni")
	}
	if !t.Reality.Enabled {
		return nil
	}
	if key, err := base64.RawURLEncoding.DecodeString(t.Reality.PublicKey); err != nil || len(key) != 32 {
		return NewProblem(ProblemRealityKey, "the REALITY public key is not 32 bytes in URL-safe base64").In("tls.realityPublicKey")
	}
	// sing-box decodes the short ID into 8 bytes and panics on a longer one.
	if _, err := hex.DecodeString(t.Reality.ShortID); err != nil || len(t.Reality.ShortID) > 16 {
		return NewProblem(ProblemRealityShortID, "the REALITY short ID must be up to 16 hex digits, an even number of them").In("tls.realityShortId")
	}
	if t.ECH.Enabled {
		return NewProblem(ProblemRealityECH, "REALITY cannot be combined with ECH").In("tls.ech")
	}
	if t.DisableSNI && !t.Insecure {
		return NewProblem(ProblemRealityNoSNI, "REALITY cannot run with disable_sni").In("tls.disableSni")
	}
	return nil
}

func invalidMLDSAKey() error {
	return NewProblem(ProblemRealityMLDSA, "the REALITY ML-DSA-65 public key must be 1952 bytes in unpadded URL-safe base64").In("tls.mldsa65Verify")
}

func invalidPeerNames() error {
	return NewProblem(ProblemPeerNames, "expected certificate names or IP addresses").In("tls.verifyPeerCertByName")
}

func (m XrayMultiplex) validate() error {
	for _, limit := range []struct {
		field      string
		value, max int
	}{
		{"xrayMux.maxInnerConns", m.MaxInnerConns, math.MaxInt16},
		{"xrayMux.xudpMaxInnerConns", m.XUDPMaxInnerConns, math.MaxInt16},
		{"xrayMux.maxReuseTimes", m.MaxReuseTimes, math.MaxInt32},
		{"xrayMux.xudpMaxReuseTimes", m.XUDPMaxReuseTimes, math.MaxInt32},
	} {
		if limit.value < 0 || limit.value > limit.max {
			return NewProblem(ProblemUnsupportedValue, "the multiplex limit must be between 0 and %d", limit.max).In(limit.field).About(limit.value)
		}
	}
	switch m.XUDPProxyUDP443 {
	case "", "reject", "allow", "skip":
	default:
		return NewProblem(ProblemUnsupportedValue, "invalid multiplex UDP/443 policy").In("xrayMux.udp443").About(m.XUDPProxyUDP443)
	}
	if m.Enabled && m.MaxInnerConns == 0 && m.XUDPMaxInnerConns == 0 {
		return NewProblem(ProblemXrayMuxEmpty, "enable at least one TCP or XUDP pool").In("xrayMux.enabled")
	}
	return nil
}

// NeedsXray keeps Xray-only VLESS options intact even if REALITY ordinarily runs on sing-box.
func (v *VLESS) NeedsXray() bool {
	return v.Flow == vlessFlowVisionUDP443 || v.XrayMultiplex.Enabled || v.TLS.needsXrayVerification() ||
		v.Encryption != "" || v.Transport.Type == TransportXHTTP || (v.Transport.HeaderType == "http" && v.TLS.Enabled)
}

// validateSingBox refuses the Xray transports of a protocol only sing-box runs.
func (t Transport) validateSingBox(tls bool) error {
	if t.Type == TransportXHTTP {
		return NewProblem(ProblemXHTTPVLESS, "XHTTP works only with VLESS").In("transport.type").AsUnsupported()
	}
	if t.HeaderType == "http" && tls {
		return NewProblem(ProblemHTTPHeaderTLS, "HTTP header obfuscation under TLS works only with VLESS").In("transport.headerType").AsUnsupported()
	}
	return nil
}

// validateXray refuses TLS settings Xray has no way to express.
func (t TLS) validateXray() error {
	if !t.Enabled || t.Reality.Enabled {
		return nil
	}
	if t.Insecure && len(t.CertificateSHA256) == 0 {
		return NewProblem(ProblemXrayInsecure, "Xray no longer skips the certificate check; the server needs a certificate pin").In("tls.certificatePin").AsUnsupported()
	}
	if len(t.CertificatePublicKeySHA256) > 0 {
		return NewProblem(ProblemXrayKeyPin, "Xray pins only the certificate, not the server key").In("tls.publicKeyPin").AsUnsupported()
	}
	if t.DisableSNI {
		return NewProblem(ProblemXraySNI, "Xray always sends the server name").In("tls.disableSni").AsUnsupported()
	}
	if t.ECH.Enabled && len(t.ECH.Config) == 0 {
		return NewProblem(ProblemXrayECH, "Xray needs the ECH config itself, not a DNS lookup for it").In("tls.echConfig").AsUnsupported()
	}
	return nil
}

func (h *Hysteria2) validate() error {
	// The password may be empty.
	if err := validatePortHopping(h.ServerPorts, h.HopInterval); err != nil {
		return err
	}
	if err := h.Realm.validate(len(h.ServerPorts) > 0); err != nil {
		return err
	}
	return h.TLS.validate("")
}

func validatePortHopping(ports []string, hopInterval string) error {
	for _, item := range ports {
		if ranges, err := hysteriaPortRanges(item); err != nil || len(ranges) != 1 || !strings.Contains(item, ":") {
			return NewProblem(ProblemPortRanges, "the port range %q is not written as 20000:30000", item).In("hysteria.ports").About(item)
		}
	}
	if interval, _ := time.ParseDuration(hopInterval); len(ports) > 0 && interval > 0 && interval < minHopInterval {
		return NewProblem(ProblemHopInterval, "port hopping needs at least %v between hops", minHopInterval).In("hysteria.hopInterval").About(minHopInterval)
	}
	return nil
}

// On reports a realm in use: it takes the place of the server's address.
func (r HysteriaRealm) On() bool { return r.ServerURL != "" || r.RealmID != "" }

func (r HysteriaRealm) validate(hopping bool) error {
	if !r.On() {
		return nil
	}
	if u, err := url.Parse(r.ServerURL); err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return NewProblem(ProblemRealmURL, "the realm service must be an https:// address").In("realm.server")
	}
	if strings.TrimSpace(r.RealmID) == "" {
		return NewProblem(ProblemMissing, "the realm ID is missing").In("realm.id")
	}
	if hopping {
		return NewProblem(ProblemRealmHopping, "a realm cannot be combined with port hopping").In("hysteria.ports")
	}
	return nil
}

func (h *Hysteria) validate() error {
	if h.UpMbps <= 0 || h.DownMbps <= 0 {
		label := "hysteria.down"
		if h.UpMbps <= 0 {
			label = "hysteria.up"
		}
		return NewProblem(ProblemHysteriaSpeeds, "Hysteria v1 needs the upload and download speeds").In(label)
	}
	if err := validatePortHopping(h.ServerPorts, h.HopInterval); err != nil {
		return err
	}
	return h.TLS.validate("")
}

func (w *WireGuard) validate() error {
	keys := []struct {
		key, what, label string
		optional         bool
	}{
		{w.PrivateKey, "private key", "wireguard.privateKey", false},
		{w.PeerPublicKey, "peer's public key", "wireguard.peerPublicKey", false},
		{w.PreSharedKey, "pre-shared key", "wireguard.preSharedKey", true},
	}
	for _, k := range keys {
		if k.key == "" && k.optional {
			continue
		}
		if decoded, err := base64.StdEncoding.DecodeString(k.key); err != nil || len(decoded) != 32 {
			return NewProblem(ProblemBase64Key, "the WireGuard %s must be 32 bytes in base64", k.what).In(k.label)
		}
	}
	if len(w.Address) == 0 {
		return NewProblem(ProblemMissing, "the WireGuard tunnel needs its own address, such as 172.16.0.2/32").In("wireguard.address")
	}
	for _, address := range w.Address {
		if _, err := netip.ParsePrefix(address); err != nil {
			return NewProblem(ProblemWireGuardAddress, "the WireGuard address %q is not written as 172.16.0.2/32", address).In("wireguard.address").About(address)
		}
	}
	if len(w.Reserved) != 0 && len(w.Reserved) != 3 {
		return NewProblem(ProblemReserved, "WireGuard's reserved bytes are three numbers").In("wireguard.reserved")
	}
	for _, b := range w.Reserved {
		if b < 0 || b > 255 {
			return NewProblem(ProblemReserved, "WireGuard's reserved bytes are numbers from 0 to 255").In("wireguard.reserved")
		}
	}
	if w.MTU != 0 && (w.MTU < 576 || w.MTU > 65535) {
		return mtuRange(w.MTU)
	}
	if w.PersistentKeepalive < 0 || w.PersistentKeepalive > 65535 {
		return NewProblem(ProblemKeepaliveRange, "the keepalive interval is not from 0 to 65535 seconds").In("wireguard.keepalive")
	}
	return nil
}

var naiveCongestionControls = []string{"", "bbr", "bbr2", "cubic", "reno"}

// validate refuses the TLS settings Chromium's stack has no room for: it checks the certificate as a browser does.
func (n *Naive) validate() error {
	t := n.TLS
	switch {
	case !t.Enabled:
		return NewProblem(ProblemNeedsTLS, "NaiveProxy needs TLS").About("NaiveProxy")
	case t.needsXrayVerification() || t.Insecure || len(t.CertificateSHA256) > 0 || len(t.CertificatePublicKeySHA256) > 0:
		return NewProblem(ProblemNaiveCertificate, "NaiveProxy checks the server certificate as a browser does: it cannot skip the check or pin a certificate").AsUnsupported()
	case t.DisableSNI || len(t.ALPN) > 0 || t.MinVersion != "" || t.MaxVersion != "" || t.UTLS.Enabled || t.Reality.Enabled:
		return NewProblem(ProblemNaiveTLS, "NaiveProxy takes only the server name and ECH of the TLS settings").AsUnsupported()
	case !slices.Contains(naiveCongestionControls, n.QUICCongestionControl):
		return NewProblem(ProblemUnsupportedValue, "unknown QUIC congestion control %q", n.QUICCongestionControl).In("congestion").About(n.QUICCongestionControl).AsUnsupported()
	case n.InsecureConcurrency < 0:
		return NewProblem(ProblemNegative, "the number of connections cannot be negative").In("naive.concurrency")
	}
	return nil
}

func (s *SSH) validate() error {
	if key := strings.TrimSpace(s.PrivateKey); key != "" && !(strings.Contains(key, "-----BEGIN ") && strings.Contains(key, "PRIVATE KEY-----")) {
		return NewProblem(ProblemSSHKey, "the SSH private key must be the whole block from -----BEGIN to the PRIVATE KEY----- line").In("ssh.privateKey")
	}
	for _, key := range s.HostKey {
		if len(strings.Fields(key)) < 2 {
			return NewProblem(ProblemSSHHostKey, "the host key %q is not written as ssh-ed25519 AAAA...", key).In("ssh.hostKey").About(key)
		}
	}
	return nil
}

func (s *Snell) validate() error {
	switch s.Version {
	case 4:
		if !slices.Contains([]string{"", "none", "http", "tls"}, s.ObfsMode) {
			return NewProblem(ProblemUnsupportedValue, "unknown Snell obfuscation %q", s.ObfsMode).In("snell.obfs").About(s.ObfsMode).AsUnsupported()
		}
		if s.Mode != "" {
			return NewProblem(ProblemSnellSetting, "the Snell mode is a setting of version 6").In("snell.mode").About(6)
		}
	case 6:
		if !slices.Contains([]string{"", "default", "unshaped", "unsafe-raw"}, s.Mode) {
			return NewProblem(ProblemUnsupportedValue, "unknown Snell mode %q", s.Mode).In("snell.mode").About(s.Mode).AsUnsupported()
		}
		if s.ObfsMode != "" || s.ObfsHost != "" {
			return NewProblem(ProblemSnellSetting, "Snell obfuscation is a setting of version 4").In("snell.obfs").About(4)
		}
	default:
		return NewProblem(ProblemSnellVersion, "Snell v%d is not supported; sing-box runs versions 4 and 6", s.Version).In("snell.version").About(s.Version).AsUnsupported()
	}
	return requiredField(s.PSK, "snell.psk", "the Snell PSK")
}

func (s ShadowTLS) validate(plugin string) error {
	switch {
	case s.Version == 0:
		return nil
	case s.Version < 1 || s.Version > 3:
		return NewProblem(ProblemShadowTLSVersion, "ShadowTLS v%d is not supported; versions 1 to 3 are", s.Version).In("shadowtls.version").About(s.Version).AsUnsupported()
	case plugin != "":
		return NewProblem(ProblemShadowTLSPlugin, "ShadowTLS cannot be combined with a Shadowsocks plugin").In("shadowsocks.plugin")
	case s.Version > 1 && s.Password == "":
		return NewProblem(ProblemMissing, "the ShadowTLS password is missing").In("shadowtls.password")
	case strings.TrimSpace(s.TLS.ServerName) == "":
		return NewProblem(ProblemMissing, "ShadowTLS needs the site of its handshake as the server name").In("shadowtls.site")
	case s.TLS.Reality.Enabled || s.TLS.ECH.Enabled:
		return NewProblem(ProblemShadowTLSTLS, "ShadowTLS runs neither REALITY nor ECH").AsUnsupported()
	}
	return s.TLS.validate("")
}

func (p Profile) validatePart() error {
	parts := []struct {
		kind string
		set  bool
	}{
		{TypeVLESS, p.VLESS != nil}, {TypeVMess, p.VMess != nil}, {TypeTrojan, p.Trojan != nil},
		{TypeShadowsocks, p.Shadowsocks != nil}, {TypeHysteria2, p.Hysteria2 != nil}, {TypeTUIC, p.TUIC != nil},
		{TypeSOCKS, p.SOCKS != nil}, {TypeHTTP, p.HTTP != nil}, {TypeAnyTLS, p.AnyTLS != nil},
		{TypeWireGuard, p.WireGuard != nil}, {TypeHysteria, p.Hysteria != nil}, {TypeNaive, p.Naive != nil},
		{TypeSSH, p.SSH != nil}, {TypeSnell, p.Snell != nil},
		{TypeOpenVPN, p.OpenVPN != nil}, {TypeOpenConnect, p.OpenConnect != nil}, {TypeMASQUE, p.MASQUE != nil},
		{TypeChain, p.Chain != nil}, {TypeCustom, p.Custom != nil}, {TypeDirect, p.Direct != nil},
	}
	kind := PartOf(p.Type)
	known := false
	for _, part := range parts {
		switch {
		case part.kind == kind && !part.set:
			return NewProblem(ProblemPartMissing, "the %s settings are missing", p.Type).About(p.Type)
		case part.kind == kind:
			known = true
		case part.set:
			return NewProblem(ProblemPartForeign, "a %s server carries %s settings", p.Type, part.kind).About(part.kind)
		}
	}
	if !known {
		return NewProblem(ProblemUnknownType, "unknown server type %q", p.Type).About(p.Type)
	}
	return nil
}

func requiredField(value, label, what string) error {
	if strings.TrimSpace(value) == "" {
		return NewProblem(ProblemMissing, "%s is missing", what).In(label)
	}
	return nil
}

func (s *Shadowsocks) validate() error {
	if s.Method == "" {
		return NewProblem(ProblemMissing, "the Shadowsocks method is missing").In("shadowsocks.method")
	}
	if !slices.Contains(shadowsocksMethods, s.Method) {
		return NewProblem(ProblemUnsupportedValue, "unknown Shadowsocks method %q", s.Method).In("shadowsocks.method").About(s.Method).AsUnsupported()
	}
	if !slices.Contains(shadowsocksPlugins, s.Plugin) {
		return NewProblem(ProblemUnsupportedValue, "the Shadowsocks plugin %q is not supported; use obfs-local or v2ray-plugin", s.Plugin).In("shadowsocks.plugin").About(s.Plugin).AsUnsupported()
	}
	if err := s.ShadowTLS.validate(s.Plugin); err != nil {
		return err
	}
	keySize := 32
	switch s.Method {
	case "none":
		return nil
	case "2022-blake3-aes-128-gcm":
		keySize = 16
	case "2022-blake3-aes-256-gcm", "2022-blake3-chacha20-poly1305":
	default:
		if s.Password == "" {
			return NewProblem(ProblemMissing, "the Shadowsocks password is missing").In("password")
		}
		return nil
	}
	// 2022 methods take base64 keys of the cipher's size; AES ones may join several with ':' for multiple users.
	keys := strings.Split(s.Password, ":")
	if s.Method == "2022-blake3-chacha20-poly1305" && len(keys) > 1 {
		return NewProblem(ProblemShadowsocksSingleKey, "2022-blake3-chacha20-poly1305 takes a single key").In("password")
	}
	for _, key := range keys {
		decoded, err := base64.StdEncoding.DecodeString(key)
		if err != nil || len(decoded) != keySize || strings.ContainsFunc(key, unicode.IsSpace) {
			return NewProblem(ProblemShadowsocksKey, "a %s key must be %d bytes in base64", s.Method, keySize).In("password").About(keySize)
		}
	}
	return nil
}

// isUUID accepts the forms sing-box's UUID parser (gofrs) does: canonical, 32 hex digits, braced or urn:uuid:.
func isUUID(text string) bool {
	switch len(text) {
	case 32, 36:
	case 34, 38:
		if text[0] != '{' || text[len(text)-1] != '}' {
			return false
		}
		text = text[1 : len(text)-1]
	case 41, 45:
		var ok bool
		if text, ok = strings.CutPrefix(text, "urn:uuid:"); !ok {
			return false
		}
	default:
		return false
	}
	for i := 0; i < len(text); i++ {
		dash := len(text) == 36 && (i == 8 || i == 13 || i == 18 || i == 23)
		if c := text[i]; dash && c != '-' || !dash && !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func (c *Chain) validate() error {
	if len(c.Servers) < 2 {
		return NewProblem(ProblemChainShort, "a chain needs at least two servers").In("chain.servers")
	}
	seen := map[string]bool{}
	for _, id := range c.Servers {
		if strings.TrimSpace(id) == "" {
			return NewProblem(ProblemChainGap, "a server of the chain is missing").In("chain.servers")
		}
		if seen[id] {
			return NewProblem(ProblemChainTwice, "a server comes twice in the chain").In("chain.servers")
		}
		seen[id] = true
	}
	return nil
}

// Outbounds that are not servers, which a custom profile cannot be.
var customInfraTypes = []string{"direct", "block", "dns", "selector", "urltest"}

// validate checks the shape of a custom outbound; whether sing-box takes it, its check tells when it is saved.
func (c *Custom) validate() error {
	var head struct {
		Type   any           `json:"type"`
		Detour singBoxDetour `json:"detour"`
	}
	if trimmed := bytes.TrimSpace(c.JSON); len(trimmed) == 0 || trimmed[0] != '{' || json.Unmarshal(c.JSON, &head) != nil {
		return NewProblem(ProblemNotJSONObject, "the custom outbound is not a JSON object").In("custom.json")
	}
	kind, _ := head.Type.(string)
	switch {
	case strings.TrimSpace(kind) == "":
		return NewProblem(ProblemCustomType, "the custom outbound has no type").In("custom.json")
	case slices.Contains(customInfraTypes, kind):
		return NewProblem(ProblemCustomNotServer, "a %s outbound is no server", kind).In("custom.json").About(kind)
	case head.Detour.tag != "":
		return NewProblem(ProblemCustomDetour, "Poros dials the custom outbound itself; to go through another server, make a chain").In("custom.json")
	}
	return nil
}

// muxOf gives the multiplex of a profile of kind, nil for another kind.
func (p Profile) muxOf(kind string) *Multiplex {
	switch {
	case p.Type != kind:
		return nil
	case p.VLESS != nil:
		return &p.VLESS.Multiplex
	case p.VMess != nil:
		return &p.VMess.Multiplex
	case p.Trojan != nil:
		return &p.Trojan.Multiplex
	case p.Shadowsocks != nil:
		return &p.Shadowsocks.Multiplex
	}
	return nil
}
