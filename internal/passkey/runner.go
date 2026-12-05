package passkey

import (
	"context"
	"crypto/ecdsa"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/cdp"
)

// Secrets is the subset of the keycli resolver the broker needs.
type Secrets interface {
	Get(ctx context.Context, name string) ([]byte, error)
	Set(ctx context.Context, name string, value []byte) error
}

// Deps wires one registration or assertion.
type Deps struct {
	Home    string
	Secrets Secrets
	// Authorize must succeed before any secret is read or written. A nil
	// Authorize fails closed: approval and browser origin are the gate, not a
	// hint. See the 2026-12-05 review on approval not being owner authority.
	Authorize func() error
	Poll      time.Duration
	Timeout   time.Duration
	Now       func() time.Time
}

func (d Deps) gate() error {
	if d.Authorize == nil {
		return errors.New("passkey: no authorization gate")
	}
	return d.Authorize()
}

func (d Deps) pollInterval() time.Duration {
	if d.Poll > 0 {
		return d.Poll
	}
	return 250 * time.Millisecond
}

func (d Deps) timeout() time.Duration {
	if d.Timeout > 0 {
		return d.Timeout
	}
	return 10 * time.Second
}

func (d Deps) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

// BrowserOrigin reads the origin from the page the browser is showing.
func BrowserOrigin(ctx context.Context, client *cdp.Client) (string, error) {
	origin, err := client.EvalString(ctx, "location.origin")
	if err != nil {
		return "", err
	}
	if strings.TrimSpace(origin) == "" || origin == "null" {
		return "", fmt.Errorf("passkey: browser reported no origin")
	}
	return origin, nil
}

// Options are the per-run inputs for Register and Login.
type Options struct {
	Site     string
	UserName string
}

// Register creates a passkey on the current page and stores it.
//
// The page must already be at the site's "create a passkey" step; the command
// clicks the control that looks like a passkey action.
func Register(ctx context.Context, client *cdp.Client, opt Options, deps Deps) (Result, error) {
	res := Result{V: 1, Site: opt.Site, UserName: opt.UserName}
	if err := deps.gate(); err != nil {
		return authorizeFailure(res, err), err
	}
	auth, err := NewAuthenticator(ctx, client)
	if err != nil {
		return failed(res, ReasonCDPUnavailable), err
	}
	defer func() { _ = auth.Remove(ctx) }()

	before, err := auth.Credentials(ctx)
	if err != nil {
		return failed(res, ReasonCDPUnavailable), err
	}
	if ok, err := clickPasskeyControl(ctx, client); err != nil {
		return failed(res, ReasonCDPUnavailable), err
	} else if !ok {
		return needsUser(res, ReasonButtonNotFound), nil
	}
	remote, ok := waitForNewCredential(ctx, auth, before, deps)
	if !ok {
		return needsUser(res, ReasonTimeout), nil
	}
	if !strings.EqualFold(remote.RPID, opt.Site) {
		// The page asked for a credential on another relying party. Never store
		// a key under an approval that does not own it.
		return failed(res, ReasonRPMismatch), nil
	}
	key, err := DecodePrivateKey(remote.PrivateKey)
	if err != nil {
		return failed(res, "private_key_invalid"), err
	}
	name, err := SecretName(opt.Site, remote.CredentialID)
	if err != nil {
		return failed(res, "credential_invalid"), err
	}
	cose, err := publicKeyCOSE(key)
	if err != nil {
		return failed(res, "private_key_invalid"), err
	}
	if err := deps.Secrets.Set(ctx, name, key); err != nil {
		return failed(res, "secret_store_failed"), err
	}
	cred := NewCredential(opt.Site, remote.CredentialID, remote.UserHandle, firstNonEmpty(remote.UserName, opt.UserName), cose, name, deps.now())
	cred.SignCount = remote.SignCount
	if _, err := Update(deps.Home, func(f *File) error {
		f.Upsert(cred)
		return nil
	}); err != nil {
		return failed(res, "metadata_write_failed"), err
	}
	res.Status = StatusRegistered
	res.Credential = Prefix(remote.CredentialID)
	return res, nil
}

// Login injects the stored credential and signs in on the current page.
func Login(ctx context.Context, client *cdp.Client, opt Options, deps Deps) (Result, error) {
	res := Result{V: 1, Site: opt.Site, UserName: opt.UserName}
	if err := deps.gate(); err != nil {
		return authorizeFailure(res, err), err
	}
	file, err := Load(deps.Home)
	if err != nil {
		return failed(res, "metadata_read_failed"), err
	}
	cred, ok := file.Find(opt.Site, opt.UserName)
	if !ok {
		return needsUser(res, ReasonNoCredential), nil
	}
	res.Credential = Prefix(cred.CredentialID)
	res.UserName = cred.UserName
	if cred.Suspect {
		return needsUser(res, ReasonSuspectCredential), nil
	}
	key, err := deps.Secrets.Get(ctx, cred.Secret)
	if err != nil {
		return failed(res, "secret_unavailable"), err
	}
	cose, err := publicKeyCOSE(key)
	if err != nil {
		return failed(res, "private_key_invalid"), err
	}
	if cred.PublicKeyCOSE != "" && cred.PublicKeyCOSE != cose {
		// The metadata points at a key that is not the one recorded for this
		// credential. Refuse before the browser sees the key.
		return failed(res, ReasonKeyMismatch), nil
	}
	auth, err := NewAuthenticator(ctx, client)
	if err != nil {
		return failed(res, ReasonCDPUnavailable), err
	}
	defer func() { _ = auth.Remove(ctx) }()
	if err := auth.AddCredential(ctx, RemoteCredential{
		CredentialID: cred.CredentialID,
		RPID:         cred.RPID,
		PrivateKey:   base64.StdEncoding.EncodeToString(key),
		UserHandle:   cred.UserHandle,
		SignCount:    cred.SignCount,
		UserName:     cred.UserName,
	}); err != nil {
		return failed(res, ReasonCDPUnavailable), err
	}
	beforeURL, _ := client.EvalString(ctx, "location.href")
	if ok, err := clickPasskeyControl(ctx, client); err != nil {
		return failed(res, ReasonCDPUnavailable), err
	} else if !ok {
		return needsUser(res, ReasonButtonNotFound), nil
	}
	newCount, ok := waitForAssertion(ctx, auth, cred.SignCount, beforeURL, client, deps)
	if !ok {
		return needsUser(res, ReasonTimeout), nil
	}
	_, _ = Update(deps.Home, func(f *File) error {
		for i := range f.Credentials {
			if f.Credentials[i].CredentialID == cred.CredentialID {
				f.Credentials[i].SignCount = newCount
				f.Credentials[i].LastUsedAt = deps.now().UTC().Format(time.RFC3339)
			}
		}
		return nil
	})
	res.Status = StatusAsserted
	return res, nil
}

func waitForNewCredential(ctx context.Context, auth *Authenticator, before []RemoteCredential, deps Deps) (RemoteCredential, bool) {
	seen := make(map[string]bool, len(before))
	for _, c := range before {
		seen[c.CredentialID] = true
	}
	deadline := time.Now().Add(deps.timeout())
	for time.Now().Before(deadline) {
		if creds, err := auth.Credentials(ctx); err == nil {
			for _, c := range creds {
				if !seen[c.CredentialID] {
					return c, true
				}
			}
		}
		time.Sleep(deps.pollInterval())
	}
	return RemoteCredential{}, false
}

func waitForAssertion(ctx context.Context, auth *Authenticator, stored int64, beforeURL string, client *cdp.Client, deps Deps) (int64, bool) {
	// A counter of -1 means the authenticator reports 0 on every assertion, so
	// only the page transition can show that the signature was accepted.
	baseline := stored
	if baseline < 0 {
		baseline = 0
	}
	deadline := time.Now().Add(deps.timeout())
	for time.Now().Before(deadline) {
		count := baseline
		if creds, err := auth.Credentials(ctx); err == nil {
			for _, c := range creds {
				if c.SignCount > count {
					count = c.SignCount
				}
			}
		}
		if stored >= 0 && count > stored {
			return count, true
		}
		if current, err := client.EvalString(ctx, "location.href"); err == nil && current != beforeURL {
			if stored < 0 {
				return stored, true
			}
			return count, true
		}
		time.Sleep(deps.pollInterval())
	}
	return stored, false
}

func clickPasskeyControl(ctx context.Context, client *cdp.Client) (bool, error) {
	return client.EvalBool(ctx, `(() => {
		const pattern = /passkey|security key|fingerprint|face id|지문|패스키/i;
		const nodes = Array.from(document.querySelectorAll('button,a,[role=button],input[type=submit]'));
		const el = nodes.find((n) => {
			const label = (n.innerText || '') + ' ' + (n.getAttribute('aria-label') || '');
			return pattern.test(label) && !n.disabled && n.offsetParent !== null;
		});
		if (!el) return false;
		el.click();
		return true;
	})()`)
}

func authorizeFailure(res Result, err error) Result {
	switch {
	case errors.Is(err, ErrNotApproved):
		res.Status, res.Reason = StatusNeedsApproval, ReasonNotApproved
	case errors.Is(err, ErrOriginMismatch):
		res.Status, res.Reason = StatusDenied, ReasonOriginMismatch
	case errors.Is(err, ErrConsentRequired):
		res.Status, res.Reason = StatusNeedsUser, "consent_required"
	default:
		res.Status, res.Reason = StatusDenied, "authorization_failed"
	}
	return res
}

func needsUser(res Result, reason string) Result {
	res.Status, res.Reason = StatusNeedsUser, reason
	return res
}

func failed(res Result, reason string) Result {
	res.Status, res.Reason = StatusFailed, reason
	return res
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// publicKeyCOSE derives the COSE_Key from a PKCS#8 EC private key.
func publicKeyCOSE(key []byte) (string, error) {
	parsed, err := x509.ParsePKCS8PrivateKey(key)
	if err != nil {
		return "", err
	}
	ec, ok := parsed.(*ecdsa.PrivateKey)
	if !ok || ec.Curve == nil || ec.X == nil || ec.Y == nil {
		return "", errors.New("not an EC private key")
	}
	if ec.Curve.Params().BitSize != 256 {
		return "", errors.New("not a P-256 key")
	}
	x := ec.X.FillBytes(make([]byte, 32))
	y := ec.Y.FillBytes(make([]byte, 32))
	// CBOR map(5): {1:2, 3:-7, -1:1, -2:x, -3:y}
	cose := []byte{0xa5, 0x01, 0x02, 0x03, 0x26, 0x20, 0x01, 0x21, 0x58, 0x20}
	cose = append(cose, x...)
	cose = append(cose, 0x22, 0x58, 0x20)
	cose = append(cose, y...)
	return base64.RawURLEncoding.EncodeToString(cose), nil
}
