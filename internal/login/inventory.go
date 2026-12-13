package login

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// An observed state is what the login log says about a site, not the provider's
// own session model. It is named after the last recorded outcome so an agent
// can tell "a code was filled and the session was never confirmed" from "the
// provider asked for a human".
const (
	StateNoHistory   = "no_history"
	StateSignedIn    = "signed_in"
	StateUnconfirmed = "unconfirmed"
	StateExpired     = "expired"
	StateBlocked     = "blocked"
	StateFailed      = "failed"
	StateRejected    = "rejected"
	StateStale       = "stale"
	StateUnknown     = "unknown"
)

// ReadEvents reads the login audit log and returns at most the last limit
// events, oldest first. A missing log is not an error: it means no run has
// been recorded yet.
func ReadEvents(home string, limit int) ([]Event, error) {
	path := filepath.Join(home, ".kc", "login.log")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	defer f.Close()
	if limit <= 0 {
		limit = 2000
	}
	ring := make([]Event, 0, limit)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var ev Event
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			// A truncated or hand-edited line must not hide the rest.
			continue
		}
		if len(ring) == limit {
			copy(ring, ring[1:])
			ring = ring[:limit-1]
		}
		ring = append(ring, ev)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return ring, nil
}

// LastEvent returns the newest event for one approval key, or nil.
func LastEvent(events []Event, siteKey string) *Event {
	for i := len(events) - 1; i >= 0; i-- {
		if events[i].Site == siteKey {
			return &events[i]
		}
	}
	return nil
}

// Classify turns the last recorded event into an observed state. staleAfter
// only demotes states that claim a live session; an expired or blocked state
// stays as recorded.
func Classify(ev *Event, now time.Time, staleAfter time.Duration) string {
	if ev == nil {
		return StateNoHistory
	}
	var state string
	// Results ("ok", "filled") and observations ("signed_in", "captcha") use
	// different words for the same small set of facts; both reach this switch
	// because `login status` also records an event.
	switch ev.Status {
	case "ok", "signed_in":
		state = StateSignedIn
	case "captcha", "mfa_prompt":
		state = StateBlocked
	case "filled":
		state = StateUnconfirmed
	case "rejected":
		state = StateRejected
	case "failed":
		state = StateFailed
	case "needs_user":
		state = StateBlocked
	case "signed_out":
		state = StateExpired
	default:
		state = StateUnknown
	}
	if staleAfter > 0 && (state == StateSignedIn || state == StateUnconfirmed) {
		if ts, err := time.Parse(time.RFC3339, ev.TS); err == nil && now.Sub(ts) > staleAfter {
			return StateStale
		}
	}
	return state
}

// EventAge returns how long ago the event was recorded. A missing or malformed
// timestamp returns zero and false so a caller does not invent an age.
func EventAge(ev *Event, now time.Time) (time.Duration, bool) {
	if ev == nil || ev.TS == "" {
		return 0, false
	}
	ts, err := time.Parse(time.RFC3339, ev.TS)
	if err != nil {
		return 0, false
	}
	age := now.Sub(ts)
	if age < 0 {
		age = 0
	}
	return age, true
}

// NeedsAction explains what a person or agent should do next for a state. It
// never recommends an automatic retry for a state that needs a human.
func NeedsAction(state string, reason string) []string {
	switch state {
	case StateBlocked:
		switch reason {
		case ReasonCaptcha:
			return []string{"finish the CAPTCHA in the browser, then run once more"}
		case ReasonPasskey:
			return []string{"the site asks for a passkey; sign in by hand (the broker does not automate it)"}
		case ReasonOTPMissing:
			return []string{"the approved one-time-code seed was not found; store it with 'kc set' or re-approve without --otp"}
		case ReasonOTPLate:
			return []string{"the code step appeared after the wait; run once more"}
		case ReasonOTPPathMissing:
			return []string{"re-approve with the exact --otp-path labels of the current page"}
		case ReasonIframeCrossOrigin:
			return []string{"the form is inside an opaque frame; use the site's own page"}
		case ReasonNoPassword:
			return []string{"no password field was found; check the approved origin and page"}
		default:
			if strings.TrimSpace(reason) == "" {
				// An observation event (login.status) carries the page state,
				// not a reason. Inventory reports the last recorded observation,
				// not the page in front of the reader, so the sentence must not
				// claim what is on screen now.
				return []string{"the last observation showed a sign-in step; finish it in the browser and observe again"}
			}
			return []string{"a human is needed: " + reason}
		}
	case StateExpired, StateStale:
		return []string{"run 'kc login' once on a signed-out page"}
	case StateRejected:
		return []string{"the site rejected the stored credential; fix the secret before retrying"}
	case StateFailed:
		return []string{"the last run failed before a verdict; run once more and check the reason"}
	case StateUnconfirmed:
		return []string{"open the page and confirm the session; the broker cannot see a session off the approved origin"}
	case StateNoHistory:
		return []string{"no recorded run yet"}
	}
	return nil
}

// IntegrityNeedsAction explains a broken approval reference.
func IntegrityNeedsAction(kind string) []string {
	switch kind {
	case "credential_missing":
		return []string{"the approved credential is not in the store; restore it or revoke the approval"}
	case "credential_not_set":
		return []string{"the approval names no credential; re-approve with --credential"}
	case "otp_missing":
		return []string{"the approved one-time-code entry is not in the store; restore it or re-approve without --otp"}
	case "otp_after_without_otp":
		return []string{"--otp-after is set but no code entry is approved; re-approve with --otp"}
	case "origin_not_set":
		return []string{"no origin is recorded; re-approve --force"}
	}
	return []string{"fix the approval: " + kind}
}

// FormatAge renders a duration for a human without pretending precision.
func FormatAge(d time.Duration, ok bool) string {
	if !ok {
		return "unknown"
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
