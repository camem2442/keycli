package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/resolve"
)

// stubStore is a local backend for root-level contract tests. It never
// touches the user's store and holds only synthetic values.
type stubStore struct {
	values map[string][]byte
	items  []backend.Item
}

func (s *stubStore) InstanceName() string { return "stub" }
func (s *stubStore) Kind() string         { return "stub" }
func (s *stubStore) Caps() backend.Capabilities {
	return backend.Capabilities{CanWrite: true, CanList: true}
}
func (s *stubStore) Available(context.Context) (bool, string, error) { return true, "", nil }
func (s *stubStore) Get(_ context.Context, name string) ([]byte, error) {
	if v, ok := s.values[name]; ok {
		return v, nil
	}
	return nil, os.ErrNotExist
}
func (s *stubStore) List(context.Context) ([]backend.Item, error) { return s.items, nil }
func (s *stubStore) Set(context.Context, string, []byte, backend.Meta) error {
	return nil
}
func (s *stubStore) Delete(context.Context, string) error { return nil }

// policyApp builds the real resolver chain (including policy middleware) over
// the stub backend, with a deny rule for "blocked".
func policyApp(t *testing.T) *app.App {
	t.Helper()
	t.Setenv("KC_AGENT", "ci")
	home := t.TempDir()
	cfg := config.Default(home)
	cfg.Middleware = []string{"policy"}
	cfg.Policy.Agent = map[string]config.PolicyAgentSettings{
		"ci": {Allow: []string{"*"}, Deny: []string{"blocked"}},
	}
	store := &stubStore{
		values: map[string][]byte{
			"allowed": []byte("synthetic-value"),
			"blocked": []byte("synthetic-blocked"),
		},
		items: []backend.Item{{Name: "allowed"}, {Name: "blocked"}},
	}
	a := &app.App{Home: home, Config: cfg, ConfigPath: filepath.Join(home, "config.toml")}
	a.Resolver = resolve.New(cfg, []backend.Backend{store}, home, func(string) {})
	return a
}

// runCaptured runs the assembled root and captures the command's direct
// os.Stdout/os.Stderr writes, which the secret commands use.
func runCaptured(t *testing.T, a *app.App, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	rOut, wOut, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	rErr, wErr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = wOut, wErr

	var outBuf, errBuf bytes.Buffer
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); _, _ = io.Copy(&outBuf, rOut) }()
	go func() { defer wg.Done(); _, _ = io.Copy(&errBuf, rErr) }()

	root := newRoot(func(context.Context) (*app.App, error) { return a, nil })
	root.SetArgs(args)
	code := runRoot(root)

	_ = wOut.Close()
	_ = wErr.Close()
	wg.Wait()
	os.Stdout, os.Stderr = oldOut, oldErr
	_ = rOut.Close()
	_ = rErr.Close()
	return code, outBuf.String(), errBuf.String()
}

func TestRootGetHonorsAgentPolicy(t *testing.T) {
	a := policyApp(t)

	code, out, errOut := runCaptured(t, a, "get", "allowed")
	if code != 0 || out != "synthetic-value\n" {
		t.Fatalf("allowed exit=%d stdout=%q stderr=%q", code, out, errOut)
	}

	code, out, errOut = runCaptured(t, a, "get", "blocked")
	if code != 5 {
		t.Fatalf("blocked exit=%d, want denied(5): stdout=%q stderr=%q", code, out, errOut)
	}
	if out != "" {
		t.Fatalf("denied read wrote to stdout: %q", out)
	}
	if !strings.Contains(errOut, "정책에 의해") {
		t.Fatalf("denied message missing: %q", errOut)
	}
}

func TestRootGetFlagParsing(t *testing.T) {
	a := policyApp(t)
	code, out, errOut := runCaptured(t, a, "get", "allowed", "--no-newline")
	if code != 0 || out != "synthetic-value" {
		t.Fatalf("exit=%d stdout=%q stderr=%q", code, out, errOut)
	}
}

func TestRootLSJSONAndPolicyFlags(t *testing.T) {
	a := policyApp(t)

	code, out, errOut := runCaptured(t, a, "ls", "--json")
	if code != 0 {
		t.Fatalf("ls --json exit=%d stderr=%q", code, errOut)
	}
	var payload struct {
		V     int                `json:"v"`
		Items []resolve.ListItem `json:"items"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("ls --json output: %v\n%s", err, out)
	}
	if payload.V != 1 || len(payload.Items) != 2 {
		t.Fatalf("payload = %+v", payload)
	}
	denied := false
	for _, it := range payload.Items {
		if it.Name == "blocked" {
			denied = it.PolicyDenied
		}
	}
	if !denied {
		t.Fatalf("blocked item not marked policy_denied: %+v", payload.Items)
	}

	code, out, _ = runCaptured(t, a, "ls")
	if code != 0 {
		t.Fatalf("ls exit=%d", code)
	}
	if strings.Contains(out, "blocked") || !strings.Contains(out, "allowed") {
		t.Fatalf("default ls should hide denied names: %q", out)
	}

	code, out, _ = runCaptured(t, a, "ls", "--all")
	if code != 0 || !strings.Contains(out, "blocked") {
		t.Fatalf("ls --all exit=%d output=%q", code, out)
	}
}

func TestRootSecretCommandsAreRegistered(t *testing.T) {
	a := policyApp(t)
	for _, name := range []string{"ls", "get", "set", "exec", "cp", "rm"} {
		code, out, errOut := runCaptured(t, a, name, "--help")
		if code != 0 {
			t.Fatalf("%s --help exit=%d stderr=%q", name, code, errOut)
		}
		if !strings.Contains(out, "kc "+name) {
			t.Fatalf("%s help missing root usage: %q", name, out)
		}
	}
}
