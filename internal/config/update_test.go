package config

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func updateHome(t *testing.T) (string, string) {
	t.Helper()
	home := t.TempDir()
	path := filepath.Join(home, "config.toml")
	t.Setenv("KC_CONFIG", path)
	return home, path
}

func TestUpdateMergesWithCurrentFile(t *testing.T) {
	home, _ := updateHome(t)
	if _, err := Update(home, func(c *Config) error {
		c.Login = map[string]LoginSite{
			"github.com": {Credential: "gh", Origin: "https://github.com"},
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	// A second writer that never loaded the first entry must still merge.
	got, err := Update(home, func(c *Config) error {
		c.Login["gitlab.com"] = LoginSite{Credential: "gl", Origin: "https://gitlab.com"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Login["github.com"]; !ok {
		t.Fatalf("stale writer dropped github.com: %+v", got.Login)
	}
	if _, ok := got.Login["gitlab.com"]; !ok {
		t.Fatalf("gitlab.com missing: %+v", got.Login)
	}
}

func TestUpdateDoesNotWriteOnError(t *testing.T) {
	home, path := updateHome(t)
	if _, err := Update(home, func(c *Config) error {
		c.Login = map[string]LoginSite{"github.com": {Credential: "gh", Origin: "https://github.com"}}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before, _, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	if _, err := Update(home, func(c *Config) error {
		c.Login["gitlab.com"] = LoginSite{Credential: "gl", Origin: "https://gitlab.com"}
		return boom
	}); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	after, _, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := after.Login["gitlab.com"]; ok {
		t.Fatalf("failed update was written to %s", path)
	}
	if len(after.Login) != len(before.Login) {
		t.Fatalf("failed update changed login: before=%d after=%d", len(before.Login), len(after.Login))
	}
}

func TestUpdateNoChangeKeepsFileBytes(t *testing.T) {
	home, path := updateHome(t)
	original := "# hand-written note\n[login.\"github.com\"]\n  credential = \"gh\"\n  origin = \"https://github.com\"\n"
	if err := os.WriteFile(path, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(home, func(c *Config) error {
		return ErrNoChange
	}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != original {
		t.Fatalf("unchanged update rewrote the file:\n%s", got)
	}
}

func TestUpdateSerializesConcurrentWriters(t *testing.T) {
	home, _ := updateHome(t)
	const writers = 8
	var wg sync.WaitGroup
	errs := make(chan error, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			host := fmt.Sprintf("site%d.example", i)
			_, err := Update(home, func(c *Config) error {
				if c.Login == nil {
					c.Login = map[string]LoginSite{}
				}
				c.Login[host] = LoginSite{Credential: host, Origin: "https://" + host}
				return nil
			})
			errs <- err
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	got, _, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Login) != writers {
		t.Fatalf("lost updates: got %d of %d entries: %+v", len(got.Login), writers, got.Login)
	}
}
