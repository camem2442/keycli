package passkey

import (
	"errors"
	"fmt"
	"testing"

	"github.com/camem2442/keycli/internal/config"
)

func approvedConfig(t *testing.T, auto bool) config.Config {
	t.Helper()
	var cfg config.Config
	if _, err := SetApproval(&cfg, "github.com", "", "", &auto, false); err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestAuthorizeRequiresApproval(t *testing.T) {
	var cfg config.Config
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, nil); !errors.Is(err, ErrNotApproved) {
		t.Fatalf("got %v, want ErrNotApproved", err)
	}
}

func TestAuthorizeBindsBrowserOrigin(t *testing.T) {
	cfg := approvedConfig(t, true)
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, nil); err != nil {
		t.Fatalf("approved origin rejected: %v", err)
	}
	if _, err := Authorize(cfg, "github.com", "https://evil.test", false, nil); !errors.Is(err, ErrOriginMismatch) {
		t.Fatalf("got %v, want ErrOriginMismatch", err)
	}
	// The agent-supplied site name alone must not be enough: the browser has to
	// report the approved origin.
	if _, err := Authorize(cfg, "github.com", "", false, nil); !errors.Is(err, ErrOriginMismatch) {
		t.Fatalf("got %v, want ErrOriginMismatch for an empty origin", err)
	}
}

func TestAuthorizeAutoFalseNeedsConsent(t *testing.T) {
	cfg := approvedConfig(t, false)
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, nil); !errors.Is(err, ErrConsentRequired) {
		t.Fatalf("got %v, want ErrConsentRequired", err)
	}
	called := 0
	consent := func(host string) error {
		called++
		if host != "github.com" {
			t.Fatalf("consent host = %q", host)
		}
		return nil
	}
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, consent); err != nil {
		t.Fatal(err)
	}
	if called != 1 {
		t.Fatalf("consent called %d times", called)
	}
	denied := errors.New("user declined")
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, func(string) error { return denied }); !errors.Is(err, denied) {
		t.Fatalf("got %v, want the consent error", err)
	}
}

func TestAuthorizeAutoTrueSkipsConsent(t *testing.T) {
	cfg := approvedConfig(t, true)
	consent := func(string) error {
		t.Fatal("consent must not be requested when auto is enabled")
		return nil
	}
	if _, err := Authorize(cfg, "github.com", "https://github.com", false, consent); err != nil {
		t.Fatal(err)
	}
}

func TestAuthorizeFailureMapping(t *testing.T) {
	cases := []struct {
		err    error
		status Status
		reason string
	}{
		{ErrNotApproved, StatusNeedsApproval, ReasonNotApproved},
		{fmt.Errorf("%w: moved", ErrOriginMismatch), StatusDenied, ReasonOriginMismatch},
		{ErrConsentRequired, StatusNeedsUser, "consent_required"},
		{ErrConsentDeclined, StatusDenied, "consent_declined"},
	}
	for _, tc := range cases {
		got := authorizeFailure(Result{V: 1}, tc.err)
		if got.Status != tc.status || got.Reason != tc.reason {
			t.Errorf("%v -> %s/%s, want %s/%s", tc.err, got.Status, got.Reason, tc.status, tc.reason)
		}
	}
}
