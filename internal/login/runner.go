package login

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// Options is one fill request. Password and OTP are supplied by the caller;
// the runner never reads the store itself and never prints a value.
type Options struct {
	Site     Site
	CDPURL   string
	Username string
	// Password is overwritten with zeros by Run.
	Password []byte
	// OTP returns a current one-time code. ok=false means no seed is available.
	OTP func(context.Context) (code string, ok bool, err error)
	// WaitForOTP polls for a second-step code field after submitting.
	WaitForOTP bool
	OTPWait    time.Duration
	AllowHTTP  bool
	// PageWait bounds how long Run waits for location.href to leave about:blank.
	PageWait time.Duration
	// FieldWait bounds how long Run waits for a late-rendered form.
	FieldWait time.Duration
	// Step is an optional observer for audit/test; it receives step names only.
	Step func(string)
}

type pageFields struct {
	User    bool `json:"user"`
	Pass    bool `json:"pass"`
	OTP     bool `json:"otp"`
	Captcha bool `json:"captcha"`
	Passkey bool `json:"passkey"`
}

// Run fills one approved login page.
//
// It returns a Result for every ordinary outcome (filled / needs_user /
// failed with a reason) and an error only when the browser could not be
// driven. A Result never contains a secret value, URL or page text.
func Run(ctx context.Context, opt Options) (Result, error) {
	defer Zero(opt.Password)
	if opt.OTPWait <= 0 {
		opt.OTPWait = 6 * time.Second
	}
	if opt.PageWait <= 0 {
		opt.PageWait = 10 * time.Second
	}
	if opt.FieldWait <= 0 {
		opt.FieldWait = 2 * time.Second
	}
	if opt.Step == nil {
		opt.Step = func(string) {}
	}
	res := Result{Site: opt.Site.Host}
	if _, err := NormalizeHost(opt.Site.Host); err != nil {
		res.Status, res.Reason = StatusFailed, "invalid_site"
		return res, err
	}
	client, err := dialCDP(ctx, opt.CDPURL)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "cdp_unreachable"
		return res, err
	}
	defer client.close()
	opt.Step("connected")

	origin, err := waitForDocument(ctx, client, opt.PageWait)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "page_not_ready"
		return res, err
	}
	if err := verifyOrigin(opt, origin); err != nil {
		res.Status, res.Reason = StatusFailed, "origin_mismatch"
		return res, fmt.Errorf("browser is not on the approved site")
	}
	opt.Step("origin_verified")

	fields, err := detect(ctx, client)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "detect_failed"
		return res, err
	}
	fields = waitForFields(ctx, client, fields, opt.FieldWait)
	if fields.Captcha {
		res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
		return res, nil
	}
	if !fields.Pass {
		res.Status = StatusNeedsUser
		if fields.Passkey {
			res.Reason = ReasonPasskey
		} else {
			res.Reason = ReasonNoPassword
		}
		return res, nil
	}
	if fields.User && opt.Username == "" {
		res.Status, res.Reason = StatusNeedsUser, ReasonNoUsername
		return res, nil
	}

	if fields.User {
		if err := typeInto(ctx, client, "username", opt.Username); err != nil {
			res.Status, res.Reason = StatusFailed, "username_failed"
			return res, err
		}
		opt.Step("username")
	}

	// Re-read the browser's own URL immediately before the password, whether or
	// not a username was typed: a page must not navigate to a different origin
	// between the check and the secret entry.
	origin, err = waitForDocument(ctx, client, opt.PageWait)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "location_unavailable"
		return res, err
	}
	if err := verifyOrigin(opt, origin); err != nil {
		res.Status, res.Reason = StatusNeedsUser, ReasonOriginChanged
		return res, nil
	}

	if err := typeInto(ctx, client, "password", string(opt.Password)); err != nil {
		res.Status, res.Reason = StatusFailed, "password_failed"
		return res, err
	}
	opt.Step("password")

	samePageOTP := fields.OTP
	if samePageOTP {
		code, ok, err := otpCode(ctx, opt)
		if err != nil {
			res.Status, res.Reason = StatusFailed, "otp_failed"
			return res, err
		}
		if !ok {
			res.Status, res.Reason = StatusNeedsUser, ReasonOTPMissing
			return res, nil
		}
		if err := typeInto(ctx, client, "otp", code); err != nil {
			res.Status, res.Reason = StatusFailed, "otp_failed"
			return res, err
		}
		opt.Step("otp")
	}

	if err := callEnter(ctx, client); err != nil {
		res.Status, res.Reason = StatusFailed, "submit_failed"
		return res, err
	}
	opt.Step("submitted")
	res.Status = StatusFilled

	if samePageOTP || !opt.WaitForOTP {
		return res, nil
	}

	deadline := time.Now().Add(opt.OTPWait)
	for time.Now().Before(deadline) {
		fields, err = detect(ctx, client)
		if err == nil {
			if fields.Captcha {
				res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
				return res, nil
			}
			if fields.OTP {
				code, ok, err := otpCode(ctx, opt)
				if err != nil {
					res.Status, res.Reason = StatusFailed, "otp_failed"
					return res, err
				}
				if !ok {
					res.Status, res.Reason = StatusNeedsUser, ReasonOTPMissing
					return res, nil
				}
				if err := typeInto(ctx, client, "otp", code); err != nil {
					res.Status, res.Reason = StatusFailed, "otp_failed"
					return res, err
				}
				if err := callEnter(ctx, client); err != nil {
					res.Status, res.Reason = StatusFailed, "submit_failed"
					return res, err
				}
				opt.Step("otp")
				res.Status, res.Reason = StatusFilled, ""
				return res, nil
			}
			if !fields.Pass && !fields.User {
				// The page moved on without asking for a code.
				return res, nil
			}
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return res, err
		}
	}
	return res, nil
}

// waitForDocument waits for the page target to hold a real document. Chrome's
// target URL can already be the requested URL while location.href is still
// about:blank, which would otherwise look like a foreign origin.
func waitForDocument(ctx context.Context, c *cdp, wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	var last string
	for {
		s, err := callString(ctx, c, exprLocation)
		if err == nil {
			last = s
			if s != "" && s != "about:blank" && !strings.HasPrefix(s, "chrome-error:") {
				return s, nil
			}
		}
		if time.Now().After(deadline) {
			return last, fmt.Errorf("page did not finish loading")
		}
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return last, err
		}
	}
}

// waitForFields gives a single-page app a short window to render its form.
func waitForFields(ctx context.Context, c *cdp, f pageFields, wait time.Duration) pageFields {
	if f.Pass || f.Captcha || f.Passkey {
		return f
	}
	deadline := time.Now().Add(wait)
	for time.Now().Before(deadline) {
		if err := sleep(ctx, 100*time.Millisecond); err != nil {
			return f
		}
		g, err := detect(ctx, c)
		if err != nil {
			continue
		}
		f = g
		if f.Pass || f.Captcha || f.Passkey {
			return f
		}
	}
	return f
}

// verifyOrigin applies the exact approved origin when one is configured and
// the registrable-domain rule otherwise.
func verifyOrigin(opt Options, origin string) error {
	if opt.Site.Origin != "" {
		return MatchApprovedOrigin(opt.Site.Host, opt.Site.Origin, origin)
	}
	return MatchOrigin(opt.Site.Host, origin, opt.AllowHTTP)
}

func detect(ctx context.Context, c *cdp) (pageFields, error) {
	raw, err := callRaw(ctx, c, exprDetect)
	if err != nil {
		return pageFields{}, err
	}
	var f pageFields
	if err := json.Unmarshal(raw, &f); err != nil {
		return pageFields{}, fmt.Errorf("page fields were not understood")
	}
	return f, nil
}

func typeInto(ctx context.Context, c *cdp, field, value string) error {
	var focus string
	var change string
	switch field {
	case "username":
		focus, change = exprFocusUsername, exprChangeUsername
	case "password":
		focus, change = exprFocusPassword, exprChangePassword
	case "otp":
		focus, change = exprFocusOTP, exprChangeOTP
	default:
		return fmt.Errorf("unknown field")
	}
	ok, err := callBool(ctx, c, focus)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("field is not available")
	}
	if err := callInput(ctx, c, value); err != nil {
		return err
	}
	_, _ = callBool(ctx, c, change)
	return nil
}

func otpCode(ctx context.Context, opt Options) (string, bool, error) {
	if opt.OTP == nil {
		return "", false, nil
	}
	return opt.OTP(ctx)
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

const cdpCallTimeout = 5 * time.Second

func callRaw(ctx context.Context, c *cdp, expr string) (json.RawMessage, error) {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.eval(cctx, expr)
}

func callString(ctx context.Context, c *cdp, expr string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.evalString(cctx, expr)
}

func callBool(ctx context.Context, c *cdp, expr string) (bool, error) {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.evalBool(cctx, expr)
}

func callInput(ctx context.Context, c *cdp, text string) error {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.insertText(cctx, text)
}

func callEnter(ctx context.Context, c *cdp) error {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.pressEnter(cctx)
}
