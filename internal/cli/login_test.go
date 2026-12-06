package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/resolve"
)

func loginCLI(t *testing.T, home string) func(args ...string) (int, string) {
	t.Helper()
	t.Setenv("KC_CONFIG", filepath.Join(home, "config.toml"))
	return func(args ...string) (int, string) {
		t.Helper()
		cfg, _, err := config.Load(home)
		if err != nil {
			t.Fatalf("Load: %v", err)
		}
		a := &app.App{Home: home, Config: cfg, ConfigPath: filepath.Join(home, "config.toml")}
		a.Resolver = resolve.New(cfg, nil, home, func(string) {})
		root := newRoot(func(context.Context) (*app.App, error) { return a, nil })
		var buf bytes.Buffer
		root.SetOut(&buf)
		root.SetErr(&buf)
		root.SetArgs(args)
		code := runRoot(root)
		return code, buf.String()
	}
}

func TestLoginApproveSitesDryRunAndRevoke(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)

	code, out := run("login", "approve", "example.com", "--credential", "demo", "--otp", "demo.otp", "--username", "octocat", "--yes")
	if code != 0 {
		t.Fatalf("approve code = %d output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	site, ok := cfg.Login["example.com"]
	if !ok || site.Credential != "demo" || site.OTP != "demo.otp" || site.Username != "octocat" || !site.AutoEnabled() {
		t.Fatalf("site = %+v", site)
	}
	if site.ApprovedAt == "" {
		t.Fatal("approved_at was not recorded")
	}

	code, out = run("login", "sites", "--json")
	if code != 0 {
		t.Fatalf("sites code = %d output = %s", code, out)
	}
	var payload struct {
		V     int `json:"v"`
		Sites []struct {
			Host       string `json:"host"`
			Credential string `json:"credential"`
			OTP        bool   `json:"otp"`
			Username   bool   `json:"username"`
			Auto       bool   `json:"auto"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("sites json: %v (%s)", err, out)
	}
	if payload.V != 1 || len(payload.Sites) != 1 || payload.Sites[0].Host != "example.com" ||
		!payload.Sites[0].OTP || !payload.Sites[0].Username || !payload.Sites[0].Auto {
		t.Fatalf("sites payload = %+v", payload)
	}

	code, out = run("login", "--site", "example.com", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run code = %d output = %s", code, out)
	}
	var plan struct {
		Status     string `json:"status"`
		Site       string `json:"site"`
		Credential string `json:"credential"`
		OTP        bool   `json:"otp"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan json: %v (%s)", err, out)
	}
	if plan.Status != "dry_run" || plan.Site != "example.com" || plan.Credential != "demo" || !plan.OTP {
		t.Fatalf("plan = %+v", plan)
	}

	code, out = run("login", "revoke", "example.com")
	if code != 0 {
		t.Fatalf("revoke code = %d output = %s", code, out)
	}
	cfg, _, err = config.Load(home)
	if err != nil {
		t.Fatalf("Load after revoke: %v", err)
	}
	if len(cfg.Login) != 0 {
		t.Fatalf("revoke left entries: %+v", cfg.Login)
	}
}

func TestLoginUnapprovedSiteNeedsApproval(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	code, out := run("login", "--site", "unknown.example", "--dry-run", "--json")
	if code != 3 {
		t.Fatalf("code = %d, want 3; output = %s", code, out)
	}
	if !bytes.Contains([]byte(out), []byte("needs_approval")) {
		t.Fatalf("output = %s", out)
	}
}

func TestLoginRequiresCDPUnlessDryRun(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	if code, out := run("login", "approve", "example.com", "--credential", "demo", "--yes"); code != 0 {
		t.Fatalf("approve code = %d output = %s", code, out)
	}
	code, out := run("login", "--site", "example.com")
	if code != 64 {
		t.Fatalf("code = %d, want 64; output = %s", code, out)
	}
}

func TestLoginApproveWithoutTerminalNeedsYes(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	code, out := run("login", "approve", "example.com", "--credential", "demo")
	if code != 64 {
		t.Fatalf("code = %d, want 64; output = %s", code, out)
	}
	if bytes.Contains([]byte(out), []byte("approved")) {
		t.Fatalf("unapproved command printed success: %s", out)
	}
}

func TestLoginApproveRequiresForceToChange(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	if code, out := run("login", "approve", "example.com", "--credential", "demo", "--no-auto", "--yes"); code != 0 {
		t.Fatalf("first approve code = %d output = %s", code, out)
	}
	if code, out := run("login", "approve", "example.com", "--credential", "other", "--yes"); code != 64 {
		t.Fatalf("re-approve without --force code = %d, want 64; output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Login["example.com"].Credential != "demo" {
		t.Fatalf("a rejected re-approve changed the entry: %+v", cfg.Login["example.com"])
	}

	if code, out := run("login", "approve", "example.com", "--credential", "other", "--force", "--yes"); code != 0 {
		t.Fatalf("forced approve code = %d output = %s", code, out)
	}
	cfg, _, err = config.Load(home)
	if err != nil {
		t.Fatalf("Load after force: %v", err)
	}
	entry := cfg.Login["example.com"]
	if entry.Credential != "other" {
		t.Fatalf("credential = %q", entry.Credential)
	}
	if entry.AutoEnabled() {
		t.Fatal("--force without --no-auto reset auto=false")
	}
}

func TestLoginApproveAddsOTPPathWithoutForce(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	if code, out := run("login", "approve", "example.com", "--credential", "demo", "--no-auto", "--yes"); code != 0 {
		t.Fatalf("first approve code = %d output = %s", code, out)
	}
	code, out := run("login", "approve", "example.com", "--credential", "demo",
		"--otp-path", "More options", "--otp-path", "Authenticator app", "--yes")
	if code != 0 {
		t.Fatalf("re-approve code = %d output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	entry := cfg.Login["example.com"]
	if len(entry.OTPPath) != 2 || entry.OTPPath[0] != "More options" || entry.OTPPath[1] != "Authenticator app" {
		t.Fatalf("otp_path = %v", entry.OTPPath)
	}
	if entry.AutoEnabled() {
		t.Fatal("re-approve reset auto=false")
	}
	if code, out := run("login", "approve", "example.com", "--credential", "demo", "--otp-path", "", "--yes"); code != 64 {
		t.Fatalf("empty otp-path step code = %d, want 64; output = %s", code, out)
	}
}

func TestLoginApproveTwoAccountsOnOneSite(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	if code, out := run("login", "approve", "google.com", "--credential", "google-a", "--account", "alpachacao", "--username", "alpachacao@gmail.com", "--yes"); code != 0 {
		t.Fatalf("approve a code = %d output = %s", code, out)
	}
	if code, out := run("login", "approve", "google.com", "--credential", "google-b", "--account", "camem2442", "--username", "camem2442@gmail.com", "--yes"); code != 0 {
		t.Fatalf("approve b code = %d output = %s", code, out)
	}
	if code, out := run("login", "approve", "google.com", "--credential", "google-default", "--yes"); code != 0 {
		t.Fatalf("approve default code = %d output = %s", code, out)
	}

	code, out := run("login", "sites", "--json")
	if code != 0 {
		t.Fatalf("sites code = %d output = %s", code, out)
	}
	var payload struct {
		Sites []struct {
			Host    string `json:"host"`
			Account string `json:"account"`
		} `json:"sites"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("sites json: %v (%s)", err, out)
	}
	seen := map[string]string{}
	for _, s := range payload.Sites {
		seen[s.Account] = s.Host
	}
	if len(payload.Sites) != 3 || seen["alpachacao"] != "google.com" || seen["camem2442"] != "google.com" || seen[""] != "google.com" {
		t.Fatalf("sites = %+v", payload.Sites)
	}

	code, out = run("login", "--site", "google.com", "--account", "alpachacao", "--dry-run", "--json")
	if code != 0 {
		t.Fatalf("dry-run account code = %d output = %s", code, out)
	}
	var plan struct {
		Status  string `json:"status"`
		Account string `json:"account"`
	}
	if err := json.Unmarshal([]byte(out), &plan); err != nil {
		t.Fatalf("plan json: %v (%s)", err, out)
	}
	if plan.Status != "dry_run" || plan.Account != "alpachacao" {
		t.Fatalf("plan = %+v", plan)
	}

	if code, out := run("login", "revoke", "google.com", "--account", "alpachacao"); code != 0 {
		t.Fatalf("revoke account code = %d output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := cfg.Login["google.com#alpachacao"]; ok {
		t.Fatal("revoked account still present")
	}
	if _, ok := cfg.Login["google.com#camem2442"]; !ok {
		t.Fatal("revoke removed another account")
	}
	if _, ok := cfg.Login["google.com"]; !ok {
		t.Fatal("revoke removed the default approval")
	}
	if code, out := run("login", "approve", "google.com", "--credential", "x", "--account", "bad label", "--yes"); code != 64 {
		t.Fatalf("bad account code = %d, want 64; output = %s", code, out)
	}
}

func TestLoginStatusChecksApprovalBeforeConnecting(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	code, out := run("login", "status", "--site", "example.com",
		"--cdp", "ws://127.0.0.1:9222/devtools/page/X", "--json")
	if code != 3 {
		t.Fatalf("code = %d, want 3; output = %s", code, out)
	}
	if !bytes.Contains([]byte(out), []byte("needs_approval")) {
		t.Fatalf("output = %s", out)
	}
}

func TestLoginStatusRequiresCDP(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	if code, out := run("login", "approve", "example.com", "--credential", "demo", "--yes"); code != 0 {
		t.Fatalf("approve code = %d output = %s", code, out)
	}
	code, out := run("login", "status", "--site", "example.com")
	if code != 64 {
		t.Fatalf("code = %d, want 64; output = %s", code, out)
	}
}
