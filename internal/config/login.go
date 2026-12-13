package config

// LoginSite is one human-approved browser login target.
//
// The entry is the allowlist: a site only becomes usable by `kc login` after
// `kc login approve` writes it. Credential names are resolved through the
// normal resolver, so middleware policy and audit still apply.
type LoginSite struct {
	Credential string `toml:"credential"`
	OTP        string `toml:"otp,omitempty"`
	Origin     string `toml:"origin,omitempty"`
	Username   string `toml:"username,omitempty"`
	ApprovedAt string `toml:"approved_at,omitempty"`
	// OTPPath lists the visible controls to click, in order, when the second
	// factor page hides the code field behind a method picker. Each entry must
	// match the control's exact text. Empty means no extra clicks.
	OTPPath []string `toml:"otp_path,omitempty"`
	// OTPAfter lists the visible controls to click after the password was
	// submitted, when the second-factor page is a method picker with no code
	// field. Google's picker is such a page: the code field only appears after
	// the approved method is chosen. Empty means no extra clicks.
	OTPAfter []string `toml:"otp_after,omitempty"`
	// SessionHosts names extra hosts where the signed-in session may be
	// observed after login, when the provider moves to a different registrable
	// domain (single sign-on). Observations are read-only: `kc login status`
	// reports the page state and never types into it. Empty means only the
	// approved origin and its registrable domain may be observed.
	SessionHosts []string `toml:"session_hosts,omitempty"`
	// Auto keeps the entry usable without another human prompt. Nil defaults
	// to true; an explicit false makes every run ask again.
	Auto *bool `toml:"auto,omitempty"`
}

// AutoEnabled reports whether agents may use the site without a new approval.
func (s LoginSite) AutoEnabled() bool {
	return s.Auto == nil || *s.Auto
}

// LoginEnabled returns whether any site has been approved.
func (c Config) LoginEnabled() bool {
	return len(c.Login) > 0
}
