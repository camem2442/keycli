package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSaveIsAtomicAndPrivate(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "kc", "config.toml")
	c := Config{
		Login: map[string]LoginSite{
			"github.com": {Credential: "gh-login", Origin: "https://github.com"},
		},
	}
	if err := Save(path, c); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "[login.") || !strings.Contains(string(raw), "gh-login") {
		t.Fatalf("config content missing login section: %q", raw)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", info.Mode().Perm())
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, "kc", ".config.toml-*.tmp"))
	if len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}
