// Package passkey keeps WebAuthn credentials that keycli can sign with.
//
// Metadata lives in ~/.kc/passkeys.json because the keychain backend does not
// store Kind/URL/Username. The private key itself is a normal secret: this
// package only records the secret name, never the key.
package passkey

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"
)

// AlgES256 is the COSE algorithm identifier for ECDSA P-256 with SHA-256.
const AlgES256 = -7

// Credential is one registered WebAuthn credential (metadata only).
type Credential struct {
	RPID          string `json:"rp_id"`
	CredentialID  string `json:"credential_id"`
	UserHandle    string `json:"user_handle,omitempty"`
	UserName      string `json:"user_name,omitempty"`
	Alg           int    `json:"alg"`
	PublicKeyCOSE string `json:"public_key_cose,omitempty"`
	// SignCount is the last seen signature counter. -1 means the authenticator
	// has no counter and will report 0 on every assertion.
	SignCount      int64  `json:"sign_count"`
	BackupEligible bool   `json:"backup_eligible,omitempty"`
	Secret         string `json:"secret"`
	CreatedAt      string `json:"created_at"`
	LastUsedAt     string `json:"last_used_at,omitempty"`
	// Suspect marks a credential whose signature counter went backwards.
	// It is never used again until the user re-registers.
	Suspect bool `json:"suspect,omitempty"`
}

// String keeps a credential out of logs even if it is printed by mistake.
// It carries no key material, but the IDs are still not useful in output.
func (Credential) String() string { return "passkey.Credential{redacted}" }

// GoString keeps a credential out of %#v output.
func (Credential) GoString() string { return "passkey.Credential{redacted}" }

// Validate checks the fields the rest of the package relies on.
func (c Credential) Validate() error {
	if c.RPID == "" {
		return errors.New("passkey: empty rp_id")
	}
	if c.CredentialID == "" {
		return errors.New("passkey: empty credential_id")
	}
	if _, err := decodeCredentialID(c.CredentialID); err != nil {
		return errors.New("passkey: credential_id is not base64")
	}
	if c.SignCount < -1 {
		return fmt.Errorf("passkey: invalid sign_count %d", c.SignCount)
	}
	if c.Alg != AlgES256 {
		return fmt.Errorf("passkey: unsupported alg %d", c.Alg)
	}
	if c.Secret == "" {
		return errors.New("passkey: empty secret name")
	}
	if c.PublicKeyCOSE == "" {
		// Without the recorded public key the login path cannot prove that the
		// secret still belongs to this credential.
		return errors.New("passkey: empty public_key_cose")
	}
	if _, err := base64.RawURLEncoding.DecodeString(c.PublicKeyCOSE); err != nil {
		return errors.New("passkey: public_key_cose is not base64url")
	}
	want, err := SecretName(c.RPID, c.CredentialID)
	if err != nil {
		return err
	}
	if c.Secret != want {
		// A metadata file that points at another credential or an unrelated
		// secret must never be consumed. See the 2026-12-05 review: a readable
		// file alone does not prove the reference belongs to this RP.
		return fmt.Errorf("passkey: secret %q does not belong to this credential (want %q)", c.Secret, want)
	}
	return nil
}

// SecretName derives the keycli secret name for one credential.
//
// The readable prefix is sanitized to [a-z0-9-], which is lossy (a.b and a-b
// both become a-b), so the full RP ID and the credential ID contribute their
// own hashes. Two different relying parties can never share a secret name.
func SecretName(rpID, credentialID string) (string, error) {
	raw, err := decodeCredentialID(credentialID)
	if err != nil {
		raw = []byte(credentialID)
	}
	return secretNameFromBytes(rpID, raw)
}

func secretNameFromBytes(rpID string, raw []byte) (string, error) {
	rp := sanitizeRP(rpID)
	if rp == "" {
		return "", errors.New("passkey: rp_id has no usable characters")
	}
	rpSum := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(rpID))))
	credSum := sha256.Sum256(raw)
	return fmt.Sprintf("passkey-%s-%s-%s", rp, hex.EncodeToString(rpSum[:4]), hex.EncodeToString(credSum[:4])), nil
}

func sanitizeRP(rpID string) string {
	lower := strings.ToLower(strings.TrimSpace(rpID))
	var b strings.Builder
	lastDash := false
	for _, r := range lower {
		ok := r >= 'a' && r <= 'z' || r >= '0' && r <= '9'
		if ok {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// decodeCredentialID accepts the encodings Chrome and other tools use:
// standard or URL-safe Base64, padded or not.
func decodeCredentialID(value string) ([]byte, error) {
	if value == "" {
		return nil, errors.New("passkey: empty credential id")
	}
	if strings.ContainsAny(value, " \t\r\n") {
		// Whitespace is not a spelling difference; normalising it would let two
		// different strings claim the same credential.
		return nil, errors.New("passkey: credential id contains whitespace")
	}
	for _, enc := range []*base64.Encoding{
		base64.RawURLEncoding.Strict(), base64.URLEncoding.Strict(),
		base64.StdEncoding.Strict(), base64.RawStdEncoding.Strict(),
	} {
		if raw, err := enc.DecodeString(value); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	return nil, errors.New("passkey: credential id is not base64")
}

// canonicalCredentialID returns the unpadded URL-safe form used in metadata
// and state keys, regardless of how the browser spelled the id.
func canonicalCredentialID(value string) (string, error) {
	raw, err := decodeCredentialID(value)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// encodeCredentialIDForBrowser returns the standard padded Base64 that Chrome's
// CDP WebAuthn domain expects when a credential is added.
func encodeCredentialIDForBrowser(value string) (string, error) {
	raw, err := decodeCredentialID(value)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(raw), nil
}

// NewCredential fills the fields that every registration shares.
func NewCredential(rpID, credentialID, userHandle, userName, publicKeyCOSE, secret string, now time.Time) Credential {
	return Credential{
		RPID:          rpID,
		CredentialID:  credentialID,
		UserHandle:    userHandle,
		UserName:      userName,
		Alg:           AlgES256,
		PublicKeyCOSE: publicKeyCOSE,
		Secret:        secret,
		CreatedAt:     now.UTC().Format(time.RFC3339),
	}
}
