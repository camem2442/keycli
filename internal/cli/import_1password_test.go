package cli

import (
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/opcsv"
)

func TestOnePasswordRowsSkipArchivedAndWrapBareSeed(t *testing.T) {
	rows := []opcsv.Row{
		{Title: "GitHub", URL: "https://github.com/login", Username: "octocat", Password: "synthetic", OTP: "JBSWY3DPEHPK3PXP"},
		{Title: "Old", Password: "synthetic2", Archived: true},
	}
	out, skipped := onePasswordRows(rows, false)
	if len(out) != 1 || skipped != 1 {
		t.Fatalf("out = %d skipped = %d", len(out), skipped)
	}
	if out[0].Title != "GitHub" || out[0].URL != "https://github.com/login" ||
		out[0].Username != "octocat" || out[0].Password != "synthetic" {
		t.Fatalf("row = %+v", out[0])
	}
	if !strings.HasPrefix(out[0].OTPAuth, "otpauth://totp?secret=") {
		t.Fatalf("bare seed was not wrapped: %q", out[0].OTPAuth)
	}

	out, skipped = onePasswordRows(rows, true)
	if len(out) != 2 || skipped != 0 {
		t.Fatalf("include archived: out = %d skipped = %d", len(out), skipped)
	}
}

func TestOnePasswordRowsKeepOTPAuthURI(t *testing.T) {
	uri := "otpauth://totp/GitHub:octocat?secret=JBSWY3DPEHPK3PXP&issuer=GitHub"
	out, _ := onePasswordRows([]opcsv.Row{{Title: "GitHub", Password: "synthetic", OTP: uri}}, false)
	if out[0].OTPAuth != uri {
		t.Fatalf("otpauth = %q", out[0].OTPAuth)
	}
}
