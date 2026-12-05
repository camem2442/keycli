package login

import (
	"fmt"
	"net"
	"net/url"
	"strings"

	"golang.org/x/net/publicsuffix"
)

// NormalizeHost validates a site key for the login allowlist.
//
// A site key is a registrable domain (eTLD+1), not a URL, subdomain or IP.
// Approving the registrable domain lets subdomains such as www.example.com
// match without approving unrelated lookalikes. IDN/punycode hosts are
// rejected: a human cannot compare them reliably in a terminal.
func NormalizeHost(raw string) (string, error) {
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
	etld, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil {
		return "", fmt.Errorf("site host %q is not a registrable domain: %v", raw, err)
	}
	if etld != host {
		return "", fmt.Errorf("site host %q is not a registrable domain; approve %q instead", raw, etld)
	}
	return host, nil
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
