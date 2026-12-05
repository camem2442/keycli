package config

import (
	"path/filepath"
	"testing"
)

func TestPasskeySiteAutoDefaultsTrue(t *testing.T) {
	if !(PasskeySite{}).AutoEnabled() {
		t.Fatal("a nil Auto must default to enabled")
	}
	no := false
	if (PasskeySite{Auto: &no}).AutoEnabled() {
		t.Fatal("Auto=false must disable automatic signing")
	}
}

func TestPasskeyConfigRoundTrip(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".config", "kc", "config.toml")
	auto := false
	cfg := Default(home)
	cfg.Passkey = map[string]PasskeySite{
		"github.com": {
			Origin:     "https://github.com",
			UserName:   "octocat",
			ApprovedAt: "2026-12-05T00:00:00Z",
			Auto:       &auto,
		},
	}
	if err := Save(path, cfg); err != nil {
		t.Fatal(err)
	}
	loaded, _, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	site, ok := loaded.Passkey["github.com"]
	if !ok {
		t.Fatal("passkey approval was not persisted")
	}
	if site.Origin != "https://github.com" || site.UserName != "octocat" {
		t.Fatalf("unexpected entry: %+v", site)
	}
	if site.AutoEnabled() {
		t.Fatal("Auto=false was not persisted")
	}
}
