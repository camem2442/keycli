package passkey

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/cdp"
	"github.com/camem2442/keycli/internal/config"
)

const liveRPPath = "/"

// liveRPPage is a minimal relying party. One button is rendered per mode so
// the passkey button pattern cannot pick the wrong action.
const liveRPPage = `<!doctype html>
<meta charset="utf-8">
<title>kc passkey fixture</title>
<button id="action">Use passkey</button>
<script>
const mode = new URLSearchParams(location.search).get('mode') || 'register';
const b64 = (buf) => btoa(String.fromCharCode(...new Uint8Array(buf)))
  .replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');
document.getElementById('action').addEventListener('click', async () => {
  try {
    if (mode === 'register') {
      const cred = await navigator.credentials.create({publicKey: {
        challenge: crypto.getRandomValues(new Uint8Array(32)),
        rp: {id: 'localhost', name: 'kc fixture'},
        user: {id: crypto.getRandomValues(new Uint8Array(16)),
               name: 'fixture', displayName: 'fixture'},
        pubKeyCredParams: [{type: 'public-key', alg: -7}],
        authenticatorSelection: {residentKey: 'required', userVerification: 'required'},
        attestation: 'none', timeout: 10000,
      }});
      window.__result = cred ? 'registered' : 'none';
    } else {
      const cred = await navigator.credentials.get({publicKey: {
        challenge: crypto.getRandomValues(new Uint8Array(32)),
        rpId: 'localhost', userVerification: 'required', timeout: 10000,
      }});
      window.__result = cred ? 'asserted' : 'none';
      location.hash = 'signed-in';
    }
  } catch (e) {
    window.__result = 'error:' + e.name;
  }
});
</script>`

// TestLiveChromePasskey registers and asserts through a real Chrome
// authenticator against a local relying party. It is skipped unless
// KC_CHROME_SMOKE=1, so CI never launches a browser.
func TestLiveChromePasskey(t *testing.T) {
	if os.Getenv("KC_CHROME_SMOKE") != "1" {
		t.Skip("KC_CHROME_SMOKE is not set")
	}
	chrome := os.Getenv("KC_CHROME")
	if chrome == "" {
		chrome = "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
	}
	if _, err := os.Stat(chrome); err != nil {
		t.Skipf("chrome not found: %v", err)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	origin := "http://localhost:" + strconv.Itoa(ln.Addr().(*net.TCPAddr).Port)
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != liveRPPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, liveRPPage)
	})}
	go func() { _ = srv.Serve(ln) }()
	defer srv.Close()

	profile := t.TempDir()
	cmd := exec.Command(chrome,
		"--headless=new",
		"--disable-gpu",
		"--no-first-run",
		"--no-default-browser-check",
		"--user-data-dir="+profile,
		"--remote-debugging-port=0",
		origin+liveRPPath+"?mode=register",
	)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()

	port, err := waitForDevToolsPort(profile, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pageURL, err := waitForPageTarget(port, origin, 20*time.Second)
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	client, err := cdp.Dial(ctx, pageURL)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	home := t.TempDir()
	var cfg config.Config
	auto := true
	if _, err := SetApproval(&cfg, "localhost", origin, "", &auto, true); err != nil {
		t.Fatal(err)
	}
	gate := func() error {
		_, err := Authorize(cfg, "localhost", origin, true, nil)
		return err
	}
	secrets := &memSecrets{}
	deps := Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    origin,
		Authorize: gate,
		Poll:      50 * time.Millisecond,
		Timeout:   15 * time.Second,
	}

	res, err := Register(ctx, client, Options{Site: "localhost", UserName: "fixture"}, deps)
	if err != nil || res.Status != StatusRegistered {
		t.Fatalf("register: status=%s reason=%s err=%v", res.Status, res.Reason, err)
	}
	if err := waitForPageResult(ctx, client, "registered", 5*time.Second); err != nil {
		t.Fatal(err)
	}
	if n := len(LoadHome(t, home).Credentials); n != 1 {
		t.Fatalf("stored credentials = %d", n)
	}

	// Reload in login mode so the same button performs navigator.credentials.get.
	if _, err := client.Eval(ctx, "location.search='?mode=login'"); err != nil {
		t.Fatal(err)
	}
	if err := waitForPageMode(ctx, client, "login", 10*time.Second); err != nil {
		t.Fatal(err)
	}

	res, err = Login(ctx, client, Options{Site: "localhost", UserName: "fixture"}, deps)
	if err != nil || res.Status != StatusAsserted {
		t.Fatalf("login: status=%s reason=%s err=%v", res.Status, res.Reason, err)
	}
	if err := waitForPageResult(ctx, client, "asserted", 5*time.Second); err != nil {
		t.Fatal(err)
	}
}

func waitForDevToolsPort(profile string, timeout time.Duration) (string, error) {
	path := filepath.Join(profile, "DevToolsActivePort")
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		raw, err := os.ReadFile(path)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) > 0 && lines[0] != "" {
				return lines[0], nil
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", fmt.Errorf("DevToolsActivePort did not appear")
}

func waitForPageTarget(port, origin string, timeout time.Duration) (string, error) {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		resp, err := http.Get("http://127.0.0.1:" + port + "/json/list")
		if err == nil {
			var targets []struct {
				Type              string `json:"type"`
				URL               string `json:"url"`
				WebSocketDebugger string `json:"webSocketDebuggerUrl"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&targets)
			resp.Body.Close()
			for _, target := range targets {
				if target.Type == "page" && strings.HasPrefix(target.URL, origin) {
					return target.WebSocketDebugger, nil
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return "", fmt.Errorf("no page target for %s", origin)
}

func waitForPageResult(ctx context.Context, client *cdp.Client, want string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var last string
	for time.Now().Before(deadline) {
		got, err := client.EvalString(ctx, "window.__result || ''")
		if err == nil {
			last = got
			if got == want {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("page result = %q, want %q", last, want)
}

func waitForPageMode(ctx context.Context, client *cdp.Client, mode string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		current, err := client.EvalString(ctx, "new URLSearchParams(location.search).get('mode') || ''")
		if err == nil && current == mode {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("page did not switch to mode %q", mode)
}

func LoadHome(t *testing.T, home string) File {
	t.Helper()
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	return f
}
