package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/kcerrors"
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
	if code, out := run("login", "approve", "google.com", "--credential", "google-a", "--account", "alice", "--username", "alice@example.com", "--yes"); code != 0 {
		t.Fatalf("approve a code = %d output = %s", code, out)
	}
	if code, out := run("login", "approve", "google.com", "--credential", "google-b", "--account", "bob", "--username", "bob@example.com", "--yes"); code != 0 {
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
	if len(payload.Sites) != 3 || seen["alice"] != "google.com" || seen["bob"] != "google.com" || seen[""] != "google.com" {
		t.Fatalf("sites = %+v", payload.Sites)
	}

	code, out = run("login", "--site", "google.com", "--account", "alice", "--dry-run", "--json")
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
	if plan.Status != "dry_run" || plan.Account != "alice" {
		t.Fatalf("plan = %+v", plan)
	}

	if code, out := run("login", "revoke", "google.com", "--account", "alice"); code != 0 {
		t.Fatalf("revoke account code = %d output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if _, ok := cfg.Login["google.com#alice"]; ok {
		t.Fatal("revoked account still present")
	}
	if _, ok := cfg.Login["google.com#bob"]; !ok {
		t.Fatal("revoke removed another account")
	}
	if _, ok := cfg.Login["google.com"]; !ok {
		t.Fatal("revoke removed the default approval")
	}
	if code, out := run("login", "approve", "google.com", "--credential", "x", "--account", "bad label", "--yes"); code != 64 {
		t.Fatalf("bad account code = %d, want 64; output = %s", code, out)
	}
}

func TestOTPLookupStatusSeparatesMissingFromBroken(t *testing.T) {
	// otp_missing is a human handoff; a broken or denied read is a defect.
	// The login log records which one happened, without a value.
	if got := otpLookupStatus(nil); got != "ok" {
		t.Fatalf("ok lookup = %q", got)
	}
	if got := otpLookupStatus(fmt.Errorf("%w: demo.otp", kcerrors.ErrNotFound)); got != "missing" {
		t.Fatalf("missing lookup = %q", got)
	}
	if got := otpLookupStatus(fmt.Errorf("%w: demo.otp", kcerrors.ErrDenied)); got != "lookup_failed" {
		t.Fatalf("denied lookup = %q", got)
	}
}

func TestLoginApproveRecordsTheMethodPickerStep(t *testing.T) {
	home := t.TempDir()
	run := loginCLI(t, home)
	code, out := run("login", "approve", "google.com", "--credential", "demo",
		"--otp", "demo.otp", "--otp-after", "Google OTP 앱에서 인증 코드 받기", "--yes")
	if code != 0 {
		t.Fatalf("approve code = %d output = %s", code, out)
	}
	cfg, _, err := config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	site := cfg.Login["google.com"]
	if len(site.OTPAfter) != 1 || site.OTPAfter[0] != "Google OTP 앱에서 인증 코드 받기" {
		t.Fatalf("otp_after = %v", site.OTPAfter)
	}
	// A later approval that only changes the username keeps the recorded step.
	if code, out := run("login", "approve", "google.com", "--credential", "demo",
		"--username", "octocat@example.invalid", "--yes"); code != 0 {
		t.Fatalf("re-approve code = %d output = %s", code, out)
	}
	cfg, _, err = config.Load(home)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(cfg.Login["google.com"].OTPAfter) != 1 {
		t.Fatalf("otp_after was dropped: %v", cfg.Login["google.com"].OTPAfter)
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

func TestIdentifierOnlyRequiresApprovedTargetAndNoOverrides(t *testing.T) {
	run := loginCLI(t, t.TempDir())
	if c, _ := run("login", "approve", "example.com", "--credential", "demo", "--origin", "https://example.com", "--username", "octocat", "--yes"); c != 0 {
		t.Fatal("approval failed")
	}
	base := []string{"login", "--identifier-only", "--site", "example.com", "--json"}
	if c, out := run(append(base, "--dry-run")...); c != 0 || strings.Contains(out, "octocat") {
		t.Fatal("plan failure or identifier disclosure")
	}
	for _, flags := range [][]string{{"--cdp", "http://127.0.0.1:9222"}, {"--dry-run", "--username", "other"}, {"--dry-run", "--otp", "other"}, {"--dry-run", "--allow-http"}} {
		if c, _ := run(append(base, flags...)...); c == 0 {
			t.Error("accepted override or missing page binding")
		}
	}
}
