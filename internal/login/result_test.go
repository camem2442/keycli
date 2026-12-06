package login

import "testing"

func TestResultNeedsUser(t *testing.T) {
	for _, tc := range []struct {
		status Status
		want   bool
	}{
		{StatusNeedsUser, true},
		{StatusNeedsApproval, true},
		{StatusOK, false},
		{StatusFilled, false},
		{StatusRejected, false},
		{StatusDenied, false},
		{StatusFailed, false},
	} {
		if got := (Result{Status: tc.status}).NeedsUser(); got != tc.want {
			t.Errorf("NeedsUser(%q) = %v, want %v", tc.status, got, tc.want)
		}
	}
}

func TestSiteOTPName(t *testing.T) {
	if got := (Site{Credential: "github"}).OTPName(); got != "github.otp" {
		t.Fatalf("default OTPName = %q", got)
	}
	if got := (Site{Credential: "github", OTP: "github-custom"}).OTPName(); got != "github-custom" {
		t.Fatalf("explicit OTPName = %q", got)
	}
}

func TestZeroOverwrites(t *testing.T) {
	b := []byte("synthetic-password")
	Zero(b)
	for i, c := range b {
		if c != 0 {
			t.Fatalf("byte %d = %d, want 0", i, c)
		}
	}
}

func TestStripFragment(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"https://github.com/login#anchor", "https://github.com/login"},
		{"https://github.com/login", "https://github.com/login"},
		{"#only", ""},
		{"", ""},
	} {
		if got := stripFragment(tc.in); got != tc.want {
			t.Errorf("stripFragment(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
