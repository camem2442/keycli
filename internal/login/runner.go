package login

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	cdpclient "github.com/camem2442/keycli/internal/cdp"
)

// Options is one fill request. Password and OTP are supplied by the caller;
// the runner never reads the store itself and never prints a value.
type Options struct {
	Site           Site
	CDPURL         string
	Username       string
	IdentifierOnly bool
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
	// OutcomeWait bounds how long Run looks for a post-submit verdict.
	OutcomeWait time.Duration
	// Step is an optional observer for audit/test; it receives step names only.
	Step func(string)
}

type pageFields struct {
	Split   bool `json:"split"`
	User    bool `json:"user"`
	Pass    bool `json:"pass"`
	OTP     bool `json:"otp"`
	Captcha bool `json:"captcha"`
	Passkey bool `json:"passkey"`
	Cross   bool `json:"cross"`
}

// pageOutcome is the post-submit verdict evidence. It carries no text.
type pageOutcome struct {
	Error   bool `json:"error"`
	Session bool `json:"session"`
}

// Run fills one approved login page.
//
// It returns a Result for every ordinary outcome (ok / filled / rejected /
// needs_user / failed with a reason) and an error only when the browser could
// not be driven. A Result never contains a secret value, URL or page text.
func Run(ctx context.Context, opt Options) (result Result, runErr error) {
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
	if opt.OutcomeWait <= 0 {
		opt.OutcomeWait = 2 * time.Second
	}
	if opt.Step == nil {
		opt.Step = func(string) {}
	}
	res := Result{Site: opt.Site.Host, Target: PageTargetID(opt.CDPURL)}
	if _, err := NormalizeHost(opt.Site.Host); err != nil {
		res.Status, res.Reason = StatusFailed, "invalid_site"
		return res, err
	}
	client, err := dialCDP(ctx, opt.CDPURL)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "cdp_unreachable"
		return res, err
	}
	defer client.Close()
	defer func() {
		if client.changed {
			result.Status, result.Reason = StatusNeedsUser, ReasonOriginChanged
			runErr = nil
		}
	}()
	opt.Step("connected")

	origin, err := waitForDocument(ctx, client, opt.PageWait)
	if err != nil {
		res.Status = StatusFailed
		res.Reason = "page_not_ready"
		if errors.Is(err, cdpclient.ErrTargetClosed) {
			// The tab was closed, crashed, or is a detached target with no
			// document. That is a different handoff than a slow page.
			res.Reason = "target_detached"
		}
		return res, err
	}
	res.Origin = documentOrigin(origin)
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
	if err := client.guard(ctx); err != nil {
		return res, err
	}
	if fields.Captcha {
		res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
		return res, nil
	}
	if opt.IdentifierOnly {
		if !fields.User || fields.Pass || fields.OTP || fields.Passkey || opt.Username == "" {
			res.Status, res.Reason = StatusFailed, "identifier_step_unavailable"
			return res, nil
		}
		if err := typeInto(ctx, client, "username", opt.Username); err != nil {
			res.Status, res.Reason = StatusFailed, "username_failed"
			return res, err
		}
		res.Status = StatusIdentifierEntered
		return res, nil
	}
	// A second-factor page can be the entry point when the password step ran
	// earlier, and a two-step login can land on one after the identifier. Only
	// a page with no password, username or code field is treated that way, so
	// the approved click path can never run on a login form.
	pathTried := false
	applyPath := func() (pageFields, bool) {
		pathTried = true
		if err := clickOTPPath(ctx, client, opt.Site.OTPPath); err != nil {
			res.Status, res.Reason = StatusNeedsUser, ReasonOTPPathMissing
			return fields, false
		}
		opt.Step("otp_path")
		next, err := detect(ctx, client)
		if err != nil {
			res.Status, res.Reason = StatusFailed, "detect_failed"
			return fields, false
		}
		next = waitForFields(ctx, client, next, 10*time.Second)
		if next.Captcha {
			res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
		}
		return next, true
	}
	if !fields.Pass && !fields.User && !fields.OTP && len(opt.Site.OTPPath) > 0 {
		next, ok := applyPath()
		if !ok || res.Status == StatusNeedsUser {
			return res, nil
		}
		fields = next
	}
	if !fields.Pass && fields.OTP {
		// A second-factor step can be its own run: the password was submitted
		// earlier and the page now asks only for a code. This path never reads
		// the stored password.
		return runOTPOnly(ctx, client, opt, res)
	}
	if !fields.Pass && !fields.OTP && fields.User {
		// A two-step login asks for the identifier first. Fill it, submit, and
		// wait for the password step on the same approved origin. Without a
		// submit control this may not be a login step, so nothing is pressed.
		if opt.Username == "" {
			res.Status, res.Reason = StatusNeedsUser, ReasonNoUsername
			return res, nil
		}
		if err := typeInto(ctx, client, "username", opt.Username); err != nil {
			res.Status, res.Reason = StatusFailed, "username_failed"
			return res, err
		}
		opt.Step("username")
		clicked, err := submitStep(ctx, client)
		if err != nil {
			res.Status, res.Reason = StatusFailed, "submit_failed"
			return res, err
		}
		if !clicked {
			res.Status, res.Reason = StatusNeedsUser, ReasonNoPassword
			return res, nil
		}
		opt.Step("username_submitted")
		if fields, err = waitForPasswordStep(ctx, client, opt); err != nil {
			res.Status, res.Reason = StatusFailed, "location_unavailable"
			return res, err
		}
		if fields.Captcha {
			res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
			return res, nil
		}
		// The identifier step can lead straight to a method picker. Apply the
		// same approved click path once, so the password field can be reached.
		if !fields.Pass && !fields.OTP && !pathTried && len(opt.Site.OTPPath) > 0 {
			next, ok := applyPath()
			if !ok {
				return res, nil
			}
			fields = next
			if res.Status == StatusNeedsUser {
				return res, nil
			}
		}
	}
	if !fields.Pass {
		res.Status = StatusNeedsUser
		switch {
		case fields.Passkey:
			res.Reason = ReasonPasskey
		case fields.OTP:
			res.Reason = ReasonOTPMissing
		case fields.Cross:
			res.Reason = ReasonIframeCrossOrigin
		default:
			res.Reason = ReasonNoPassword
		}
		return res, nil
	}
	if fields.User && opt.Username == "" {
		res.Status, res.Reason = StatusNeedsUser, ReasonNoUsername
		return res, nil
	}

	// Re-entering the same identifier may reset a split form to its first step.
	keepIdentifier := false
	if err := client.guard(ctx); err != nil {
		return res, err
	}
	if fields.User && opt.Site.Origin != "" {
		comparison, err := callRaw(ctx, client, sameIdentifierExpr(res.Origin, opt.Username))
		if string(comparison) != "true" && string(comparison) != "false" {
			client.changed = true
			return res, errChanged
		}
		keepIdentifier = string(comparison) == "true"
		if err != nil {
			res.Status, res.Reason = StatusFailed, "identifier_check_failed"
			return res, err
		}
	}
	if fields.User && !keepIdentifier {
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
	res.Origin = documentOrigin(origin)
	if err := verifyOrigin(opt, origin); err != nil {
		res.Status, res.Reason = StatusNeedsUser, ReasonOriginChanged
		return res, nil
	}

	if err := typeInto(ctx, client, "password", string(opt.Password)); err != nil {
		res.Status, res.Reason = StatusFailed, "password_failed"
		return res, err
	}
	opt.Step("password")

	enteredOTP := false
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
		opt.Step("otp")
		enteredOTP = true
	}

	if err := submit(ctx, client); err != nil {
		res.Status, res.Reason = StatusFailed, "submit_failed"
		return res, err
	}
	opt.Step("submitted")
	res.Status = StatusFilled

	if !fields.OTP && opt.WaitForOTP {
		next, done, entered := secondStepOTP(ctx, client, opt, res)
		if done {
			return next, nil
		}
		res = next
		enteredOTP = entered
	}
	return waitOutcome(ctx, client, opt, res, origin, enteredOTP), nil
}

// clickOTPPath clicks each configured control in order. Every label must match
// the exact visible text of one control on the approved page; a missing label
// stops the sequence instead of guessing.
func clickOTPPath(ctx context.Context, c *cdp, labels []string) error {
	clicked := 0
	for _, label := range labels {
		// A menu opened by the previous click renders later, and provider
		// challenge pages can take several seconds to swap. Wait for the exact
		// approved control; a label that is not here belongs to a step this
		// page already passed, so it is skipped instead of failing the run.
		if !waitForLabel(ctx, c, label, 15*time.Second) {
			continue
		}
		if err := c.guard(ctx); err != nil {
			return err
		}
		ok, err := callBool(ctx, c, clickLabelExpr(label))
		if err != nil {
			return fmt.Errorf("method picker step failed")
		}
		if !ok {
			return fmt.Errorf("method picker step %q was not found", label)
		}
		clicked++
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return err
		}
	}
	if clicked == 0 {
		return fmt.Errorf("no approved method picker control was on the page")
	}
	return nil
}

// waitForLabel reports whether the exact approved control appeared before the
// deadline. Clicking never happens without this check, so a changed screen
// hands off instead of pressing whatever happens to be in the same place.
func waitForLabel(ctx context.Context, c *cdp, label string, wait time.Duration) bool {
	deadline := time.Now().Add(wait)
	for {
		ok, err := callBool(ctx, c, hasLabelExpr(label))
		if err == nil && ok {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return false
		}
	}
}

// runOTPOnly fills a page that asks only for a one-time code, such as a
// second-factor step reached in an earlier run. It never reads the password.
func runOTPOnly(ctx context.Context, c *cdp, opt Options, res Result) (Result, error) {
	code, ok, err := otpCode(ctx, opt)
	if err != nil {
		res.Status, res.Reason = StatusFailed, "otp_failed"
		return res, err
	}
	if !ok {
		res.Status, res.Reason = StatusNeedsUser, ReasonOTPMissing
		return res, nil
	}
	before, _ := callString(ctx, c, exprLocation)
	if err := typeInto(ctx, c, "otp", code); err != nil {
		res.Status, res.Reason = StatusFailed, "otp_failed"
		return res, err
	}
	opt.Step("otp")
	if err := submit(ctx, c); err != nil {
		res.Status, res.Reason = StatusFailed, "submit_failed"
		return res, err
	}
	opt.Step("submitted")
	res.Status = StatusFilled
	return waitOutcome(ctx, c, opt, res, before, true), nil
}

// secondStepOTP waits for a code prompt after the password step and fills it
// once. done means the attempt already has its final result.
func secondStepOTP(ctx context.Context, c *cdp, opt Options, res Result) (Result, bool, bool) {
	deadline := time.Now().Add(opt.OTPWait)
	pathTried := false
	afterTried := false
	// A page is briefly empty while it navigates to the code step (Oracle's
	// sign-in does this). Treating the first empty look as "no code step"
	// ended the wait before the field existed and reported otp_missing on a
	// page that was about to ask for a code.
	emptySig := "empty"
	lastSig := ""
	stable := 0
	for {
		fields, err := detect(ctx, c)
		if err == nil {
			if fields.Captcha {
				res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
				return res, true, false
			}
			if fields.Passkey && !fields.Pass {
				// Some sites default the second factor to a passkey and hide the
				// code field behind a method picker. The user-approved path is a
				// bounded click sequence; without it this is a human handoff.
				if len(opt.Site.OTPPath) > 0 && !pathTried {
					pathTried = true
					if err := clickOTPPath(ctx, c, opt.Site.OTPPath); err != nil {
						res.Status, res.Reason = StatusNeedsUser, ReasonOTPPathMissing
						return res, true, false
					}
					continue
				}
				res.Status, res.Reason = StatusNeedsUser, ReasonPasskey
				return res, true, false
			}
			if fields.OTP {
				code, ok, err := otpCode(ctx, opt)
				if err != nil {
					res.Status, res.Reason = StatusFailed, "otp_failed"
					return res, true, false
				}
				if !ok {
					res.Status, res.Reason = StatusNeedsUser, ReasonOTPMissing
					return res, true, false
				}
				if err := typeInto(ctx, c, "otp", code); err != nil {
					res.Status, res.Reason = StatusFailed, "otp_failed"
					return res, true, false
				}
				if err := submit(ctx, c); err != nil {
					res.Status, res.Reason = StatusFailed, "submit_failed"
					return res, true, false
				}
				opt.Step("otp")
				return res, false, true
			}
			if len(opt.Site.OTPAfter) > 0 && !afterTried && !fields.Pass && !fields.OTP {
				// A method picker after the password: the code field only
				// exists once the approved method is chosen. Running this
				// path is bounded to one pass.
				afterTried = true
				if err := clickOTPPath(ctx, c, opt.Site.OTPAfter); err != nil {
					res.Status, res.Reason = StatusNeedsUser, ReasonOTPPathMissing
					return res, true, false
				}
				opt.Step("otp_after")
				continue
			}
			if !fields.Pass && !fields.User {
				// The page may still be navigating to the code step. Only a
				// page that stays empty across several polls is treated as
				// having moved on.
				sig := emptySig
				if sig == lastSig {
					stable++
				} else {
					lastSig, stable = sig, 0
				}
				if stable >= 4 {
					return res, false, false
				}
			} else {
				lastSig, stable = "", 0
			}
			if fields.Cross && !fields.Pass {
				res.Status, res.Reason = StatusNeedsUser, ReasonIframeCrossOrigin
				return res, true, false
			}
		}
		if time.Now().After(deadline) {
			return res, false, false
		}
		if err := sleep(ctx, 300*time.Millisecond); err != nil {
			return res, true, false
		}
	}
}

// waitOutcome looks for evidence of a completed or rejected login. The verdict
// is conservative: "ok" needs a session marker and a URL change, "rejected"
// needs a visible error alert. Anything else stays "filled" with a reason that
// says the outcome was not confirmed.
func waitOutcome(ctx context.Context, c *cdp, opt Options, res Result, before string, otpEntered bool) Result {
	deadline := time.Now().Add(opt.OutcomeWait)
	var (
		fields  pageFields
		have    bool
		last    string
		stable  int
		verdict = ""
	)
	for {
		f, err := detect(ctx, c)
		if err == nil {
			have = true
			fields = f
			if fields.Captcha {
				res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
				return res
			}
			if fields.Passkey && !fields.Pass {
				res.Status, res.Reason = StatusNeedsUser, ReasonPasskey
				return res
			}
			obs, oerr := observePage(ctx, c, exprOutcome)
			if oerr == nil {
				if obs.Error {
					// A challenge widget can be injected right after the failure
					// text appears (Cloudflare Turnstile), so give it one short
					// window before calling the credential rejected.
					if err := sleep(ctx, 500*time.Millisecond); err == nil {
						if again, aerr := detect(ctx, c); aerr == nil && again.Captcha {
							res.Status, res.Reason = StatusNeedsUser, ReasonCaptcha
							return res
						}
					}
					res.Status, res.Reason = StatusRejected, ReasonLoginError
					return res
				}
				if !fields.Pass && obs.Session {
					if hrefChanged(ctx, c, before) {
						res.Status, res.Reason = StatusOK, ""
						return res
					}
					verdict = ReasonUnconfirmed
				}
			}
			if fields.OTP && !otpEntered {
				// A code step that appears after the wait for it is not a
				// missing seed: the approved entry was simply never tried.
				res.Status = StatusNeedsUser
				if opt.OTP == nil {
					res.Reason = ReasonOTPMissing
				} else {
					res.Reason = ReasonOTPLate
				}
				return res
			}
			sig := fmt.Sprintf("%t/%t/%t/%t", fields.Pass, fields.User, fields.OTP, fields.Cross)
			if sig == last {
				stable++
			} else {
				last, stable = sig, 0
			}
			if !fields.Pass && stable >= 4 {
				break
			}
		}
		if time.Now().After(deadline) {
			break
		}
		if err := sleep(ctx, 250*time.Millisecond); err != nil {
			return res
		}
	}
	switch {
	case have && fields.Pass:
		res.Reason = ReasonStillOnForm
	case have && fields.OTP && !otpEntered:
		if opt.OTP == nil {
			res.Reason = ReasonOTPMissing
		} else {
			res.Reason = ReasonOTPLate
		}
		res.Status = StatusNeedsUser
	default:
		if verdict != "" {
			res.Reason = verdict
		} else {
			res.Reason = ReasonUnconfirmed
		}
	}
	return res
}

// waitForDocument waits for the page target to hold a real document. A page
// that is loading, redirecting, or evaluating in a stale execution context can
// report an empty URL, which would otherwise look like a foreign origin. The
// browser's own frame tree is read instead of page JavaScript, and a closed
// target is named instead of waiting out the whole budget.
func waitForDocument(ctx context.Context, c *cdp, wait time.Duration) (string, error) {
	deadline := time.Now().Add(wait)
	var last string
	for {
		s, id, err := c.snapshot(ctx)
		if errors.Is(err, cdpclient.ErrTargetClosed) {
			return "", err
		}
		if err == nil {
			last = s
			if s != "" && s != "about:blank" && !strings.HasPrefix(s, "chrome-error:") {
				if c.document == "" {
					c.document = id
				}
				if c.document != id {
					c.changed = true
					return "", errChanged
				}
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

// documentOrigin reduces a document URL to scheme://host[:port]. The full URL
// is what the origin checks compare; a handoff record wants the origin, since
// a path there would suggest a page that may already have moved.
func documentOrigin(raw string) string {
	if normalized, err := NormalizeOrigin(raw); err == nil {
		return normalized
	}
	return ""
}

// waitForFields gives a single-page app a short window to render its form.
func waitForFields(ctx context.Context, c *cdp, f pageFields, wait time.Duration) pageFields {
	if settled(f) {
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
		if settled(f) {
			return f
		}
	}
	return f
}

// settled reports whether a detected page has a field the next step can use. A
// username or one-time-code field counts as much as a password field: without
// this an approved click path that revealed the code field waited out the whole
// window and then saw the page as having no field at all. A cross-origin frame
// is not a usable field: Google's sign-in page carries a cross-origin account
// frame on every step, and counting it settled meant the wait after an approved
// click path returned before the password step had rendered.
func settled(f pageFields) bool {
	return f.Pass || f.User || f.OTP || f.Captcha || f.Passkey
}

func hrefChanged(ctx context.Context, c *cdp, before string) bool {
	now, err := callString(ctx, c, exprLocation)
	if err != nil {
		return false
	}
	return stripFragment(now) != stripFragment(before)
}

func stripFragment(raw string) string {
	if i := strings.IndexByte(raw, '#'); i >= 0 {
		return raw[:i]
	}
	return raw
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
	// A page that is still navigating destroys its execution context, and the
	// evaluation fails once even though the next call succeeds. Retry a few
	// times so a cold login page is not reported as a detection failure.
	var last error
	for attempt := 0; attempt < 3; attempt++ {
		if attempt > 0 {
			if err := sleep(ctx, 250*time.Millisecond); err != nil {
				return pageFields{}, err
			}
		}
		raw, err := callRaw(ctx, c, exprDetect)
		if err != nil {
			last = err
			continue
		}
		var f pageFields
		if err := json.Unmarshal(raw, &f); err != nil {
			return pageFields{}, fmt.Errorf("page fields were not understood")
		}
		return f, nil
	}
	return pageFields{}, last
}

func observePage(ctx context.Context, c *cdp, expr string) (pageOutcome, error) {
	raw, err := callRaw(ctx, c, expr)
	if err != nil {
		return pageOutcome{}, err
	}
	var o pageOutcome
	if err := json.Unmarshal(raw, &o); err != nil {
		return pageOutcome{}, fmt.Errorf("page outcome was not understood")
	}
	return o, nil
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
	// Hydration can replace the field just after detection, so wait briefly
	// for it to be focusable instead of failing the whole run.
	deadline := time.Now().Add(2 * time.Second)
	for {
		if err := c.guard(ctx); err != nil {
			return err
		}
		ok, err := callBool(ctx, c, focus)
		if err != nil {
			return err
		}
		if ok {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("field is not available")
		}
		if err := sleep(ctx, 150*time.Millisecond); err != nil {
			return err
		}
	}
	if err := c.guard(ctx); err != nil {
		return err
	}
	if field == "otp" {
		// A code field can be a segmented input that drops Input.insertText.
		if err := callType(ctx, c, value); err != nil {
			return err
		}
	} else if err := c.insertFocused(ctx, field, value); err != nil {
		return err
	}
	if err := c.guard(ctx); err != nil {
		return err
	}
	_, err := callBool(ctx, c, change)
	if err != nil {
		return err
	}
	return c.guard(ctx)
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
	return c.Eval(cctx, expr)
}

func callString(ctx context.Context, c *cdp, expr string) (string, error) {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.EvalString(cctx, expr)
}

func callBool(ctx context.Context, c *cdp, expr string) (bool, error) {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.EvalBool(cctx, expr)
}

func callType(ctx context.Context, c *cdp, text string) error {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	for _, r := range text {
		if err := c.guard(cctx); err != nil {
			return err
		}
		if err := c.TypeText(cctx, string(r)); err != nil {
			return err
		}
	}
	return nil
}

func callEnter(ctx context.Context, c *cdp) error {
	cctx, cancel := context.WithTimeout(ctx, cdpCallTimeout)
	defer cancel()
	return c.PressEnter(cctx)
}

// submit uses the form's own submit control first: a key event is routed to the
// focused top document, so Enter does not reliably submit a form inside a
// same-origin frame. Enter stays as the fallback for pages without a form.
func submit(ctx context.Context, c *cdp) error {
	if err := c.guard(ctx); err != nil {
		return err
	}
	ok, err := callBool(ctx, c, exprSubmit)
	if err != nil {
		return err
	}
	if ok {
		return nil
	}
	if err := c.guard(ctx); err != nil {
		return err
	}
	return callEnter(ctx, c)
}

// submitStep clicks the step's own submit control and reports whether one was
// found. It never falls back to Enter: on an identifier-only page a stray
// Enter could submit an unrelated form such as a newsletter signup.
func submitStep(ctx context.Context, c *cdp) (bool, error) {
	if err := c.guard(ctx); err != nil {
		return false, err
	}
	return callBool(ctx, c, exprSubmit)
}

// waitForPasswordStep waits for the password field after the identifier step.
// It keeps polling across a cross-origin frame, because a small tracking frame
// can be present on the first step while the password form has not rendered.
func waitForPasswordStep(ctx context.Context, c *cdp, opt Options) (pageFields, error) {
	deadline := time.Now().Add(opt.PageWait)
	var last pageFields
	for {
		if f, err := detect(ctx, c); err == nil {
			last = f
			if f.Pass || f.Captcha || f.Passkey || f.OTP {
				return f, nil
			}
		}
		if time.Now().After(deadline) {
			return last, nil
		}
		if err := sleep(ctx, 200*time.Millisecond); err != nil {
			return last, err
		}
	}
}
