package passkey

// Status is the machine-readable result of one passkey operation.
type Status string

const (
	// StatusRegistered means a new credential was created and stored.
	StatusRegistered Status = "registered"
	// StatusAsserted means the page was signed in with a stored credential.
	StatusAsserted Status = "asserted"
	// StatusNeedsApproval means the relying party is not approved.
	StatusNeedsApproval Status = "needs_approval"
	// StatusNeedsUser means a human must finish the step.
	StatusNeedsUser Status = "needs_user"
	// StatusDenied means middleware policy refused the secret.
	StatusDenied Status = "denied"
	// StatusFailed means the automation failed before completing.
	StatusFailed Status = "failed"
)

// Stable reasons an agent can branch on.
const (
	ReasonNotApproved          = "not_approved"
	ReasonNoCredential         = "no_credential"
	ReasonRPMismatch           = "rp_mismatch"
	ReasonOriginMismatch       = "origin_mismatch"
	ReasonButtonNotFound       = "passkey_button_not_found"
	ReasonAttestationRequired  = "attestation_required"
	ReasonSignCountRegression  = "sign_count_regression"
	ReasonCDPUnavailable       = "cdp_unavailable"
	ReasonTimeout              = "timeout"
	ReasonUserVerificationFail = "user_verification_failed"
	ReasonSuspectCredential    = "suspect_credential"
	ReasonKeychainHelperAbsent = "keychain_helper_missing"
	ReasonKeyMismatch          = "key_mismatch"
	ReasonAmbiguousCredential  = "ambiguous_credential"
)

// Result is printed as a single status line or versioned JSON.
type Result struct {
	V          int    `json:"v"`
	Status     Status `json:"status"`
	Site       string `json:"site,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Credential string `json:"credential,omitempty"`
	UserName   string `json:"user_name,omitempty"`
}

// ExitCode maps a result to the CLI exit code shared with `kc login`.
func (r Result) ExitCode() int {
	switch r.Status {
	case StatusRegistered, StatusAsserted:
		return 0
	case StatusNeedsApproval, StatusNeedsUser:
		return 3
	case StatusDenied:
		return 5
	default:
		return 1
	}
}

// NeedsHuman reports whether the caller must hand the step to a person.
func (r Result) NeedsHuman() bool {
	return r.Status == StatusNeedsUser || r.Status == StatusNeedsApproval
}

// Prefix returns a short, non-secret identifier for output.
func Prefix(credentialID string) string {
	if len(credentialID) <= 8 {
		return credentialID
	}
	return credentialID[:8]
}
