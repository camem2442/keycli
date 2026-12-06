package login

import (
	"fmt"
	"strings"
)

// approvalSeparator joins a host and an account label in the config key. A key
// without the separator is the single-account approval that existed before
// multi-account support.
const approvalSeparator = "#"

// ValidAccount reports whether label can name a second account on one site.
// The label is local to keycli: it is never sent to the site.
func ValidAccount(label string) error {
	if label == "" {
		return fmt.Errorf("account label is empty")
	}
	if len(label) > 40 {
		return fmt.Errorf("account label is longer than 40 characters")
	}
	if strings.Contains(label, approvalSeparator) {
		return fmt.Errorf("account label contains %q", approvalSeparator)
	}
	for _, r := range label {
		switch {
		case r >= 'a' && r <= 'z':
		case r >= 'A' && r <= 'Z':
		case r >= '0' && r <= '9':
		case r == '.', r == '_', r == '-', r == '@', r == '+':
		default:
			return fmt.Errorf("account label has an unsupported character")
		}
	}
	return nil
}

// ApprovalKey returns the config key for one site and optional account label.
func ApprovalKey(host, account string) string {
	if account == "" {
		return host
	}
	return host + approvalSeparator + account
}

// SplitApprovalKey returns the host and account label for a config key.
func SplitApprovalKey(key string) (host, account string) {
	if i := strings.Index(key, approvalSeparator); i >= 0 {
		return key[:i], key[i+1:]
	}
	return key, ""
}
