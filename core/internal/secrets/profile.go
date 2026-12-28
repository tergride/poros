package secrets

// Earlier readers refuse an unresolvable keyring reference instead of
// generating a machine key and silently rewriting portable credentials.
func PortableMarker() []byte {
	return append([]byte{schemeKeyring}, "poros-portable-v1"...)
}

// The first profile format fixes the cost before any work on a portable file.
// Other password formats, including backups, have their own compatibility rules.
func (s PasswordSealed) ValidProfileKey() bool {
	return s.KDF == KDFArgon2id && s.Time == passwordTime && s.Memory == passwordMemory &&
		s.Threads == passwordThreads && len(s.Salt) == 16 && len(s.Nonce) == 12 && len(s.Data) == KeySize+16
}
