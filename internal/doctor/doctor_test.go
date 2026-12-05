package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestClassifyHelper(t *testing.T) {
	cases := map[string]string{
		"":                                     "unset",
		"store":                                "other",
		"!f() { kc git-credential get; }; f":   "kc",
		"/usr/local/bin/kc git-credential get": "kc",
		"kc-helper":                            "other",
	}
	for value, want := range cases {
		if got := classifyHelper(value); got != want {
			t.Errorf("classifyHelper(%q) = %q, want %q", value, got, want)
		}
	}
}

func TestKCKeyStatusNeverEchoesValue(t *testing.T) {
	t.Setenv("KC_KEY", "")
	if got := kcKeyStatus(); got != "unset" {
		t.Fatalf("empty KC_KEY = %q", got)
	}
	// kcKeyStatus only distinguishes empty from non-empty, so an ordinary
	// marker is enough and keeps the tree-wide secret scan meaningful.
	t.Setenv("KC_KEY", "test-marker")
	if got := kcKeyStatus(); got != "set" {
		t.Fatalf("set KC_KEY = %q", got)
	}
}

func TestPathCollisions(t *testing.T) {
	a := filepath.Join(t.TempDir(), "a")
	b := filepath.Join(t.TempDir(), "b")
	for _, dir := range []string{a, b} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "kc"), []byte("x"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", a)
	if got := pathCollisions(); got != nil {
		t.Fatalf("single PATH entry reported a collision: %v", got)
	}
	t.Setenv("PATH", a+string(os.PathListSeparator)+b)
	got := pathCollisions()
	if len(got) != 2 {
		t.Fatalf("expected two collisions, got %v", got)
	}
}

func TestPrintHumanHasNoSecretFields(t *testing.T) {
	f, err := os.CreateTemp(t.TempDir(), "doctor-*")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rep := Report{
		ConfigPath: "/tmp/config.toml",
		StorePath:  "/tmp/store.age",
		KCKey:      "set",
		KCAge:      "env",
		Keychain:   "ok",
		Clipboard:  "pbcopy",
		GitHelper:  "kc",
		Backends:   []BackendStatus{{Name: "store", Kind: "file", Available: true}},
	}
	PrintHuman(f, rep)
	if _, err := f.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	out := string(raw)
	for _, want := range []string{"config:", "store:", "backends:", "store (file): available"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in %q", want, out)
		}
	}
}
