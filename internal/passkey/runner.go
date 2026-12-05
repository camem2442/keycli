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
	// Origin is the origin the caller authorized. Every key read or write
	// re-reads location.origin and compares it with this value, so a page that
	// navigates between approval and key use cannot inherit the approval.
	Origin string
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

// verifyOrigin re-reads the live origin and requires the authorized one.
func (d Deps) verifyOrigin(ctx context.Context, client *cdp.Client) error {
	approved := strings.TrimRight(strings.TrimSpace(d.Origin), "/")
	if approved == "" {
		return fmt.Errorf("passkey: no authorized origin recorded")
	}
	current, err := BrowserOrigin(ctx, client)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimRight(current, "/"), approved) {
		return fmt.Errorf("%w: browser moved to %q", ErrOriginMismatch, current)
	}
	return nil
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
	defer removeAuthenticator(ctx, auth)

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
	// The origin may have changed while the page was creating the credential.
	if err := deps.verifyOrigin(ctx, client); err != nil {
		return authorizeFailure(res, err), err
	}
	if err := deps.Secrets.Set(ctx, name, []byte(EncodePrivateKey(key))); err != nil {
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
	if opt.UserName == "" && file.CountUsable(opt.Site) > 1 {
		// Picking one of several credentials silently would hide the choice
		// from both the agent and the user.
		return needsUser(res, ReasonAmbiguousCredential), nil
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
	// Refuse before the key is read if the page already left the origin the
	// approval was checked against.
	if err := deps.verifyOrigin(ctx, client); err != nil {
		return authorizeFailure(res, err), err
	}
	stored, err := deps.Secrets.Get(ctx, cred.Secret)
	if err != nil {
		return failed(res, "secret_unavailable"), err
	}
	key, err := DecodePrivateKey(string(stored))
	if err != nil {
		return failed(res, "private_key_invalid"), err
	}
	cose, err := publicKeyCOSE(key)
	if err != nil {
		return failed(res, "private_key_invalid"), err
	}
	if cred.PublicKeyCOSE == "" || cred.PublicKeyCOSE != cose {
		// The metadata points at a key that is not the one recorded for this
		// credential. Refuse before the browser sees the key.
		return failed(res, ReasonKeyMismatch), nil
	}
	auth, err := NewAuthenticator(ctx, client)
	if err != nil {
		return failed(res, ReasonCDPUnavailable), err
	}
	defer removeAuthenticator(ctx, auth)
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
	newCount, how, ok := waitForAssertion(ctx, auth, cred.CredentialID, cred.SignCount, beforeURL, client, deps)
	if !ok {
		return needsUser(res, ReasonTimeout), nil
	}
	if how == assertionRegressed {
		if _, err := markSuspect(deps.Home, cred.RPID, cred.CredentialID); err != nil {
			return failed(res, "metadata_write_failed"), err
		}
		return needsUser(res, ReasonSignCountRegression), nil
	}
	if how == assertionCounter {
		usedAt := deps.now().UTC().Format(time.RFC3339)
		if _, err := Update(deps.Home, func(f *File) error {
			advanceSignCount(f, cred.RPID, cred.CredentialID, newCount, usedAt)
			return nil
		}); err != nil {
			return failed(res, "metadata_write_failed"), err
		}
	}
	res.Status = StatusAsserted
	return res, nil
}

// advanceSignCount records one assertion counter without ever moving the
// stored value backwards.
//
// Two logins can observe counters 6 and 7 and finish in either order. The
// authenticator's counter is monotonic, so the store must be too: a later
// write that carries the smaller value must not undo the larger one. Without
// this, the next verification can look like a regression and a legitimate
// credential can be marked suspect.
func advanceSignCount(f *File, rpID, credentialID string, count int64, usedAt string) bool {
	for i := range f.Credentials {
		if f.Credentials[i].CredentialID != credentialID || f.Credentials[i].RPID != rpID {
			continue
		}
		if count > f.Credentials[i].SignCount {
			f.Credentials[i].SignCount = count
		}
		f.Credentials[i].LastUsedAt = usedAt
		return true
	}
	return false
}

func removeAuthenticator(ctx context.Context, auth *Authenticator) {
	// The operation context may already be canceled; cleanup still has to run
	// so a resident credential is not left in the tab.
	cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	_ = auth.Remove(cleanup)
}

func markSuspect(home, rpID, credentialID string) (File, error) {
	return Update(home, func(f *File) error {
		for i := range f.Credentials {
			if f.Credentials[i].CredentialID == credentialID && f.Credentials[i].RPID == rpID {
				f.Credentials[i].Suspect = true
			}
		}
		return nil
	})
}

func waitForNewCredential(ctx context.Context, auth *Authenticator, before []RemoteCredential, deps Deps) (RemoteCredential, bool) {
	seen := make(map[string]bool, len(before))
	for _, c := range before {
		seen[c.CredentialID] = true
	}
	deadline := deps.now().Add(deps.timeout())
	for deps.now().Before(deadline) {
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

type assertionKind string

const (
	assertionCounter   assertionKind = "counter"
	assertionURL       assertionKind = "url"
	assertionRegressed assertionKind = "regressed"
)

// waitForAssertion watches the credential the page is expected to use.
//
// A credential with a counter must show an increment: a page transition alone
// does not prove that a signature was produced. A credential without a counter
// (-1) reports 0 forever, so in that case the page transition is the only
// signal available.
func waitForAssertion(ctx context.Context, auth *Authenticator, credentialID string, stored int64, beforeURL string, client *cdp.Client, deps Deps) (int64, assertionKind, bool) {
	deadline := deps.now().Add(deps.timeout())
	for deps.now().Before(deadline) {
		var remote *RemoteCredential
		if creds, err := auth.Credentials(ctx); err == nil {
			for i := range creds {
				if creds[i].CredentialID == credentialID {
					remote = &creds[i]
					break
				}
			}
		}
		if remote != nil && stored >= 0 {
			if remote.SignCount > stored {
				return remote.SignCount, assertionCounter, true
			}
			if remote.SignCount < 0 || remote.SignCount < stored {
				// The counter shrank or disappeared. Treat the credential as
				// compromised until the user registers again.
				return remote.SignCount, assertionRegressed, true
			}
		}
		if current, err := client.EvalString(ctx, "location.href"); err == nil && current != beforeURL {
			if stored < 0 {
				return stored, assertionURL, true
			}
		}
		time.Sleep(deps.pollInterval())
	}
	return stored, "", false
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
	case errors.Is(err, ErrConsentDeclined):
		res.Status, res.Reason = StatusDenied, "consent_declined"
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
