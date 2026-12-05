package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/resolve"
)

func TestSetupGitRerunDoesNotRewriteConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("KC_BIN", "/usr/local/bin/kc")
	gitConfig := filepath.Join(home, "gitconfig")
	t.Setenv("GIT_CONFIG_GLOBAL", gitConfig)
	path := filepath.Join(home, "config.toml")
	t.Setenv("KC_CONFIG", path)

	// The host is already recorded, so setup-git has nothing to add. The
	// comment marks bytes that a rewrite through the Go struct would drop.
	original := "# hand-written note\n[git.\"github.com\"]\n  secret = \"github\"\n  username = \"git\"\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	a := &app.App{Home: home, Config: cfg, ConfigPath: path}
	a.Resolver = resolve.New(cfg, nil, home, func(string) {})

	root := newRoot(func(context.Context) (*app.App, error) { return a, nil })
	var buf bytes.Buffer
	root.SetOut(&buf)
	root.SetErr(&buf)
	root.SetArgs([]string{"setup-git"})
	if code := runRoot(root); code != 0 {
		t.Fatalf("setup-git exit=%d output=%s", code, buf.String())
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("setup-git rewrote an unchanged config:\n--- before\n%s\n--- after\n%s", original, got)
	}
}
