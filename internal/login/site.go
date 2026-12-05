package login

import "github.com/camem2442/keycli/internal/site"

// The registrable-domain and exact-origin rules are shared by the login broker
// and the passkey broker. They live in internal/site so passkey does not have
// to depend on the whole login package; these wrappers keep the existing login
// API and tests stable.

// NormalizeHost validates a site key (a registrable domain, not a URL).
func NormalizeHost(raw string) (string, error) {
	return site.NormalizeHost(raw)
}

// MatchOrigin verifies that a browser origin belongs to an approved site.
func MatchOrigin(siteHost, origin string, allowHTTP bool) error {
	return site.MatchOrigin(siteHost, origin, allowHTTP)
}

// NormalizeOrigin returns scheme://host[:port] without a default port.
func NormalizeOrigin(raw string) (string, error) {
	return site.NormalizeOrigin(raw)
}

// MatchApprovedOrigin requires the browser to be on the exact approved origin.
func MatchApprovedOrigin(siteHost, approved, actual string) error {
	return site.MatchApprovedOrigin(siteHost, approved, actual)
}
