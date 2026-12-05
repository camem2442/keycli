package passkey

import (
	"fmt"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/login"
)

// NormalizeRP validates a relying party key.
//
// A passkey is scoped to a registrable domain (the RP ID), not to a URL or a
// subdomain, so the same rule as `kc login approve` applies.
func NormalizeRP(raw string) (string, error) {
	return login.NormalizeHost(raw)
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
	if err := login.MatchOrigin(host, origin, allowHTTP); err != nil {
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
func CheckOrigin(host string, site config.PasskeySite, browserOrigin string, allowHTTP bool) error {
	approved := site.Origin
	if approved == "" {
		approved = "https://" + host
	}
	if strings.TrimSpace(browserOrigin) == "" {
		return fmt.Errorf("browser did not report an origin")
	}
	if !strings.EqualFold(strings.TrimRight(browserOrigin, "/"), strings.TrimRight(approved, "/")) {
		return fmt.Errorf("browser origin %q is not the approved origin %q", browserOrigin, approved)
	}
	if err := login.MatchOrigin(host, approved, allowHTTP); err != nil {
		return err
	}
	return nil
}
