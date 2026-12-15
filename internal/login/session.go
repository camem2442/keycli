package login

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	cdpclient "github.com/camem2442/keycli/internal/cdp"
)

// Session states reported by Observe. They describe what the approved page
// shows now, not a provider's own session model.
type SessionState string

const (
	// SessionSignedIn means no visible login form and a session marker such as
	// a sign-out control was found.
	SessionSignedIn SessionState = "signed_in"
	// SessionSignedOut means a visible password field is on the page.
	SessionSignedOut SessionState = "signed_out"
	// SessionMFAPrompt means the page asks for a code instead of a password.
	SessionMFAPrompt SessionState = "mfa_prompt"
	// SessionCaptcha means the page shows a CAPTCHA.
	SessionCaptcha SessionState = "captcha"
	// SessionNeedsApproval means the site is not in the login allowlist.
	SessionNeedsApproval SessionState = "needs_approval"
	// SessionUnknown means the page was unreadable or showed neither a form
	// nor a session marker.
	SessionUnknown SessionState = "unknown"
)

// Session is the result of one read-only observation. It carries no values.
type Session struct {
	State   SessionState `json:"status"`
	Site    string       `json:"site,omitempty"`
	Account string       `json:"account,omitempty"`
	// Reason names why a state could not be read (page_not_ready,
	// target_detached, origin_mismatch). It is empty for a real observation.
	Reason string `json:"reason,omitempty"`
	// ObservedHost names the host the state was read from when it is not the
	// approved origin (Google signs in on accounts.google.com and lands on
	// myaccount.google.com). Empty means the approved origin itself.
	ObservedHost string `json:"observed_host,omitempty"`
}

// Observe reads the approved page without touching the credential store. It
// verifies the same exact origin rule as Run before inspecting the page.
func Observe(ctx context.Context, opt Options) (Session, error) {
	if opt.PageWait <= 0 {
		opt.PageWait = 10 * time.Second
	}
	if opt.FieldWait <= 0 {
		opt.FieldWait = 2 * time.Second
	}
	res := Session{Site: opt.Site.Host, Account: opt.Site.Account}
	if _, err := NormalizeHost(opt.Site.Host); err != nil {
		return res, err
	}
	unreadable := func(err error) (Session, error) {
		res.State, res.Reason = SessionUnknown, "page_not_ready"
		if errors.Is(err, cdpclient.ErrTargetClosed) {
			res.Reason = "target_detached"
		}
		return res, err
	}
	client, err := dialCDP(ctx, opt.CDPURL)
	if err != nil {
		return unreadable(err)
	}
	defer client.Close()

	origin, err := waitForDocument(ctx, client, opt.PageWait)
	if err != nil {
		return unreadable(err)
	}
	observed, err := MatchSessionOrigin(opt.Site.Host, opt.Site.Origin, opt.Site.SessionHosts, origin, opt.AllowHTTP)
	if err != nil {
		res.State, res.Reason = SessionUnknown, "origin_mismatch"
		return res, err
	}
	res.ObservedHost = observed
	fields, err := detect(ctx, client)
	if err != nil {
		return unreadable(err)
	}
	fields = waitForFields(ctx, client, fields, opt.FieldWait)
	switch {
	case fields.Captcha:
		res.State = SessionCaptcha
		return res, nil
	case fields.Pass:
		res.State = SessionSignedOut
		return res, nil
	case fields.OTP:
		res.State = SessionMFAPrompt
		return res, nil
	case fields.Passkey:
		// A WebAuthn step is a second factor the broker must not automate.
		res.State = SessionMFAPrompt
		return res, nil
	}
	signedIn, err := readSessionVerdict(ctx, client)
	if err != nil {
		return unreadable(err)
	}
	if signedIn {
		res.State = SessionSignedIn
		return res, nil
	}
	if fields.Cross {
		// A cross-origin frame may hold the form; do not claim signed-out.
		res.State = SessionUnknown
		return res, nil
	}
	res.State = SessionUnknown
	return res, nil
}

func readSessionVerdict(ctx context.Context, client *cdp) (bool, error) {
	raw, err := callRaw(ctx, client, exprSessionOutcome)
	if err != nil {
		return false, err
	}
	var verdict struct {
		Session *bool `json:"session"`
	}
	if err := json.Unmarshal(raw, &verdict); err != nil || verdict.Session == nil {
		return false, errors.New("page outcome was not understood")
	}
	return *verdict.Session, nil
}
