package profile

import (
	"errors"
	"fmt"
)

// Reasons of a Problem.
const (
	// ProblemMissing is an empty Field that the profile needs.
	ProblemMissing = "missing"
	// ProblemNotPEM is a Field that holds no PEM block.
	ProblemNotPEM = "not_pem"
	// ProblemUnsupportedValue is a Value of Field neither core runs.
	ProblemUnsupportedValue = "unsupported_value"
	// ProblemNotDuration is a Value of Field that is no duration such as 10s.
	ProblemNotDuration = "not_duration"
	// ProblemNotJSONObject is a Field that holds no JSON object.
	ProblemNotJSONObject = "not_json_object"
	// ProblemPathSlash is a path in Field that does not start with /.
	ProblemPathSlash = "path_slash"
	// ProblemNegative is a negative number in Field.
	ProblemNegative = "negative"
	// ProblemBase64Key is a key in Field that is not 32 bytes in base64.
	ProblemBase64Key = "base64_key"
	// ProblemCertificatePin is a Value of Field that is no SHA-256 in base64.
	ProblemCertificatePin = "certificate_pin"
	// ProblemSnellSetting is a Field of Snell version Value only.
	ProblemSnellSetting = "snell_setting"

	ProblemPortRange      = "port_range"
	ProblemMTURange       = "mtu_range"
	ProblemKeepaliveRange = "keepalive_range"
	ProblemReserved       = "reserved"
	ProblemCertKeyPair    = "cert_key_pair"
	ProblemKeyPassword    = "key_password"
	ProblemBadKey         = "bad_key"

	// ProblemPartMissing and ProblemPartForeign are a profile without the settings of its type Value, or with the
	// settings of another type Value.
	ProblemPartMissing = "part_missing"
	ProblemPartForeign = "part_foreign"
	ProblemUnknownType = "unknown_type"

	ProblemTUICVersion       = "tuic_version"
	ProblemOpenVPNRemote     = "openvpn_remote"
	ProblemOpenVPNCA         = "openvpn_ca"
	ProblemAllowCompression  = "allow_compression"
	ProblemOpenVPNBYOnly     = "openvpn_by_only"
	ProblemBTLSSuite         = "btls_suite"
	ProblemBTLSVersion       = "btls_version"
	ProblemBeltCipherMissing = "belt_cipher_missing"
	ProblemBeltCipher        = "belt_cipher"
	ProblemBashDigest        = "bash_digest"
	// ProblemNeedsTLS is a protocol or transport Value that runs only over TLS.
	ProblemNeedsTLS     = "needs_tls"
	ProblemMASQUEHTTP   = "masque_http"
	ProblemXrayMuxEmpty = "xray_mux_empty"
	ProblemF5SAML       = "f5_saml"

	ProblemRealityQUIC          = "reality_quic"
	ProblemRealityKey           = "reality_key"
	ProblemRealityMLDSA         = "reality_mldsa"
	ProblemPeerNames            = "peer_names"
	ProblemVerificationMode     = "verification_mode"
	ProblemVerificationConflict = "verification_conflict"
	ProblemRealityShortID       = "reality_short_id"
	ProblemRealityECH           = "reality_ech"
	ProblemRealityNoSNI         = "reality_no_sni"
	ProblemTLSVersions          = "tls_versions"
	ProblemSpoofNoSNI           = "spoof_no_sni"
	ProblemSpoofSameSNI         = "spoof_same_sni"
	ProblemSpoofNoName          = "spoof_no_name"

	ProblemXrayTransport         = "xray_transport"
	ProblemXrayInsecure          = "xray_insecure"
	ProblemXrayKeyPin            = "xray_key_pin"
	ProblemXraySNI               = "xray_sni"
	ProblemXrayECH               = "xray_ech"
	ProblemXHTTPVLESS            = "xhttp_vless"
	ProblemXHTTPH2Params         = "xhttp_h2_params"
	ProblemXHTTPDownload         = "xhttp_download"
	ProblemXHTTPDownloadInsecure = "xhttp_download_insecure"
	ProblemHTTPHeaderTLS         = "http_header_tls"

	ProblemPortRanges       = "port_ranges"
	ProblemHopInterval      = "hop_interval"
	ProblemRealmURL         = "realm_url"
	ProblemRealmHopping     = "realm_hopping"
	ProblemHysteriaSpeeds   = "hysteria_speeds"
	ProblemWireGuardAddress = "wireguard_address"
	ProblemNaiveCertificate = "naive_certificate"
	ProblemNaiveTLS         = "naive_tls"
	ProblemSSHKey           = "ssh_key"
	ProblemSSHHostKey       = "ssh_host_key"
	ProblemSnellVersion     = "snell_version"

	ProblemShadowTLSVersion     = "shadowtls_version"
	ProblemShadowTLSPlugin      = "shadowtls_plugin"
	ProblemShadowTLSTLS         = "shadowtls_tls"
	ProblemShadowsocksSingleKey = "shadowsocks_single_key"
	ProblemShadowsocksKey       = "shadowsocks_key"
	ProblemChainShort           = "chain_short"
	ProblemChainGap             = "chain_gap"
	ProblemChainTwice           = "chain_twice"
	ProblemChainSelf            = "chain_self"
	ProblemChainInChain         = "chain_in_chain"
	ProblemChainDirect          = "chain_direct"
	ProblemChainGone            = "chain_gone"
	ProblemChainXray            = "chain_xray"
	ProblemCustomType           = "custom_type"
	ProblemCustomNotServer      = "custom_not_server"
	ProblemCustomDetour         = "custom_detour"

	// ProblemSingBoxRefused and ProblemXrayRefused are sing-box or Xray refusing the profile in their own words, Value.
	ProblemSingBoxRefused = "singbox_refused"
	ProblemXrayRefused    = "xray_refused"
)

// Problem is why the cores would not run a profile, for the interface to tell in its own words: it has words for
// each reason, and Field and Value fill them in.
type Problem struct {
	// Reason is one of the Problem constants; empty for a problem the interface has no words for.
	Reason string `json:"reason"`
	// Field is the label of the field the problem is in, as Field.Label names it.
	Field string `json:"field,omitempty"`
	// Value is what the problem is about: a wrong value, a number its words need, or a core's own words.
	Value string `json:"value,omitempty"`
	// Text is the problem in English, as the error says it.
	Text string `json:"text"`

	unsupported bool
}

func (p *Problem) Error() string { return p.Text }

func (p *Problem) Is(target error) bool { return p.unsupported && target == ErrUnsupported }

// NewProblem makes a Problem of reason with its English text.
func NewProblem(reason, format string, args ...any) *Problem {
	return &Problem{Reason: reason, Text: fmt.Sprintf(format, args...)}
}

// In names the field of the problem by its label.
func (p *Problem) In(label string) *Problem {
	p.Field = label
	return p
}

// About gives the value the problem is about.
func (p *Problem) About(value any) *Problem {
	p.Value = fmt.Sprint(value)
	return p
}

// AsUnsupported makes the problem match ErrUnsupported: a server neither core can run, as opposed to a broken one.
func (p *Problem) AsUnsupported() *Problem {
	p.unsupported = true
	return p
}

// ProblemOf gives the Problem of err; an error that is none becomes one without a reason, with its text.
func ProblemOf(err error) *Problem {
	var problem *Problem
	if errors.As(err, &problem) {
		return problem
	}
	return &Problem{Text: err.Error()}
}
