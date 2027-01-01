package login

import (
	"context"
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
	// SessionSignedOut means a password form or its pinned identifier step is visible.
	SessionSignedOut SessionState = "signed_out"
	// SessionMFAPrompt means the page asks for a code instead of a password.
	SessionMFAPrompt SessionState = "mfa_prompt"
	// SessionCaptcha means the page shows a CAPTCHA.
	SessionCaptcha SessionState = "captcha"
	// SessionNeedsApproval means the site is not in the login allowlist.
	SessionNeedsApproval SessionState = "needs_approval"
	// SessionUnknown means the page showed neither a form nor a session marker.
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
	client, err := dialCDP(ctx, opt.CDPURL)
	if err != nil {
		return res, err
	}
	defer client.Close()

	origin, err := waitForDocument(ctx, client, opt.PageWait)
	if err != nil {
		// Nothing could be read, which is not the same as an observed
		// `unknown`: name the cause so a caller can gate instead of treating
		// an unreadable page as a failed login.
		res.State, res.Reason = SessionUnknown, "page_not_ready"
		if errors.Is(err, cdpclient.ErrTargetClosed) {
			res.Reason = "target_detached"
		}
		return res, err
	}
	observed, err := MatchSessionOrigin(opt.Site.Host, opt.Site.Origin, opt.Site.SessionHosts, origin, opt.AllowHTTP)
	if err != nil {
		res.State, res.Reason = SessionUnknown, "origin_mismatch"
		return res, err
	}
	res.ObservedHost = observed
	fields, err := detect(ctx, client)
	if err != nil {
		return res, err
	}
	fields = waitForFields(ctx, client, fields, opt.FieldWait)
	if err := client.guard(ctx); err != nil {
		return Session{Site: res.Site, Account: res.Account, State: SessionUnknown, Reason: ReasonOriginChanged}, err
	}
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
	outcome, err := observePage(ctx, client, exprSessionOutcome)
	if err != nil {
		return res, err
	}
	if err := client.guard(ctx); err != nil {
		return Session{Site: res.Site, Account: res.Account, State: SessionUnknown, Reason: ReasonOriginChanged}, err
	}
	if outcome.Session {
		res.State = SessionSignedIn
		return res, nil
	}
	if fields.User && fields.Split && observed == "" && opt.Site.Origin != "" && verifyOrigin(opt, origin) == nil {
		res.State, res.Reason = SessionSignedOut, "identifier_step"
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
