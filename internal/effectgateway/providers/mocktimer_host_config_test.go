package providers

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLoadMockTimerVersionPortFactoryRejectsUnsafeHostConfig(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(base, "host")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	write := func(name, contents string, mode os.FileMode) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(contents), mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
		return path
	}
	readToken := write("read-token", "synthetic-read-fixture\n", 0o600)
	writeToken := write("write-token", "synthetic-write-fixture\n", 0o600)
	wrangler := write("wrangler", "#!/bin/sh\nexit 0\n", 0o700)
	rawWrangler, err := os.ReadFile(wrangler)
	if err != nil {
		t.Fatal(err)
	}
	wranglerPin := fmt.Sprintf("%x", sha256.Sum256(rawWrangler))
	configPath := write("wrangler.json", "{}\n", 0o600)
	custody := filepath.Join(dir, "custody.json")
	work := filepath.Join(dir, "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	valid := map[string]any{
		"v": 1, "read_token_file": readToken, "write_token_file": writeToken,
		"original_custody_file": custody, "wrangler_path": wrangler,
		"wrangler_sha256": wranglerPin, "config_path": configPath,
		"work_directory": work, "env": []any{"PATH=/usr/bin:/bin", "CI=1"},
	}
	mutate := func(name string, change func(map[string]any)) {
		t.Run(name, func(t *testing.T) {
			value := make(map[string]any, len(valid))
			for key, item := range valid {
				value[key] = item
			}
			change(value)
			raw, err := json.Marshal(value)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(dir, "config-"+strings.NewReplacer("/", "_", " ", "_").Replace(name)+".json")
			if err := os.WriteFile(path, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := LoadMockTimerVersionPortFactory(path); err == nil {
				t.Fatal("unsafe MockTimer host config accepted")
			} else if strings.Contains(err.Error(), dir) {
				t.Fatalf("host config error leaked a path: %v", err)
			}
		})
	}
	// The base config itself is safe through parsing; it fails only because the
	// custody index is missing, proving the table below reaches its mutation.
	if _, err := LoadMockTimerVersionPortFactory(write("base.json", mustJSON(t, valid), 0o600)); err == nil {
		t.Fatal("missing custody index accepted")
	}
	mutate("wrong version", func(v map[string]any) { v["v"] = 2 })
	mutate("unknown field", func(v map[string]any) { v["unexpected"] = true })
	mutate("relative token path", func(v map[string]any) { v["read_token_file"] = "read-token" })
	mutate("bad wrangler pin", func(v map[string]any) { v["wrangler_sha256"] = strings.Repeat("0", 63) })
	mutate("missing token file", func(v map[string]any) { v["write_token_file"] = filepath.Join(dir, "missing") })
	mutate("credential in env", func(v map[string]any) {
		v["env"] = []any{"CLOUDFLARE_API_TOKEN=unsafe"}
	})
	mutate("account in env", func(v map[string]any) {
		v["env"] = []any{"CLOUDFLARE_ACCOUNT_ID=" + strings.Repeat("a", 32)}
	})
	mutate("duplicate env key", func(v map[string]any) {
		v["env"] = []any{"PATH=/usr/bin", "PATH=/bin"}
	})
	mutate("newline env value", func(v map[string]any) {
		v["env"] = []any{"HOME=/tmp\nEVIL=1"}
	})
	mutate("null env", func(v map[string]any) { v["env"] = nil })
	mutate("missing config field", func(v map[string]any) { delete(v, "config_path") })
	mutate("symlink wrangler", func(v map[string]any) {
		link := filepath.Join(dir, "wrangler-link")
		_ = os.Remove(link)
		if err := os.Symlink(wrangler, link); err != nil {
			t.Fatal(err)
		}
		v["wrangler_path"] = link
	})
	mutate("same read and write token", func(v map[string]any) {
		same := filepath.Join(dir, "same-token")
		if err := os.WriteFile(same, []byte("synthetic-same-fixture\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		v["read_token_file"], v["write_token_file"] = same, same
	})
	path := write("unsafe-perms.json", mustJSON(t, valid), 0o600)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadMockTimerVersionPortFactory(path); err == nil {
		t.Fatal("group-readable host config accepted")
	}
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
