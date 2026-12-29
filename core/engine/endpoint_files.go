package engine

import (
	"cmp"
	"slices"
	"strings"

	"PorosCore/internal/jsonrpc"
	"PorosCore/profile"
)

const endpointFileKind = "poros-endpoint"

// endpointFile is an endpoint as a file: its connection, its rules, and the data for signing in it was written
// without. The ID of a code of OTP is of this computer and never goes in.
type endpointFile struct {
	Kind    string          `json:"kind"`
	Version int             `json:"v"`
	Profile profile.Profile `json:"profile"`
	Rules   []linkRule      `json:"rules,omitempty"`
	Need    []string        `json:"need,omitempty"`
}

// ExportEndpoint writes an endpoint as a file. Without the data for signing in, the file names what it left out, so
// that an import asks for exactly that.
func (e *Engine) ExportEndpoint(p EndpointExport) (EndpointFile, error) {
	entry, err := e.EndpointEntry(p.ID)
	if err != nil {
		return EndpointFile{}, err
	}
	prof := entry.Profile
	fields := signInFields(&prof)
	need := slices.Clone(entry.Need)
	if otp := fields[SignInOTP]; otp != nil && *otp != "" {
		*otp = ""
		need = append(need, SignInOTP)
	}
	if !p.SignIn {
		for _, name := range signInOrder {
			if field, ok := fields[name]; ok && personal(prof, name) && *field != "" {
				*field = ""
				need = append(need, name)
			}
		}
	}
	text, err := routingFileText(endpointFile{
		Kind: endpointFileKind, Version: 1, Profile: prof, Rules: linkRules(entry.Rules), Need: stillNeeded(need, prof),
	})
	if err != nil {
		return EndpointFile{}, err
	}
	return EndpointFile{Name: fileName(prof.Name) + ".json", Text: text}, nil
}

// personal tells the data for signing in that is the user's own and stays out of a file without it. The CA and the
// keys of tls-auth and tls-crypt are the server's, shared by all its clients; the key of tls-crypt-v2 is the client's
// own. The code of OTP is this computer's, and stays out of any file.
func personal(p profile.Profile, name string) bool {
	switch name {
	case SignInOTP, SignInCA:
		return false
	case SignInWrapKey:
		return p.OpenVPN != nil && p.OpenVPN.ControlWrap.Type == "tls_crypt_v2"
	}
	return true
}

// ImportEndpoint adds an endpoint, off, from the file of one or from an .ovpn file. It needs the data for signing in
// the file came without; a name that is taken gets a number: "Office 2".
func (e *Engine) ImportEndpoint(p EndpointText) (Endpoint, error) {
	text := strings.TrimSpace(p.Text)
	if len(text) > maxRoutingFile {
		return Endpoint{}, jsonrpc.Failed(ReasonInvalidLink, "the file is larger than %d KB", maxRoutingFile>>10)
	}
	var entry EndpointEntry
	var err error
	if strings.HasPrefix(text, "{") {
		entry, err = readEndpointFile(text)
	} else {
		entry, err = readOpenVPNFile(text)
	}
	if err != nil {
		return Endpoint{}, err
	}
	// A code of OTP is chosen on this computer: {otp} waits for it.
	fields := signInFields(&entry.Profile)
	if otp := fields[SignInOTP]; otp != nil {
		*otp = ""
		if usesOTP(fields) {
			entry.Need = append(entry.Need, SignInOTP)
		}
	}
	entry.Profile.Name = cmp.Or(strings.TrimSpace(entry.Profile.Name), entry.Profile.Server)
	entry.ID, entry.On = "", false
	return e.saveEndpoint(entry, numberDuplicate)
}

func readEndpointFile(text string) (EndpointEntry, error) {
	var file endpointFile
	if !readRoutingJSON([]byte(text), &file) || file.Kind != endpointFileKind || file.Version != 1 {
		return EndpointEntry{}, jsonrpc.Failed(ReasonInvalidLink, "it holds no Poros endpoint")
	}
	return EndpointEntry{Profile: file.Profile, Rules: rulesFromLink(file.Rules), Need: file.Need}, nil
}

// readOpenVPNFile reads an .ovpn file as an endpoint without rules. It needs what it reads from files of their own, a
// name and a password it asks for and has not got, and the password of a key that has one.
func readOpenVPNFile(text string) (EndpointEntry, error) {
	p, files, err := profile.ReadOpenVPNConfig([]byte(text))
	if err != nil {
		return EndpointEntry{}, jsonrpc.Failed(ReasonInvalidLink, "it holds no Poros endpoint and no OpenVPN config: %v", err)
	}
	entry := EndpointEntry{Profile: p, Rules: []PresetRule{}}
	signIn := p.OpenVPN.Username == "" && (files.Credentials || asksSignIn(text))
	for _, need := range []struct {
		name string
		on   bool
	}{
		{SignInUsername, signIn}, {SignInPassword, signIn}, {SignInCA, files.CA}, {SignInCert, files.Cert}, {SignInKey, files.Key},
		{SignInKeyPassword, true}, {SignInWrapKey, files.WrapKey},
	} {
		if need.on {
			entry.Need = append(entry.Need, need.name)
		}
	}
	return entry, nil
}

// asksSignIn tells an .ovpn file with auth-user-pass: the server asks for a name and a password.
func asksSignIn(text string) bool {
	for line := range strings.Lines(text) {
		if fields := strings.Fields(line); len(fields) > 0 && strings.EqualFold(fields[0], "auth-user-pass") {
			return true
		}
	}
	return false
}
