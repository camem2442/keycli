package login

// Status is the machine-readable result of one fill attempt. It never claims
// that a login succeeded: "filled" means the credential was typed and the form
// was submitted.
type Status string

const (
	// StatusFilled means the password (and OTP when present) was typed and the
	// form was submitted. Authentication itself is not verified.
	StatusFilled Status = "filled"
	// StatusNeedsApproval means the site is not in the human-approved list.
	StatusNeedsApproval Status = "needs_approval"
	// StatusNeedsUser means a human must finish (CAPTCHA, passkey, 2FA push).
	StatusNeedsUser Status = "needs_user"
	// StatusDenied means middleware policy refused the credential.
	StatusDenied Status = "denied"
	// StatusFailed means the browser automation failed before completing.
	StatusFailed Status = "failed"
)

// Needs-user reasons. They are stable strings so an agent can branch on them.
const (
	ReasonCaptcha        = "captcha"
	ReasonPasskey        = "passkey"
	ReasonNoPassword     = "no_password_field"
	ReasonNoUsername     = "no_username"
	ReasonOTPMissing     = "otp_missing"
	ReasonCrossFrame     = "cross_origin_frame"
	ReasonOriginChanged  = "origin_changed"
	ReasonOTPUnavailable = "otp_unavailable"
)

// Result is the only thing a caller prints. It carries no secret values.
type Result struct {
	Status Status `json:"status"`
	Site   string `json:"site,omitempty"`
	Reason string `json:"reason,omitempty"`
	Step   string `json:"step,omitempty"`
}

// NeedsUser reports whether the result requires a human.
func (r Result) NeedsUser() bool {
	return r.Status == StatusNeedsUser || r.Status == StatusNeedsApproval
}

// Site is the approved target passed to Run. It mirrors the config entry but
// is copied so the runner cannot mutate configuration.
type Site struct {
	Host       string
	Credential string
	OTP        string
	Origin     string
	Username   string
}

// OTPName returns the entry that holds the TOTP seed for this site.
func (s Site) OTPName() string {
	if s.OTP != "" {
		return s.OTP
	}
	return s.Credential + ".otp"
}

// Zero overwrites a secret byte slice after use. Go cannot guarantee the
// memory is not copied, but this removes the obvious long-lived buffer.
func Zero(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
