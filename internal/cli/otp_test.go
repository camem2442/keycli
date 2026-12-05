package cli

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/otpstate"
	"github.com/camem2442/keycli/internal/totp"
)

func parseOTP(t *testing.T, value string) totp.Config {
	t.Helper()
	cfg, err := totp.Parse(value)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func TestOTPCodeForHOTPUsesFreshCounters(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://hotp/Bank?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&counter=0")
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		code, err := otpCodeFor(home, "bank.otp", cfg, time.Now(), false)
		if err != nil {
			t.Fatal(err)
		}
		if seen[code] {
			t.Fatalf("HOTP repeated %s", code)
		}
		seen[code] = true
	}
	state, err := otpstate.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if state.Entries["bank.otp"].Counter != 3 {
		t.Fatalf("counter = %d, want 3", state.Entries["bank.otp"].Counter)
	}
}

func TestOTPCodeForFreshRefusesReusedStep(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://totp/GitHub?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&period=30")
	now := time.Unix(1700000000, 0)
	if _, err := otpCodeFor(home, "gh.otp", cfg, now, true); err != nil {
		t.Fatal(err)
	}
	_, err := otpCodeFor(home, "gh.otp", cfg, now, true)
	if !errors.Is(err, kcerrors.ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked for a reused step", err)
	}
	if !strings.Contains(err.Error(), "retry in") {
		t.Fatalf("error does not tell the caller when to retry: %v", err)
	}
	// The next step is fine.
	if _, err := otpCodeFor(home, "gh.otp", cfg, now.Add(30*time.Second), true); err != nil {
		t.Fatal(err)
	}
	// Without --fresh the same step is still printable for a human.
	if _, err := otpCodeFor(home, "gh.otp", cfg, now, false); err != nil {
		t.Fatal(err)
	}
}

func TestOTPCodeForSteam(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://totp/Steam:me?secret=MTIzNDU2Nzg5MDEyMzQ1Njc4OTA%3D&encoder=steam")
	code, err := otpCodeFor(home, "steam.otp", cfg, time.Unix(59, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	if code != "PV9M4" {
		t.Fatalf("steam code = %q", code)
	}
}

func TestOTPCodeForFreshRejectsHOTPWithTime(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://hotp/Bank?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&counter=1")
	if _, err := cfg.Code(time.Now()); err == nil {
		t.Fatal("HOTP accepted a time step")
	}
	if _, err := otpCodeFor(home, "bank.otp", cfg, time.Now(), true); err != nil {
		t.Fatalf("HOTP with fresh failed: %v", err)
	}
}
