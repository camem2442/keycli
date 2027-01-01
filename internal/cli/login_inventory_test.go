package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/resolve"
)

// inventoryApp builds an app whose store holds only the entries named in
// values, plus a login log with the given lines. Nothing touches the user's
// store or log.
func inventoryApp(t *testing.T, values map[string][]byte, logLines []string) *app.App {
	t.Helper()
	t.Setenv("KC_AGENT", "ci")
	home := t.TempDir()
	cfg := config.Default(home)
	items := make([]backend.Item, 0, len(values))
	for name := range values {
		items = append(items, backend.Item{Name: name})
	}
	store := &stubStore{values: values, items: items}
	a := &app.App{Home: home, Config: cfg, ConfigPath: filepath.Join(home, "config.toml")}
	a.Resolver = resolve.New(cfg, []backend.Backend{store}, home, func(string) {})
	if len(logLines) > 0 {
		dir := filepath.Join(home, ".kc")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		body := strings.Join(logLines, "\n") + "\n"
		if err := os.WriteFile(filepath.Join(dir, "login.log"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return a
}

func TestSitesCheckReportsDanglingReferences(t *testing.T) {
	a := inventoryApp(t, map[string][]byte{
		"cred-ok":     []byte("synthetic"),
		"cred-ok.otp": []byte("JBSWY3DPEHPK3PXP"),
	}, nil)
	auto := true
	a.Config.Login = map[string]config.LoginSite{
		"ok.com": {
			Credential: "cred-ok", OTP: "cred-ok.otp", Origin: "https://ok.com", Auto: &auto,
		},
		"broken.com#two": {
			Credential: "cred-missing", Origin: "https://broken.com", Auto: &auto,
			OTPAfter: []string{"Use a code"},
		},
	}

	code, out, errOut := runCaptured(t, a, "login", "sites", "--check", "--json")
	if code == 0 {
		t.Fatalf("dangling references returned exit 0: %s", out)
	}
	var payload struct {
		Sites []struct {
			Host            string `json:"host"`
			CredentialState string `json:"credential_state"`
			OTPState        string `json:"otp_state"`
			OTPName         string `json:"otp_name"`
		} `json:"sites"`
		Issues []struct {
			Site string `json:"site"`
			Kind string `json:"kind"`
		} `json:"issues"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("sites --json is not JSON: %v\n%s", err, out)
	}
	kinds := map[string]string{}
	for _, it := range payload.Issues {
		kinds[it.Kind] = it.Site
	}
	for _, want := range []string{"credential_missing", "otp_after_without_otp"} {
		if _, ok := kinds[want]; !ok {
			t.Fatalf("missing issue %q in %v", want, kinds)
		}
	}
	for _, row := range payload.Sites {
		if row.Host == "ok.com" && row.CredentialState != "ok" {
			t.Fatalf("ok.com credential reported %q", row.CredentialState)
		}
	}
	if strings.Contains(out, "JBSWY3DPEHPK3PXP") {
		t.Fatal("sites output leaked an OTP seed")
	}
	if !strings.Contains(errOut, "cannot be resolved") {
		t.Fatalf("stderr does not explain the failure: %q", errOut)
	}
}

func TestInventoryJoinsApprovalsWithTheLastRun(t *testing.T) {
	now := time.Now().UTC()
	a := inventoryApp(t, map[string][]byte{
		"cred-ok": []byte("synthetic"),
	}, []string{
		`{"ts":"` + now.Add(-2*time.Hour).Format(time.RFC3339) + `","event":"login.fill","site":"ok.com","status":"ok"}`,
		`{"ts":"` + now.Add(-3*time.Hour).Format(time.RFC3339) + `","event":"login.fill","site":"blocked.com","status":"needs_user","reason":"captcha"}`,
	})
	auto := true
	a.Config.Login = map[string]config.LoginSite{
		"ok.com":      {Credential: "cred-ok", Origin: "https://ok.com", Auto: &auto},
		"blocked.com": {Credential: "cred-ok", Origin: "https://blocked.com", Auto: &auto},
		"never.com":   {Credential: "cred-ok", Origin: "https://never.com", Auto: &auto},
	}

	code, out, errOut := runCaptured(t, a, "login", "inventory", "--json")
	if code != 0 {
		t.Fatalf("inventory exit=%d stderr=%q", code, errOut)
	}
	var payload struct {
		Sites []struct {
			Host  string `json:"host"`
			State string `json:"state"`
			Last  *struct {
				AgeSeconds *int64 `json:"age_seconds"`
			} `json:"last"`
			Needs []string `json:"needs"`
		} `json:"sites"`
		Counts map[string]int `json:"counts"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("inventory --json is not JSON: %v\n%s", err, out)
	}
	byHost := map[string]string{}
	needs := map[string][]string{}
	for _, row := range payload.Sites {
		byHost[row.Host] = row.State
		needs[row.Host] = row.Needs
	}
	want := map[string]string{"ok.com": "signed_in", "blocked.com": "blocked", "never.com": "no_history"}
	for host, state := range want {
		if byHost[host] != state {
			t.Fatalf("%s state = %q, want %q (all: %v)", host, byHost[host], state, byHost)
		}
	}
	if len(needs["blocked.com"]) == 0 || !strings.Contains(needs["blocked.com"][0], "CAPTCHA") {
		t.Fatalf("captcha row needs no human step: %v", needs["blocked.com"])
	}
	if len(needs["ok.com"]) != 0 {
		t.Fatalf("signed-in row asked for action: %v", needs["ok.com"])
	}
	if strings.Contains(out, "synthetic") {
		t.Fatal("inventory output leaked a stored value")
	}
}

func TestInventoryCheckFailsWhenAPersonIsNeeded(t *testing.T) {
	a := inventoryApp(t, map[string][]byte{
		"cred-ok": []byte("synthetic"),
	}, nil)
	auto := true
	a.Config.Login = map[string]config.LoginSite{
		"missing.com": {Credential: "cred-gone", Origin: "https://missing.com", Auto: &auto},
	}
	code, out, _ := runCaptured(t, a, "login", "inventory", "--check")
	if code == 0 {
		t.Fatalf("a dangling credential passed --check: %s", out)
	}
	if !strings.Contains(out, "restore it or revoke") {
		t.Fatalf("missing credential has no action: %s", out)
	}
}

func TestInventoryLiveProbeNeedsOneSite(t *testing.T) {
	a := inventoryApp(t, map[string][]byte{"cred-ok": []byte("synthetic")}, nil)
	auto := true
	a.Config.Login = map[string]config.LoginSite{
		"one.com": {Credential: "cred-ok", Origin: "https://one.com", Auto: &auto},
		"two.com": {Credential: "cred-ok", Origin: "https://two.com", Auto: &auto},
	}
	code, _, errOut := runCaptured(t, a, "login", "inventory", "--cdp", "ws://127.0.0.1:1/devtools/page/X")
	if code == 0 || !strings.Contains(errOut, "--site") {
		t.Fatalf("--cdp without --site exit=%d stderr=%q", code, errOut)
	}
}

func TestApprovalSiteCarriesEveryObservationField(t *testing.T) {
	// `kc login status` forgot to pass the approved session hosts, so a provider
	// that moves the signed-in page to another domain still reported
	// origin_mismatch even though the approval named that host.
	auto := true
	approval := config.LoginSite{
		Origin:       "https://login.example.test",
		SessionHosts: []string{"console.example.test"},
		Auto:         &auto,
	}
	got := approvalSite("example.test", "work", approval)
	if got.Host != "example.test" || got.Account != "work" {
		t.Fatalf("site identity lost: %+v", got)
	}
	if got.Origin != approval.Origin {
		t.Fatalf("origin = %q, want %q", got.Origin, approval.Origin)
	}
	if len(got.SessionHosts) != 1 || got.SessionHosts[0] != "console.example.test" {
		t.Fatalf("session hosts = %v, want the approved host", got.SessionHosts)
	}
}

func TestRejectedFillSurvivesStatusReads(t *testing.T) {
	const rejection = `{"event":"login.fill","site":"example.com","credential":"example","status":"rejected","reason":"login_error"}`
	const observation = `{"event":"login.status","site":"example.com","credential":"example","status":"signed_out"}`
	for _, tc := range []struct{ middle, want string }{
		{`{"event":"login.status","site":"other.com","status":"signed_in"}`, "rejected"},
		{`{"event":"login.identifier","site":"example.com","status":"identifier_entered"}`, "rejected"},
		{`{"event":"login.status","site":"example.com","status":"signed_in"}`, "expired"},
		{`{"event":"login.fill","site":"example.com","credential":"different","status":"rejected"}`, "expired"},
	} {
		a := inventoryApp(t, map[string][]byte{"example": []byte("synthetic")}, []string{rejection, tc.middle, observation})
		a.Config.Login = map[string]config.LoginSite{"example.com": {Credential: "example", Origin: "https://example.com"}}
		code, out, _ := runCaptured(t, a, "login", "inventory", "--json")
		var payload struct {
			Sites []inventoryRow `json:"sites"`
		}
		if code != 0 || json.Unmarshal([]byte(out), &payload) != nil || len(payload.Sites) != 1 {
			t.Fatal("missing inventory")
		}
		row := payload.Sites[0]
		if row.State != tc.want || row.Last == nil || row.Last.Status != "signed_out" {
			t.Fatalf("got %+v, want %s and raw signed_out", row, tc.want)
		}
		if tc.want == "rejected" && strings.Contains(strings.Join(row.Needs, " "), "run 'kc login' once") {
			t.Fatal("recommended resend after rejection")
		}
	}
}

func TestChallengeDoesNotClearRejectedFill(t *testing.T) {
	for _, step := range []string{"captcha", "mfa_prompt"} {
		for _, last := range []string{"", "signed_out", "unknown"} {
			lines := []string{`{"event":"login.fill","site":"example.com","credential":"example","status":"rejected"}`,
				`{"event":"login.status","site":"example.com","credential":"example","status":"` + step + `"}`}
			want := "blocked"
			if last != "" {
				lines = append(lines, `{"event":"login.status","site":"example.com","credential":"example","status":"`+last+`"}`)
				want = "rejected"
			}
			a := inventoryApp(t, map[string][]byte{"example": []byte("synthetic")}, lines)
			a.Config.Login = map[string]config.LoginSite{"example.com": {Credential: "example", Origin: "https://example.com"}}
			_, out, _ := runCaptured(t, a, "login", "inventory", "--json")
			var payload struct {
				Sites []inventoryRow `json:"sites"`
			}
			if json.Unmarshal([]byte(out), &payload) != nil || len(payload.Sites) != 1 || payload.Sites[0].State != want || strings.Contains(out, "run 'kc login' once") {
				t.Fatalf("bad recovery after %s/%s", step, last)
			}
			code, out, _ := runCaptured(t, a, "login", "--site", "example.com", "--cdp", "ws://127.0.0.1:1/devtools/page/test", "--json")
			if code == 0 || !strings.Contains(out, "previous_rejection") {
				t.Errorf("did not block rejected fill before connection: %s", out)
			}
		}
	}
}
