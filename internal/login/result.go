package login

// Status is the machine-readable result of one fill attempt. "ok" and
// "rejected" are post-submit verdicts; "filled" still means only that the
// credential was typed and the form was submitted.
type Status string

const (
	// StatusIdentifierEntered means only the identifier was entered. No submit.
	StatusIdentifierEntered Status = "identifier_entered"
	// StatusFilled means the password (and OTP when present) was typed and the
	// form was submitted, but no verdict could be confirmed.
	StatusFilled Status = "filled"
	// StatusOK means the page left the login form, changed URL and showed a
	// session marker (for example a sign-out control) on the approved origin.
	StatusOK Status = "ok"
	// StatusRejected means the page showed a visible authentication error.
	StatusRejected Status = "rejected"
	// StatusNeedsApproval means the site is not in the approved login allowlist.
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
	ReasonCaptcha    = "captcha"
	ReasonPasskey    = "passkey"
	ReasonNoPassword = "no_password_field"
	ReasonNoUsername = "no_username"
	ReasonOTPMissing = "otp_missing"
	// ReasonOTPLate means a code step appeared after the wait for it had
	// already ended, so the approved seed was never tried. It is not the same
	// as a missing seed.
	ReasonOTPLate = "otp_step_late"
	// ReasonOTPPathMissing means a configured method-picker step was not found,
	// so the code field never appeared. A human must pick the method.
	ReasonOTPPathMissing = "otp_path_missing"
	ReasonOriginChanged  = "origin_changed"
	ReasonOTPUnavailable = "otp_unavailable"
	// ReasonIframeCrossOrigin means the form may live in a cross-origin frame,
	// whose contents this version does not inspect.
	ReasonIframeCrossOrigin = "iframe_cross_origin"
	// ReasonLoginError means the page displayed an authentication error.
	ReasonLoginError = "login_error"
	// ReasonUnconfirmed means the form was submitted but the page showed no
	// usable verdict (no error, no session marker, or no URL change).
	ReasonUnconfirmed = "login_unconfirmed"
	// ReasonStillOnForm means the login form was still present when the
	// outcome window closed.
	ReasonStillOnForm = "still_on_form"
)

// Result is the only thing a caller prints. It carries no secret values.
type Result struct {
	Status  Status `json:"status"`
	Site    string `json:"site,omitempty"`
	Account string `json:"account,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Step    string `json:"step,omitempty"`
	// Target and Origin identify the tab this run was pointed at. A caller that
	// hands the page to a person records the handoff for this exact tab: an
	// origin alone cannot tell two tabs of one site apart, and a page that
	// moved within the origin would look identical.
	Target string `json:"target,omitempty"`
	Origin string `json:"origin,omitempty"`
}

// NeedsUser reports whether the result requires a human.
func (r Result) NeedsUser() bool {
	return r.Status == StatusNeedsUser || r.Status == StatusNeedsApproval
}

// Site is the approved target passed to Run. It mirrors the config entry but
// is copied so the runner cannot mutate configuration.
type Site struct {
	Host       string
	Account    string
	Credential string
	OTP        string
	Origin     string
	Username   string
	// OTPPath is a bounded, user-approved click sequence that reveals the
	// one-time-code field. It never runs before the password step.
	OTPPath []string
	// OTPAfter is the approved click sequence for a second-factor method
	// picker that appears after the password: the code field only exists once
	// the method is chosen.
	OTPAfter []string
	// SessionHosts are extra hosts where a read-only session observation may
	// read the page, for providers that move to another registrable domain.
	SessionHosts []string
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
