package passkey

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/site"
)

// NormalizeRP validates a relying party key.
//
// A passkey is scoped to a registrable domain (the RP ID), not to a URL or a
// subdomain, so the same rule as `kc login approve` applies.
func NormalizeRP(raw string) (string, error) {
	return site.NormalizeHost(raw)
}

// OriginFor returns the approved origin, defaulting to https on the RP host.
func OriginFor(host, origin string) string {
	if strings.TrimSpace(origin) != "" {
		return strings.TrimSpace(origin)
	}
	return "https://" + host
}

// SetApproval writes one approved relying party into cfg.
func SetApproval(cfg *config.Config, host, origin, userName string, auto *bool, allowHTTP bool) (config.PasskeySite, error) {
	origin = OriginFor(host, origin)
	if err := site.MatchOrigin(host, origin, allowHTTP); err != nil {
		return config.PasskeySite{}, fmt.Errorf("origin %q does not belong to %s: %w", origin, host, err)
	}
	if cfg.Passkey == nil {
		cfg.Passkey = make(map[string]config.PasskeySite)
	}
	entry := cfg.Passkey[host]
	entry.Origin = origin
	if strings.TrimSpace(userName) != "" {
		entry.UserName = strings.TrimSpace(userName)
	}
	entry.ApprovedAt = time.Now().UTC().Format(time.RFC3339)
	entry.Auto = auto
	cfg.Passkey[host] = entry
	return entry, nil
}

// Approval returns the approved relying party, if any.
func Approval(cfg config.Config, host string) (config.PasskeySite, bool) {
	site, ok := cfg.Passkey[host]
	return site, ok
}

// Revoke removes an approval from cfg.
func Revoke(cfg *config.Config, host string) bool {
	if _, ok := cfg.Passkey[host]; !ok {
		return false
	}
	delete(cfg.Passkey, host)
	return true
}

// CheckOrigin verifies that the browser's actual origin is the approved one.
// The caller must pass the URL read from the browser, never an agent argument.
func CheckOrigin(host string, approvedSite config.PasskeySite, browserOrigin string, allowHTTP bool) error {
	approved := approvedSite.Origin
	if approved == "" {
		approved = "https://" + host
	}
	if strings.TrimSpace(browserOrigin) == "" {
		return fmt.Errorf("browser did not report an origin")
	}
	if !strings.EqualFold(strings.TrimRight(browserOrigin, "/"), strings.TrimRight(approved, "/")) {
		return fmt.Errorf("browser origin %q is not the approved origin %q", browserOrigin, approved)
	}
	if err := site.MatchOrigin(host, approved, allowHTTP); err != nil {
		return err
	}
	return nil
}

// ErrNotApproved is returned when the relying party has no approval entry.
var ErrNotApproved = errors.New("passkey: relying party is not approved")

// ErrOriginMismatch is returned when the browser is on another origin.
var ErrOriginMismatch = errors.New("passkey: browser origin does not match the approval")

// ErrConsentRequired is returned when a per-run human confirmation is needed
// and no confirmation could be obtained (for example a non-interactive shell).
var ErrConsentRequired = errors.New("passkey: human consent is required")

// ErrConsentDeclined is returned when the person explicitly refused.
var ErrConsentDeclined = errors.New("passkey: human consent was declined")

// Consent asks the user to confirm one signature or registration.
type Consent func(host string) error

// Authorize is the gate every key read must pass.
//
// Approval is a guardrail, not proof of owner authority: the caller must also
// bind the browser-reported origin to the approval and, for auto=false, obtain
// a fresh human confirmation. No key is read when this returns an error.
func Authorize(cfg config.Config, host, browserOrigin string, allowHTTP bool, consent Consent) (config.PasskeySite, error) {
	site, ok := Approval(cfg, host)
	if !ok {
		return config.PasskeySite{}, ErrNotApproved
	}
	if err := CheckOrigin(host, site, browserOrigin, allowHTTP); err != nil {
		return config.PasskeySite{}, fmt.Errorf("%w: %v", ErrOriginMismatch, err)
	}
	if !site.AutoEnabled() {
		if consent == nil {
			return config.PasskeySite{}, ErrConsentRequired
		}
		if err := consent(host); err != nil {
			return config.PasskeySite{}, err
		}
	}
	return site, nil
}
