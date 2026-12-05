package passkey

import (
	"context"
	"encoding/base64"
	"fmt"
	"strings"

	"github.com/camem2442/keycli/internal/cdp"
)

// RemoteCredential is one credential as the virtual authenticator reports it.
//
// The private key is a secret. Callers must store it through the secret
// backend and must never print it.
type RemoteCredential struct {
	CredentialID string `json:"credentialId"`
	RPID         string `json:"rpId"`
	PrivateKey   string `json:"privateKey"`
	UserHandle   string `json:"userHandle"`
	// SignCount is the browser-reported counter. -1 means the credential has
	// no counter, in which case every assertion reports 0.
	SignCount int64  `json:"signCount"`
	UserName  string `json:"userName,omitempty"`
	Resident  bool   `json:"isResidentCredential"`
}

// String keeps the private key out of logs even if a credential is printed.
func (RemoteCredential) String() string { return "passkey.RemoteCredential{redacted}" }

// GoString keeps the private key out of %#v output.
func (RemoteCredential) GoString() string { return "passkey.RemoteCredential{redacted}" }

// Authenticator drives one CDP virtual authenticator for a page target.
type Authenticator struct {
	client *cdp.Client
	id     string
}

// NewAuthenticator enables WebAuthn on the page and adds a ctap2 authenticator.
//
// Automatic presence simulation is always on: the compensating control is the
// relying-party approval gate, not a human touch on every signature.
func NewAuthenticator(ctx context.Context, client *cdp.Client) (*Authenticator, error) {
	if err := client.Call(ctx, "WebAuthn.enable", nil, nil); err != nil {
		return nil, fmt.Errorf("passkey: enable WebAuthn: %w", err)
	}
	var out struct {
		AuthenticatorID string `json:"authenticatorId"`
	}
	options := map[string]any{
		"protocol":                    "ctap2",
		"transport":                   "internal",
		"hasResidentKey":              true,
		"hasUserVerification":         true,
		"isUserVerified":              true,
		"automaticPresenceSimulation": true,
	}
	if err := client.Call(ctx, "WebAuthn.addVirtualAuthenticator", map[string]any{"options": options}, &out); err != nil {
		return nil, fmt.Errorf("passkey: add virtual authenticator: %w", err)
	}
	if out.AuthenticatorID == "" {
		return nil, fmt.Errorf("passkey: browser returned no authenticator id")
	}
	return &Authenticator{client: client, id: out.AuthenticatorID}, nil
}

// ID returns the browser-side authenticator identifier.
func (a *Authenticator) ID() string { return a.id }

// Credentials lists the credentials currently loaded in the authenticator.
func (a *Authenticator) Credentials(ctx context.Context) ([]RemoteCredential, error) {
	var out struct {
		Credentials []RemoteCredential `json:"credentials"`
	}
	if err := a.client.Call(ctx, "WebAuthn.getCredentials", map[string]any{"authenticatorId": a.id}, &out); err != nil {
		return nil, fmt.Errorf("passkey: read credentials: %w", err)
	}
	// Chrome returns standard Base64; keep one canonical spelling in memory so
	// dedupe, metadata and state keys agree.
	for i := range out.Credentials {
		if id, err := canonicalCredentialID(out.Credentials[i].CredentialID); err == nil {
			out.Credentials[i].CredentialID = id
		}
	}
	return out.Credentials, nil
}

// AddCredential injects a stored credential so the page can assert with it.
func (a *Authenticator) AddCredential(ctx context.Context, cred RemoteCredential) error {
	if cred.CredentialID == "" || cred.RPID == "" || cred.PrivateKey == "" {
		return fmt.Errorf("passkey: incomplete credential")
	}
	credentialID, err := encodeCredentialIDForBrowser(cred.CredentialID)
	if err != nil {
		return fmt.Errorf("passkey: credential id is not base64")
	}
	payload := map[string]any{
		"credentialId":         credentialID,
		"rpId":                 cred.RPID,
		"privateKey":           cred.PrivateKey,
		"userHandle":           cred.UserHandle,
		"signCount":            cred.SignCount,
		"isResidentCredential": true,
	}
	if cred.UserName != "" {
		payload["userName"] = cred.UserName
	}
	if err := a.client.Call(ctx, "WebAuthn.addCredential", map[string]any{
		"authenticatorId": a.id,
		"credential":      payload,
	}, nil); err != nil {
		return fmt.Errorf("passkey: add credential: %w", err)
	}
	return nil
}

// Remove drops the authenticator from the page.
func (a *Authenticator) Remove(ctx context.Context) error {
	if a.id == "" {
		return nil
	}
	err := a.client.Call(ctx, "WebAuthn.removeVirtualAuthenticator", map[string]any{"authenticatorId": a.id}, nil)
	a.id = ""
	if err != nil {
		return fmt.Errorf("passkey: remove virtual authenticator: %w", err)
	}
	return nil
}

// DecodePrivateKey decodes the base64 PKCS#8 key the authenticator returns.
func DecodePrivateKey(encoded string) ([]byte, error) {
	raw, err := base64.StdEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, fmt.Errorf("passkey: private key is not base64")
	}
	return raw, nil
}

// EncodePrivateKey is the stored form of a PKCS#8 key.
//
// The file backend keeps secrets as JSON strings, so writing DER directly
// would replace invalid UTF-8 bytes with U+FFFD and corrupt the key. Base64
// keeps every backend text-safe; any backend may round-trip it.
func EncodePrivateKey(key []byte) string {
	return base64.StdEncoding.EncodeToString(key)
}
