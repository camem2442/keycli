package cli

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/login"
	"github.com/camem2442/keycli/internal/resolve"

	"github.com/camem2442/keycli/internal/cli/otputil"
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
		code, err := otputil.CodeFor(home, "bank.otp", cfg, time.Now(), false)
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

func TestOTPStateIsSharedAcrossAliases(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)
	cfg.Alias["bankotp"] = []string{"bank"}
	path := filepath.Join(home, "config.toml")
	if err := config.Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("KC_CONFIG", path)
	t.Setenv("BANKOTP", "otpauth://hotp/Bank?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&counter=0")
	run := func(args ...string) (int, string) {
		t.Helper()
		a, err := app.New(context.Background())
		if err != nil {
			t.Fatalf("app.New: %v", err)
		}
		root := newRoot(func(context.Context) (*app.App, error) { return a, nil })
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(&buf)
		root.SetArgs(args)
		return runRoot(root), buf.String()
	}

	code, out := run("otp", "bank", "--stdout")
	if code != 0 {
		t.Fatalf("alias run = %d: %s", code, out)
	}
	if got := strings.TrimSpace(out); got != "755224" {
		t.Fatalf("alias code = %q", got)
	}
	code, out = run("otp", "bankotp", "--stdout")
	if code != 0 {
		t.Fatalf("canonical run = %d: %s", code, out)
	}
	if got := strings.TrimSpace(out); got != "287082" {
		t.Fatalf("canonical code = %q; the alias did not share the counter", got)
	}
	state, err := otpstate.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Entries) != 1 || state.Entries["bankotp"].Counter != 2 {
		t.Fatalf("state = %+v", state.Entries)
	}
}

func TestOTPCodeForFreshRefusesReusedStep(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://totp/GitHub?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&period=30")
	now := time.Unix(1700000000, 0)
	if _, err := otputil.CodeFor(home, "gh.otp", cfg, now, true); err != nil {
		t.Fatal(err)
	}
	_, err := otputil.CodeFor(home, "gh.otp", cfg, now, true)
	if !errors.Is(err, kcerrors.ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked for a reused step", err)
	}
	if !strings.Contains(err.Error(), "retry in") {
		t.Fatalf("error does not tell the caller when to retry: %v", err)
	}
	// The next step is fine.
	if _, err := otputil.CodeFor(home, "gh.otp", cfg, now.Add(30*time.Second), true); err != nil {
		t.Fatal(err)
	}
	// Without --fresh the same step is still printable for a human.
	if _, err := otputil.CodeFor(home, "gh.otp", cfg, now, false); err != nil {
		t.Fatal(err)
	}
}

func TestOTPCodeForSteam(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://totp/Steam:me?secret=MTIzNDU2Nzg5MDEyMzQ1Njc4OTA%3D&encoder=steam")
	code, err := otputil.CodeFor(home, "steam.otp", cfg, time.Unix(59, 0), false)
	if err != nil {
		t.Fatal(err)
	}
	// The exact vector is asserted once, in internal/totp.
	if len(code) != 5 {
		t.Fatalf("steam code = %q, want five characters", code)
	}
	for _, r := range code {
		if !strings.ContainsRune("23456789BCDFGHJKMNPQRTVWXY", r) {
			t.Fatalf("steam code %q uses a character outside the Steam alphabet", code)
		}
	}
}

func TestOTPCodeForHOTPIgnoresFresh(t *testing.T) {
	home := t.TempDir()
	cfg := parseOTP(t, "otpauth://hotp/Bank?secret=GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ&counter=1")
	if _, err := cfg.Code(time.Now()); err == nil {
		t.Fatal("HOTP accepted a time step")
	}
	if _, err := otputil.CodeFor(home, "bank.otp", cfg, time.Now(), true); err != nil {
		t.Fatalf("HOTP with fresh failed: %v", err)
	}
}

func TestLoginOTPEntryNameUsesCanonicalCredential(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)
	cfg.Alias["bankotp"] = []string{"bank"}
	cfg.Alias["gh.otp"] = []string{"ghotp"}
	a := &app.App{Home: home, Config: cfg}
	a.Resolver = resolve.New(cfg, nil, home, func(string) {})

	cases := []struct {
		site login.Site
		want string
	}{
		{login.Site{Credential: "bank"}, "bankotp.otp"},
		{login.Site{Credential: "bankotp"}, "bankotp.otp"},
		{login.Site{Credential: "bank", OTP: "ghotp"}, "gh.otp"},
		{login.Site{Credential: "bank", OTP: "custom.otp"}, "custom.otp"},
	}
	for _, tc := range cases {
		if got := loginOTPEntryName(a, tc.site); got != tc.want {
			t.Errorf("credential %q otp %q -> %q, want %q", tc.site.Credential, tc.site.OTP, got, tc.want)
		}
	}
}

func TestOTPStateKeyFoldsCase(t *testing.T) {
	home := t.TempDir()
	cfg := config.Default(home)
	a := &app.App{Home: home, Config: cfg}
	a.Resolver = resolve.New(cfg, nil, home, func(string) {})
	if got, want := otputil.StateKey(a, "Bank.otp"), otputil.StateKey(a, "bank.OTP"); got != want {
		t.Fatalf("state keys differ: %q vs %q", got, want)
	}
}
