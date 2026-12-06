package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoginSiteRoundTrip(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	t.Setenv("KC_CONFIG", path)
	yes := true
	no := false
	c := Config{
		Login: map[string]LoginSite{
			"github.com": {
				Credential: "gh-login",
				OTP:        "gh-login.otp",
				Origin:     "https://github.com",
				Username:   "octocat",
				ApprovedAt: "2026-12-05T00:00:00Z",
				Auto:       &yes,
				OTPPath:    []string{"More options", "Authenticator app"},
			},
			"example.com": {
				Credential: "demo",
				ApprovedAt: "2026-12-05T00:00:00Z",
				Auto:       &no,
			},
		},
	}
	if err := Save(path, c); err != nil {
		t.Fatalf("Save: %v", err)
	}
	got, _, err := Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if !got.LoginEnabled() {
		t.Fatal("login entries not loaded")
	}
	gh := got.Login["github.com"]
	if gh.Credential != "gh-login" || gh.OTP != "gh-login.otp" || !gh.AutoEnabled() {
		t.Fatalf("github entry = %+v", gh)
	}
	if len(gh.OTPPath) != 2 || gh.OTPPath[0] != "More options" || gh.OTPPath[1] != "Authenticator app" {
		t.Fatalf("github otp_path = %v", gh.OTPPath)
	}
	ex := got.Login["example.com"]
	if ex.AutoEnabled() {
		t.Fatalf("example entry should require approval: %+v", ex)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("config file: %v", err)
	}
}

func TestLoginAutoDefaultsToTrue(t *testing.T) {
	var s LoginSite
	if !s.AutoEnabled() {
		t.Fatal("nil Auto must default to true")
	}
	f := false
	s.Auto = &f
	if s.AutoEnabled() {
		t.Fatal("explicit false must disable auto")
	}
}

func TestLoginKeysAreNormalizedOnLoad(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	t.Setenv("KC_CONFIG", path)
	raw := "[login.\"Example.COM\"]\ncredential = \"demo\"\napproved_at = \"2026-12-05T00:00:00Z\"\n"
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := cfg.Login["example.com"]; !ok {
		t.Fatalf("login keys were not normalized: %+v", cfg.Login)
	}
}
