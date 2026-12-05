package config

// PasskeySite is one human-approved WebAuthn relying party.
//
// The entry is the allowlist: `kc passkey register` and `kc passkey login`
// refuse a site until `kc passkey approve` writes it. The key is the RP ID
// (registrable domain), and Origin pins the exact scheme/host/port the browser
// must show before signing.
type PasskeySite struct {
	Origin     string `toml:"origin,omitempty"`
	UserName   string `toml:"username,omitempty"`
	ApprovedAt string `toml:"approved_at,omitempty"`
	// Auto keeps the entry usable without another human prompt. Nil defaults
	// to true; an explicit false makes every signature ask the user first.
	Auto *bool `toml:"auto,omitempty"`
}

// AutoEnabled reports whether an agent may sign without a new approval.
func (s PasskeySite) AutoEnabled() bool {
	return s.Auto == nil || *s.Auto
}

// PasskeyEnabled returns whether any relying party has been approved.
func (c Config) PasskeyEnabled() bool {
	return len(c.Passkey) > 0
}
