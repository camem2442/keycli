package login

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"nhooyr.io/websocket"
)

type fakePage struct {
	mu          sync.Mutex
	typed       []string
	enters      int
	detectCalls int
	origin      string
	origins     []string
	first       map[string]any
	afterSubmit map[string]any
	detects     []map[string]any
}

func (f *fakePage) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		for {
			_, data, err := conn.Read(r.Context())
			if err != nil {
				return
			}
			var req struct {
				ID     int64           `json:"id"`
				Method string          `json:"method"`
				Params json.RawMessage `json:"params"`
			}
			if err := json.Unmarshal(data, &req); err != nil {
				continue
			}
			reply := map[string]any{"id": req.ID}
			switch req.Method {
			case "Runtime.evaluate":
				var p struct {
					Expression string `json:"expression"`
				}
				_ = json.Unmarshal(req.Params, &p)
				var value any = true
				switch {
				case strings.Contains(p.Expression, "KC_LOGIN_LOCATION"):
					f.mu.Lock()
					value = f.origin
					if len(f.origins) > 0 {
						value = f.origins[0]
						if len(f.origins) > 1 {
							f.origins = f.origins[1:]
						}
					}
					f.mu.Unlock()
					if value == "" {
						value = "https://github.com/login"
					}
				case strings.Contains(p.Expression, "KC_LOGIN_DETECT"):
					f.mu.Lock()
					f.detectCalls++
					n := f.detectCalls
					seq := f.detects
					f.mu.Unlock()
					switch {
					case len(seq) > 0:
						idx := n - 1
						if idx >= len(seq) {
							idx = len(seq) - 1
						}
						value = seq[idx]
					case n == 1:
						value = f.first
					default:
						value = f.afterSubmit
					}
				}
				reply["result"] = map[string]any{"result": map[string]any{"type": "object", "value": value}}
			case "Input.insertText":
				var p struct {
					Text string `json:"text"`
				}
				_ = json.Unmarshal(req.Params, &p)
				f.mu.Lock()
				f.typed = append(f.typed, p.Text)
				f.mu.Unlock()
				reply["result"] = map[string]any{}
			case "Input.dispatchKeyEvent":
				var p struct {
					Type string `json:"type"`
					Key  string `json:"key"`
				}
				_ = json.Unmarshal(req.Params, &p)
				if p.Type == "keyDown" && p.Key == "Enter" {
					f.mu.Lock()
					f.enters++
					f.mu.Unlock()
				}
				reply["result"] = map[string]any{}
			default:
				reply["result"] = map[string]any{}
			}
			out, _ := json.Marshal(reply)
			if err := conn.Write(r.Context(), websocket.MessageText, out); err != nil {
				return
			}
		}
	}
}

func startFakePage(t *testing.T, f *fakePage) string {
	t.Helper()
	srv := httptest.NewServer(f.handler(t))
	t.Cleanup(srv.Close)
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/page/TEST"
}

func fields(user, pass, otp, captcha, passkey bool) map[string]any {
	return map[string]any{
		"user": user, "pass": pass, "otp": otp,
		"captcha": captcha, "passkey": passkey,
	}
}

func TestRunFillsPasswordAndSecondStepOTP(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, true, false, false),
	}
	url := startFakePage(t, page)
	password := []byte("synthetic-password")
	otpCalls := 0
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "github.com", Credential: "demo"},
		CDPURL:     url,
		Username:   "octocat",
		Password:   password,
		OTP:        func(context.Context) (string, bool, error) { otpCalls++; return "123456", true, nil },
		WaitForOTP: true,
		OTPWait:    2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	enters := page.enters
	page.mu.Unlock()
	want := []string{"octocat", "synthetic-password", "123456"}
	if strings.Join(typed, "|") != strings.Join(want, "|") {
		t.Fatalf("typed = %v, want %v", typed, want)
	}
	if enters != 2 {
		t.Fatalf("enters = %d, want 2", enters)
	}
	if otpCalls != 1 {
		t.Fatalf("otp calls = %d, want 1", otpCalls)
	}
	for _, b := range password {
		if b != 0 {
			t.Fatalf("password buffer was not zeroed: %v", password)
		}
	}
}

func TestRunWaitsForLateDocumentAndForm(t *testing.T) {
	page := &fakePage{
		origins: []string{"about:blank", "about:blank", "https://github.com/login"},
		detects: []map[string]any{
			fields(false, false, false, false, false),
			fields(true, true, false, false, false),
		},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if strings.Join(page.typed, "|") != "octocat|synthetic-password" {
		t.Fatalf("typed = %v", page.typed)
	}
}

func TestRunFailsWhenDocumentNeverLoads(t *testing.T) {
	page := &fakePage{origins: []string{"about:blank"}}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:      Site{Host: "github.com", Credential: "demo"},
		CDPURL:    url,
		Username:  "octocat",
		Password:  []byte("synthetic-password"),
		PageWait:  200 * time.Millisecond,
		FieldWait: 200 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected a page error")
	}
	if res.Status != StatusFailed || res.Reason != "page_not_ready" {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if len(page.typed) != 0 {
		t.Fatalf("typed before the page loaded: %v", page.typed)
	}
}

func TestRunRejectsForeignOriginBeforeTyping(t *testing.T) {
	page := &fakePage{
		origin:      "https://github.com.evil.example/login",
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err == nil {
		t.Fatal("expected an origin error")
	}
	if res.Status != StatusFailed || res.Reason != "origin_mismatch" {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if len(page.typed) != 0 {
		t.Fatalf("typed before origin check: %v", page.typed)
	}
}

func TestRunHandsOffCaptchaWithoutTyping(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, true, false),
		afterSubmit: fields(false, false, false, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonCaptcha {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if len(page.typed) != 0 {
		t.Fatalf("typed with captcha present: %v", page.typed)
	}
}

func TestRunHandsOffPasskey(t *testing.T) {
	page := &fakePage{
		first:       fields(false, false, false, false, true),
		afterSubmit: fields(false, false, false, false, true),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonPasskey {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunHandsOffMissingOTP(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, true, false, false),
		afterSubmit: fields(false, false, true, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonOTPMissing {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if strings.Join(page.typed, "|") != "octocat|synthetic-password" {
		t.Fatalf("typed = %v", page.typed)
	}
}

func TestRunSurfacesNoSecretInResult(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	blob, _ := json.Marshal(res)
	if strings.Contains(string(blob), "synthetic-password") || strings.Contains(string(blob), "octocat") {
		t.Fatalf("result leaked a value: %s", blob)
	}
}

func TestRunRefusesPasswordAfterOriginChange(t *testing.T) {
	for _, withUser := range []bool{true, false} {
		page := &fakePage{
			origins: []string{"https://github.com/login", "https://evil.example/login"},
			first:   fields(withUser, true, false, false, false),
		}
		url := startFakePage(t, page)
		res, err := Run(context.Background(), Options{
			Site:     Site{Host: "github.com", Credential: "demo", Origin: "https://github.com"},
			CDPURL:   url,
			Username: "octocat",
			Password: []byte("synthetic-password"),
		})
		if err != nil {
			t.Fatalf("user=%v Run: %v", withUser, err)
		}
		if res.Status != StatusNeedsUser || res.Reason != ReasonOriginChanged {
			t.Fatalf("user=%v result = %+v", withUser, res)
		}
		page.mu.Lock()
		typed := append([]string(nil), page.typed...)
		page.mu.Unlock()
		want := []string(nil)
		if withUser {
			want = []string{"octocat"}
		}
		if strings.Join(typed, "|") != strings.Join(want, "|") {
			t.Fatalf("user=%v typed = %v, want %v", withUser, typed, want)
		}
	}
}

func TestRunFillsPasswordOnlyForm(t *testing.T) {
	page := &fakePage{
		origins: []string{"https://github.com/login", "https://github.com/login"},
		first:   fields(false, true, false, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo", Origin: "https://github.com"},
		CDPURL:   url,
		Username: "octocat",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if strings.Join(page.typed, "|") != "synthetic-password" {
		t.Fatalf("typed = %v", page.typed)
	}
}
