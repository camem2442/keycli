package site

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// NormalizeHostName validates one hostname and returns it lowercased. Unlike
// NormalizeHost it accepts a subdomain: a provider may serve the signed-in
// session from a different host (Google moves to myaccount.google.com after
// sign-in), and the approval may name that host explicitly.
func NormalizeHostName(raw string) (string, error) {
	host := strings.ToLower(strings.TrimSpace(raw))
	host = strings.TrimSuffix(host, ".")
	if host == "" {
		return "", fmt.Errorf("site host is empty")
	}
	if len(host) > 253 {
		return "", fmt.Errorf("site host is too long")
	}
	if strings.ContainsAny(host, "/:@?#[] \t\r\n") {
		return "", fmt.Errorf("site host %q must be a bare host, not a URL", raw)
	}
	for _, r := range host {
		if r <= 0x20 || r >= 0x7f {
			return "", fmt.Errorf("site host %q must be ASCII", raw)
		}
	}
	if strings.Contains(host, "xn--") {
		return "", fmt.Errorf("site host %q is punycode; approve the ASCII domain instead", raw)
	}
	if net.ParseIP(host) != nil {
		return "", fmt.Errorf("site host %q must be a domain, not an IP", raw)
	}
	for _, label := range strings.Split(host, ".") {
		if err := validLabel(label); err != nil {
			return "", fmt.Errorf("site host %q: %v", raw, err)
		}
	}
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return host, nil
	}
	if !strings.Contains(host, ".") {
		return "", fmt.Errorf("site host %q is not a registrable domain", raw)
	}
	return host, nil
}

// NormalizeHost validates a site key for the login allowlist.
//
// A site key is a registrable domain (eTLD+1), not a URL, subdomain or IP.
// Approving the registrable domain lets subdomains such as www.example.com
// match without approving unrelated lookalikes. IDN/punycode hosts are
// rejected: a human cannot compare them reliably in a terminal.
func NormalizeHost(raw string) (string, error) {
	host, err := NormalizeHostName(raw)
	if err != nil {
		return "", err
	}
	if isLocalhost(host) {
		return host, nil
	}
	etld, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return "", fmt.Errorf("site host %q is not a registrable domain: %v", raw, err)
	}
	if etld != host {
		return "", fmt.Errorf("site host %q is not a registrable domain; approve %q instead", raw, etld)
	}
	return host, nil
}

// SameRegistrableDomain reports whether two hosts share an eTLD+1. localhost
// only matches itself.
func SameRegistrableDomain(a, b string) bool {
	a = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(a), "."))
	b = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(b), "."))
	if a == "" || b == "" {
		return false
	}
	if isLocalhost(a) || isLocalhost(b) {
		return a == b
	}
	return sameRegistrableDomain(a, b) || a == b
}

// MatchOrigin verifies that the browser's actual origin belongs to an approved
// site. The caller must pass the URL read from the browser, never a URL the
// agent supplied.
func MatchOrigin(siteHost, origin string, allowHTTP bool) error {
	u, err := url.Parse(origin)
	if err != nil {
		return fmt.Errorf("browser URL is not valid")
	}
	if u.User != nil {
		return fmt.Errorf("browser URL contains userinfo")
	}
	if u.Scheme != "https" && !(allowHTTP && u.Scheme == "http" && isLocalhost(siteHost)) {
		return fmt.Errorf("browser URL is not https")
	}
	host := strings.ToLower(u.Hostname())
	if host == "" {
		return fmt.Errorf("browser URL has no host")
	}
	if strings.Contains(host, "xn--") {
		return fmt.Errorf("browser host is punycode")
	}
	if host != siteHost && !sameRegistrableDomain(host, siteHost) {
		return fmt.Errorf("browser host %q is not the approved site %q", host, siteHost)
	}
	if port := u.Port(); port != "" {
		if u.Scheme == "https" && port != "443" {
			return fmt.Errorf("browser URL uses a non-standard port")
		}
		if u.Scheme == "http" && !allowHTTP {
			return fmt.Errorf("browser URL uses http")
		}
	}
	return nil
}

// MatchSessionOrigin verifies an origin that only a read-only session
// observation may use. It accepts the exact approved origin, any host in the
// approved registrable domain (a provider often moves the signed-in page to a
// sibling host, such as myaccount.google.com), or a host the human listed
// explicitly for cross-domain single sign-on. It never permits typing.
func MatchSessionOrigin(siteHost, approved string, extra []string, actual string, allowHTTP bool) (string, error) {
	if approved != "" && MatchApprovedOrigin(siteHost, approved, actual) == nil {
		return "", nil
	}
	if MatchOrigin(siteHost, actual, allowHTTP) == nil {
		return originHostOf(actual), nil
	}
	if u, err := NormalizeOrigin(actual); err == nil {
		parsed, perr := url.Parse(u)
		if perr == nil {
			host := strings.ToLower(parsed.Hostname())
			for _, allowed := range extra {
				if host != strings.ToLower(strings.TrimSpace(allowed)) {
					continue
				}
				if parsed.Scheme != "https" && !(allowHTTP && parsed.Scheme == "http" && isLocalhost(siteHost)) {
					return "", fmt.Errorf("browser URL is not https")
				}
				return host, nil
			}
		}
	}
	if approved != "" {
		return "", MatchApprovedOrigin(siteHost, approved, actual)
	}
	return "", MatchOrigin(siteHost, actual, allowHTTP)
}

func originHostOf(origin string) string {
	u, err := url.Parse(origin)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Hostname())
}

func isLocalhost(host string) bool {
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

func sameRegistrableDomain(host, siteHost string) bool {
	if isLocalhost(siteHost) {
		return host == siteHost
	}
	etld, err := publicsuffix.EffectiveTLDPlusOne(host)
	return err == nil && etld == siteHost
}

func validLabel(label string) error {
	if label == "" || len(label) > 63 {
		return fmt.Errorf("invalid host label")
	}
	if label[0] == '-' || label[len(label)-1] == '-' {
		return fmt.Errorf("host label starts or ends with a hyphen")
	}
	for i := 0; i < len(label); i++ {
		c := label[i]
		if (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' {
			continue
		}
		return fmt.Errorf("host label contains an invalid character")
	}
	return nil
}

// NormalizeOrigin returns scheme://host[:port], lowercased and without a
// default port. It rejects anything that is not a bare web origin.
func NormalizeOrigin(raw string) (string, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("origin is not a valid URL")
	}
	if u.User != nil || u.Host == "" {
		return "", fmt.Errorf("origin must not contain userinfo and must have a host")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return "", fmt.Errorf("origin scheme must be http or https")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if (scheme == "https" && port == "443") || (scheme == "http" && port == "80") {
		port = ""
	}
	if port != "" {
		return scheme + "://" + host + ":" + port, nil
	}
	return scheme + "://" + host, nil
}

// MatchApprovedOrigin verifies both that the approved origin belongs to the
// approved site and that the browser is on that exact origin. The registrable
// domain alone is not the approval: approving github.com must not let the fill
// run on gist.github.com or on an unexpected port.
func MatchApprovedOrigin(siteHost, approved, actual string) error {
	if err := MatchOrigin(siteHost, approved, true); err != nil {
		return fmt.Errorf("approved origin is invalid: %w", err)
	}
	want, err := NormalizeOrigin(approved)
	if err != nil {
		return fmt.Errorf("approved origin is invalid: %w", err)
	}
	got, err := NormalizeOrigin(actual)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("browser origin %q is not the approved origin %q", got, want)
	}
	return nil
}
