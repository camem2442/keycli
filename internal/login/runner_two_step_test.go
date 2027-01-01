package login

import (
	"context"
	"testing"
	"time"
)

// A two-step login (Google's "identifier, then password") shows only the
// account field at first. The broker must fill it, submit, and continue with
// the password step instead of handing off iframe_cross_origin.

func TestTwoStepFillsIdentifierThenPassword(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			// First step: identifier only, with the tracking iframe Google
			// serves on the same page.
			{"user": true, "pass": false, "otp": false, "captcha": false, "passkey": false, "cross": true},
			// Second step: the password form.
			fields(false, true, false, false, false),
			// After the submit: no form left.
			fields(false, false, false, false, false),
		},
		outcome: map[string]any{"error": false, "session": false},
	}
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   startFakePage(t, page),
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	submits, enters := page.submits, page.enters
	page.mu.Unlock()
	if len(typed) != 2 || typed[0] != "octocat" || typed[1] != "synthetic-password" {
		t.Fatalf("typed = %v, want the identifier then the password", typed)
	}
	if submits != 2 {
		t.Fatalf("submits = %d, want one per step", submits)
	}
	if enters != 0 {
		t.Fatalf("enters = %d, want no Enter fallback", enters)
	}
}

func TestTwoStepDoesNotPressEnterWithoutSubmitControl(t *testing.T) {
	page := &fakePage{
		noSubmit: true,
		detects: []map[string]any{
			{"user": true, "pass": false, "otp": false, "captcha": false, "passkey": false, "cross": true},
		},
	}
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   startFakePage(t, page),
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonNoPassword {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	enters, submits := page.enters, page.submits
	page.mu.Unlock()
	if len(typed) != 1 || typed[0] != "octocat" {
		t.Fatalf("typed = %v, want only the identifier", typed)
	}
	if enters != 0 {
		t.Fatalf("enters = %d, an unrelated form must not be submitted", enters)
	}
	if submits != 1 {
		t.Fatalf("submits = %d, want the one attempted click", submits)
	}
}

func TestTwoStepNeedsAnApprovedUsername(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			{"user": true, "pass": false, "otp": false, "captcha": false, "passkey": false, "cross": true},
		},
	}
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   startFakePage(t, page),
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonNoUsername {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	typed, submits := len(page.typed), page.submits
	page.mu.Unlock()
	if typed != 0 || submits != 0 {
		t.Fatalf("typed = %d submits = %d, want nothing touched", typed, submits)
	}
}

func TestTwoStepHandsOffWhenPasswordStepNeverAppears(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			{"user": true, "pass": false, "otp": false, "captcha": false, "passkey": false, "cross": true},
			{"user": false, "pass": false, "otp": false, "captcha": false, "passkey": false, "cross": false},
		},
	}
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   startFakePage(t, page),
		Username: "octocat",
		Password: []byte("synthetic-password"),
		PageWait: 300 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonNoPassword {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	page.mu.Unlock()
	if len(typed) != 1 {
		t.Fatalf("typed = %v, the password must not be sent to a page without a password field", typed)
	}
}

func TestIdentifierOnlyStopsBeforeSubmit(t *testing.T) {
	for _, tc := range []struct{ user, pass, otp, allowed bool }{
		{true, false, false, true}, {true, true, false, false}, {false, true, false, false}, {false, false, true, false},
	} {
		page := &fakePage{detects: []map[string]any{fields(tc.user, tc.pass, tc.otp, false, false)}}
		res, err := Run(context.Background(), Options{Site: Site{Host: "github.com", Credential: "demo"}, CDPURL: startFakePage(t, page), Username: "octocat", IdentifierOnly: true, OTP: func(context.Context) (string, bool, error) { t.Fatal("OTP invoked"); return "", false, nil }})
		if err != nil || (res.Status == StatusIdentifierEntered) != tc.allowed {
			t.Fatalf("unexpected result %s, err %v", res.Status, err)
		}
		page.mu.Lock()
		if page.submits != 0 || page.enters != 0 || len(page.typed) > 1 || (len(page.typed) == 1) != tc.allowed {
			t.Error("unexpected interaction")
		}
		page.mu.Unlock()
	}
}

func TestPinnedSplitStepKeepsMatchingIdentifier(t *testing.T) {
	for _, same := range []bool{true, false} {
		page := &fakePage{sameIdentifier: same, origin: "https://github.com/login", detects: []map[string]any{
			fields(true, false, false, false, false), fields(true, true, false, false, false), fields(false, false, false, false, false),
		}}
		_, err := Run(context.Background(), Options{Site: Site{Host: "github.com", Origin: "https://github.com"}, CDPURL: startFakePage(t, page), Username: "octocat", Password: []byte("synthetic-password"), OutcomeWait: 100 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		page.mu.Lock()
		want := 3
		if same {
			want = 2
		}
		if len(page.typed) != want || page.submits != 2 {
			t.Errorf("same=%v: %d typed, %d submits", same, len(page.typed), page.submits)
		}
		page.mu.Unlock()
	}
}
