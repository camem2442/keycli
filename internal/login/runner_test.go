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
	loader            string
	navigateOnFocus   bool
	navigateOnOutcome bool
	invalidComparison bool

	sameIdentifier bool
	mu             sync.Mutex
	typed          []string
	enters         int
	submits        int
	noSubmit       bool
	detectCalls    int
	origin         string
	origins        []string
	afterOrigin    string
	frames         []string
	staleJS        bool
	detached       bool
	cross          bool
	outcome        map[string]any
	wantExpr       string
	first          map[string]any
	afterSubmit    map[string]any
	detects        []map[string]any
	clicks         int
	clickFail      bool
	keys           string
	detectFails    int
	focusMisses    int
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
			case "Page.getFrameTree":
				f.mu.Lock()
				if f.detached {
					f.mu.Unlock()
					_ = conn.Close(websocket.StatusGoingAway, "")
					return
				}
				if f.loader == "" {
					f.loader = "initial"
				}
				loader := f.loader
				u := f.origin
				if len(f.frames) > 0 {
					u = f.frames[0]
					if len(f.frames) > 1 {
						f.frames = f.frames[1:]
					}
				}
				f.mu.Unlock()
				if u == "" {
					u = "https://github.com/login"
				}
				reply["result"] = map[string]any{
					"frameTree": map[string]any{"frame": map[string]any{"url": u, "id": "main", "loaderId": loader}},
				}
			case "Runtime.evaluate":
				var p struct {
					Expression string `json:"expression"`
				}
				_ = json.Unmarshal(req.Params, &p)
				var value any = true
				switch {
				case strings.Contains(p.Expression, "KC_LOGIN_SAME_IDENTIFIER"):
					value = f.sameIdentifier
					if f.invalidComparison {
						value = nil
					}
				case strings.Contains(p.Expression, "KC_LOGIN_LOCATION"):
					f.mu.Lock()
					value = f.origin
					if f.staleJS {
						// A stale execution context after a navigation returns an
						// empty value (chromium 41196874).
						value = ""
					} else if f.afterOrigin != "" && (f.enters > 0 || f.submits > 0) {
						value = f.afterOrigin
					} else if len(f.origins) > 0 {
						value = f.origins[0]
						if len(f.origins) > 1 {
							f.origins = f.origins[1:]
						}
					}
					f.mu.Unlock()
					if value == "" {
						value = "https://github.com/login"
					}
				case strings.Contains(p.Expression, "KC_LOGIN_OUTCOME"):
					if f.wantExpr != "" && p.Expression != f.wantExpr {
						t.Error("unexpected session marker script for this operation")
					}
					f.mu.Lock()
					if f.navigateOnOutcome {
						f.loader = "other"
					}
					value = f.outcome
					f.mu.Unlock()
				case strings.Contains(p.Expression, "KC_LOGIN_CLICK"):
					f.mu.Lock()
					f.clicks++
					value = !f.clickFail
					f.mu.Unlock()
				case strings.Contains(p.Expression, "KC_LOGIN_SUBMIT"):
					f.mu.Lock()
					f.submits++
					value = !f.noSubmit
					f.mu.Unlock()
				case strings.Contains(p.Expression, "KC_LOGIN_FOCUS"):
					f.mu.Lock()
					if f.navigateOnFocus {
						f.loader = "other"
					}
					miss := f.focusMisses > 0
					if miss {
						f.focusMisses--
					}
					f.mu.Unlock()
					value = !miss
				case strings.Contains(p.Expression, "KC_LOGIN_DETECT"):
					f.mu.Lock()
					f.detectCalls++
					if f.detectFails > 0 {
						f.detectFails--
						f.mu.Unlock()
						reply["result"] = map[string]any{"exceptionDetails": map[string]any{"text": "context destroyed"}}
						out, _ := json.Marshal(reply)
						if err := conn.Write(r.Context(), websocket.MessageText, out); err != nil {
							return
						}
						continue
					}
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
					if f.cross {
						// Google keeps a cross-origin account frame on every
						// sign-in step; it must not be mistaken for the form.
						if m, ok := value.(map[string]any); ok {
							m["cross"] = true
						}
					}
				}
				reply["result"] = map[string]any{"result": map[string]any{"type": "object", "value": value}}
				if strings.Contains(p.Expression, "KC_LOGIN_BOUND_FIELD") {
					reply["result"] = map[string]any{"result": map[string]any{"objectId": "field"}}
				}
			case "Runtime.releaseObject":
				reply["result"] = map[string]any{}
			case "Runtime.callFunctionOn":
				var p struct {
					Args []struct {
						Value string `json:"value"`
					} `json:"arguments"`
				}
				_ = json.Unmarshal(req.Params, &p)
				f.mu.Lock()
				f.typed = append(f.typed, p.Args[1].Value)
				f.mu.Unlock()
				reply["result"] = map[string]any{"result": map[string]any{"value": true}}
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
					Text string `json:"text"`
				}
				_ = json.Unmarshal(req.Params, &p)
				if p.Type == "keyDown" && p.Key == "Enter" {
					f.mu.Lock()
					f.enters++
					f.mu.Unlock()
				}
				if p.Type == "keyDown" && p.Text != "" && p.Key != "Enter" {
					f.mu.Lock()
					f.keys += p.Text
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

func TestSettledIgnoresCrossOriginFrame(t *testing.T) {
	// Google's sign-in page always carries a cross-origin account frame. If it
	// counted as settled, the wait after an approved click path would return
	// before the password step rendered and the run would report
	// iframe_cross_origin on a password page.
	if settled(pageFields{Cross: true}) {
		t.Fatal("a cross-origin frame alone settled a page")
	}
	if !settled(pageFields{User: true}) {
		t.Fatal("a username field did not settle a page")
	}
	if !settled(pageFields{Pass: true}) {
		t.Fatal("a password field did not settle a page")
	}
}

func TestRunContinuesThroughTwoStepIdentifierWithACrossOriginFrame(t *testing.T) {
	page := &fakePage{
		cross:  true,
		origin: "https://accounts.google.com/v3/signin/identifier",
		detects: []map[string]any{
			fields(true, false, false, false, false),
			// Right after the identifier submit the password step has not
			// rendered: only the cross-origin frame is there.
			fields(false, false, false, false, false),
			fields(false, false, false, false, false),
			fields(false, true, false, false, false),
		},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:      Site{Host: "google.com", Credential: "demo"},
		CDPURL:    url,
		Username:  "octocat@example.invalid",
		Password:  []byte("synthetic-password"),
		PageWait:  5 * time.Second,
		FieldWait: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if strings.Join(page.typed, "|") != "octocat@example.invalid|synthetic-password" {
		t.Fatalf("typed = %v", page.typed)
	}
}

func TestSecondStepWaItsThroughAnEmptyPage(t *testing.T) {
	// Oracle's sign-in is briefly empty while it navigates from the password
	// to the code step. Ending the wait at the first empty look reported
	// otp_missing on a page that was about to ask for a code.
	page := &fakePage{
		origin: "https://idcs-demo.identity.oraclecloud.com/ui/v1/signin",
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(false, false, false, false, false),
			fields(false, false, false, false, false),
			fields(false, false, true, false, false),
		},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "oraclecloud.com", Credential: "demo"},
		CDPURL:     url,
		Username:   "octocat@example.invalid",
		Password:   []byte("synthetic-password"),
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP: true,
		OTPWait:    2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if !strings.Contains(strings.Join(page.typed, "|")+page.keys, "123456") {
		t.Fatalf("the code was not entered after the empty page: typed=%v keys=%q res=%+v", page.typed, page.keys, res)
	}
}

func TestLateCodeStepIsNotReportedAsAMissingSeed(t *testing.T) {
	// A code step that appears after the wait for it means the approved entry
	// was never tried. Reporting otp_missing sent the person to re-register a
	// seed that was never read.
	empty := fields(false, false, false, false, false)
	page := &fakePage{
		origin: "https://idcs-demo.identity.oraclecloud.com/ui/v1/signin",
		detects: []map[string]any{
			fields(true, true, false, false, false),
			empty, empty, empty, empty, empty,
			fields(false, false, true, false, false),
		},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:        Site{Host: "oraclecloud.com", Credential: "demo"},
		CDPURL:      url,
		Username:    "octocat@example.invalid",
		Password:    []byte("synthetic-password"),
		OTP:         func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP:  true,
		OTPWait:     5 * time.Second,
		OutcomeWait: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonOTPLate {
		t.Fatalf("result = %+v, want needs_user/%s", res, ReasonOTPLate)
	}
}

func TestRunClicksTheApprovedMethodWhenTheSecondFactorIsAPicker(t *testing.T) {
	// Google's second factor after the password is a method list; no code
	// field exists until the approved method row is pressed. Without the
	// approved click the run can only report that the outcome was unconfirmed.
	page := &fakePage{
		origin: "https://accounts.google.com/v3/signin/challenge/pwd",
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(false, false, false, false, false),
			fields(false, false, true, false, false),
		},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "google.com",
			Credential: "demo",
			OTPAfter:   []string{"Google OTP 앱에서 인증 코드 받기"},
		},
		CDPURL:     url,
		Username:   "octocat@example.invalid",
		Password:   []byte("synthetic-password"),
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP: true,
		OTPWait:    2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if got := strings.Join(page.typed, "|") + page.keys; !strings.Contains(got, "123456") {
		t.Fatalf("the code was not typed after the method picker: typed=%v keys=%q res=%+v", page.typed, page.keys, res)
	}
}

func TestRunStopsWhenTheMethodPickerIsNotApproved(t *testing.T) {
	// The same page without an approved path is a human handoff, not a silent
	// success: nothing is clicked and no code is invented.
	page := &fakePage{
		origin: "https://accounts.google.com/v3/signin/challenge/pwd",
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(false, false, false, false, false),
		},
	}
	url := startFakePage(t, page)
	typedCode := false
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "google.com", Credential: "demo"},
		CDPURL:     url,
		Username:   "octocat@example.invalid",
		Password:   []byte("synthetic-password"),
		OTP:        func(context.Context) (string, bool, error) { typedCode = true; return "123456", true, nil },
		WaitForOTP: true,
		OTPWait:    500 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if typedCode {
		t.Fatal("a one-time code was requested for an unapproved method picker")
	}
	if res.Status != StatusFilled || res.Reason != ReasonUnconfirmed {
		t.Fatalf("result = %+v", res)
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
	submits := page.submits
	page.mu.Unlock()
	want := []string{"octocat", "synthetic-password"}
	if strings.Join(typed, "|") != strings.Join(want, "|") {
		t.Fatalf("typed = %v, want %v", typed, want)
	}
	if page.keys != "123456" {
		t.Fatalf("keys = %q, want the code typed as key events", page.keys)
	}
	if submits != 2 {
		t.Fatalf("submits = %d, want 2", submits)
	}
	if otpCalls != 1 {
		t.Fatalf("otp calls = %d, want 1", otpCalls)
	}
	// A caller handing the page to a person needs the exact tab, not just the
	// site: two tabs can share an origin and only one is mid-signin.
	if res.Target != "TEST" {
		t.Fatalf("target = %q, want the page target from --cdp", res.Target)
	}
	if res.Origin != "https://github.com" {
		t.Fatalf("origin = %q, want the document origin", res.Origin)
	}
	for _, b := range password {
		if b != 0 {
			t.Fatalf("password buffer was not zeroed: %v", password)
		}
	}
}

func TestRunWaitsForLateDocumentAndForm(t *testing.T) {
	page := &fakePage{
		frames: []string{"about:blank", "about:blank", "https://github.com/login"},
		origin: "https://github.com/login",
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
	page := &fakePage{frames: []string{"about:blank"}}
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

func TestRunUsesFrameTreeWhenJavaScriptContextIsStale(t *testing.T) {
	// Chromium can run Runtime.evaluate in a stale execution context right
	// after a navigation and return an empty value (issue 41196874). The
	// browser's frame tree is the readiness source, so a stale JS context must
	// not turn into page_not_ready.
	page := &fakePage{
		origin:  "https://github.com/login",
		staleJS: true,
		first:   fields(true, true, false, false, false),
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:      Site{Host: "github.com", Credential: "demo"},
		CDPURL:    url,
		Username:  "octocat",
		Password:  []byte("synthetic-password"),
		PageWait:  200 * time.Millisecond,
		FieldWait: 200 * time.Millisecond,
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

func TestRunNamesDetachedTarget(t *testing.T) {
	page := &fakePage{detached: true}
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
		t.Fatal("expected a target error")
	}
	if res.Status != StatusFailed || res.Reason != "target_detached" {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if len(page.typed) != 0 {
		t.Fatalf("typed into a detached target: %v", page.typed)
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
			frames: []string{"https://github.com/login", "https://evil.example/login"},
			first:  fields(withUser, true, false, false, false),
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

func TestRunReportsSignedInAfterSubmit(t *testing.T) {
	page := &fakePage{
		wantExpr:    exprOutcome,
		origin:      "https://github.com/login",
		afterOrigin: "https://github.com/dashboard",
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
		outcome:     map[string]any{"error": false, "session": true},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:        Site{Host: "github.com", Credential: "demo"},
		CDPURL:      url,
		Username:    "octocat",
		Password:    []byte("synthetic-password"),
		OutcomeWait: 2 * time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK || res.Reason != "" {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunReportsRejectedOnVisibleError(t *testing.T) {
	page := &fakePage{
		origin:      "https://github.com/login",
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(true, true, false, false, false),
		outcome:     map[string]any{"error": true, "session": false},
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
	if res.Status != StatusRejected || res.Reason != ReasonLoginError {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunDoesNotCallSessionMarkerASuccessWithoutURLChange(t *testing.T) {
	page := &fakePage{
		origin:      "https://github.com/login",
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
		outcome:     map[string]any{"error": false, "session": true},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:        Site{Host: "github.com", Credential: "demo"},
		CDPURL:      url,
		Username:    "octocat",
		Password:    []byte("synthetic-password"),
		OutcomeWait: time.Second,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusFilled || res.Reason != ReasonUnconfirmed {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunHandsOffCrossOriginFrame(t *testing.T) {
	crossOnly := map[string]any{
		"user": false, "pass": false, "otp": false,
		"captcha": false, "passkey": false, "cross": true,
	}
	page := &fakePage{first: crossOnly, afterSubmit: crossOnly}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:      Site{Host: "github.com", Credential: "demo"},
		CDPURL:    url,
		Username:  "octocat",
		Password:  []byte("synthetic-password"),
		FieldWait: 200 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonIframeCrossOrigin {
		t.Fatalf("result = %+v", res)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if len(page.typed) != 0 {
		t.Fatalf("typed into a cross-origin handoff: %v", page.typed)
	}
}

func TestObserveReportsSessionStates(t *testing.T) {
	cases := []struct {
		name string
		page *fakePage
		want SessionState
	}{
		{"signed out", &fakePage{first: fields(false, true, false, false, false)}, SessionSignedOut},
		{"mfa prompt", &fakePage{
			first:       fields(false, false, true, false, false),
			afterSubmit: fields(false, false, true, false, false),
		}, SessionMFAPrompt},
		{"captcha", &fakePage{first: fields(true, true, false, true, false)}, SessionCaptcha},
		{
			"signed in",
			&fakePage{
				wantExpr: exprSessionOutcome,
				first:    fields(false, false, false, false, false),
				outcome:  map[string]any{"error": false, "session": true},
			},
			SessionSignedIn,
		},
		{"unknown", &fakePage{first: fields(false, false, false, false, false)}, SessionUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			url := startFakePage(t, tc.page)
			got, err := Observe(context.Background(), Options{
				Site:      Site{Host: "github.com"},
				CDPURL:    url,
				FieldWait: 200 * time.Millisecond,
			})
			if err != nil {
				t.Fatalf("Observe: %v", err)
			}
			if got.State != tc.want {
				t.Fatalf("state = %q, want %q", got.State, tc.want)
			}
		})
	}
}

func TestObserveNamesAnUnreadablePage(t *testing.T) {
	cases := map[string]*fakePage{
		"page_not_ready":  {frames: []string{"about:blank"}},
		"target_detached": {detached: true},
	}
	for want, page := range cases {
		t.Run(want, func(t *testing.T) {
			url := startFakePage(t, page)
			got, err := Observe(context.Background(), Options{
				Site:     Site{Host: "github.com"},
				CDPURL:   url,
				PageWait: 200 * time.Millisecond,
			})
			if err == nil {
				t.Fatal("Observe read a page that never loaded")
			}
			if got.State != SessionUnknown || got.Reason != want {
				t.Fatalf("session = %+v, want unknown/%s", got, want)
			}
		})
	}
}

func TestObserveRejectsForeignOrigin(t *testing.T) {
	page := &fakePage{
		origin: "https://github.com.evil.example/login",
		first:  fields(false, true, false, false, false),
	}
	url := startFakePage(t, page)
	got, err := Observe(context.Background(), Options{
		Site:   Site{Host: "github.com", Origin: "https://github.com"},
		CDPURL: url,
	})
	if err == nil {
		t.Fatal("Observe accepted a foreign origin")
	}
	if got.State != SessionUnknown || got.Reason != "origin_mismatch" {
		t.Fatalf("session = %+v, want unknown/origin_mismatch", got)
	}
}

func TestRunFallsBackToEnterWithoutAForm(t *testing.T) {
	page := &fakePage{
		first:       fields(false, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
		noSubmit:    true,
	}
	url := startFakePage(t, page)
	if _, err := Run(context.Background(), Options{
		Site:        Site{Host: "github.com", Credential: "demo"},
		CDPURL:      url,
		Password:    []byte("synthetic-password"),
		OutcomeWait: time.Second,
	}); err != nil {
		t.Fatalf("Run: %v", err)
	}
	page.mu.Lock()
	defer page.mu.Unlock()
	if page.submits != 1 || page.enters != 1 {
		t.Fatalf("submits = %d enters = %d, want 1/1", page.submits, page.enters)
	}
}

func TestRunFillsOTPOnlySecondStep(t *testing.T) {
	page := &fakePage{
		detects:     []map[string]any{fields(false, false, true, false, false)},
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://github.com/",
	}
	url := startFakePage(t, page)
	password := []byte("synthetic-password")
	res, err := Run(context.Background(), Options{
		Site:       Site{Host: "github.com", Credential: "demo"},
		CDPURL:     url,
		Password:   password,
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	submits := page.submits
	page.mu.Unlock()
	if len(typed) != 0 {
		t.Fatalf("typed = %v, want no bulk insert", typed)
	}
	if page.keys != "123456" {
		t.Fatalf("keys = %q, want only the code", page.keys)
	}
	if submits != 1 {
		t.Fatalf("submits = %d, want 1", submits)
	}
}

func TestRunOTPOnlyWithoutSeedHandsOff(t *testing.T) {
	page := &fakePage{detects: []map[string]any{fields(false, false, true, false, false)}}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Password: []byte("synthetic-password"),
		OTP:      func(context.Context) (string, bool, error) { return "", false, nil },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonOTPMissing {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	typed := append([]string(nil), page.typed...)
	page.mu.Unlock()
	if len(typed) != 0 {
		t.Fatalf("typed = %v, want nothing", typed)
	}
}

func TestRunFollowsConfiguredOTPPath(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(false, false, false, false, true),
			fields(false, false, true, false, false),
			fields(false, false, false, false, false),
		},
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://github.com/",
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "github.com",
			Credential: "demo",
			OTPPath:    []string{"More options", "Authenticator app"},
		},
		CDPURL:     url,
		Username:   "demo",
		Password:   []byte("synthetic-password"),
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	clicks := page.clicks
	keys := page.keys
	page.mu.Unlock()
	if clicks != 2 {
		t.Fatalf("clicks = %d, want 2", clicks)
	}
	if keys != "123456" {
		t.Fatalf("keys = %q, want the code", keys)
	}
}

func TestRunReportsMissingOTPPathStep(t *testing.T) {
	page := &fakePage{
		detects:   []map[string]any{fields(true, true, false, false, false), fields(false, false, false, false, true)},
		clickFail: true,
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "github.com",
			Credential: "demo",
			OTPPath:    []string{"More options", "Authenticator app"},
		},
		CDPURL:     url,
		Username:   "demo",
		Password:   []byte("synthetic-password"),
		OTP:        func(context.Context) (string, bool, error) { return "123456", true, nil },
		WaitForOTP: true,
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonOTPPathMissing {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
}

func TestRunRevealsOTPFromPasskeyOnlyPage(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			fields(false, false, false, false, true),
			fields(false, false, true, false, false),
		},
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://github.com/",
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "github.com",
			Credential: "demo",
			OTPPath:    []string{"More options", "Authenticator app"},
		},
		CDPURL:   url,
		Password: []byte("synthetic-password"),
		OTP:      func(context.Context) (string, bool, error) { return "123456", true, nil },
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	clicks := page.clicks
	typed := strings.Join(page.typed, "|")
	page.mu.Unlock()
	if clicks != 2 {
		t.Fatalf("clicks = %d, want 2", clicks)
	}
	if typed != "" {
		t.Fatalf("typed = %q, want no bulk insert", typed)
	}
	if page.keys != "123456" {
		t.Fatalf("keys = %q, want only the code", page.keys)
	}
}

func TestRunNeverClicksOTPPathOnLoginForm(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{fields(true, true, false, false, true)},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "github.com",
			Credential: "demo",
			OTPPath:    []string{"More options", "Authenticator app"},
		},
		CDPURL:   url,
		Username: "demo",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK && res.Status != StatusFilled {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	clicks := page.clicks
	page.mu.Unlock()
	if clicks != 0 {
		t.Fatalf("clicks = %d, want 0 on a login form", clicks)
	}
}

func TestRunRetriesTransientDetectFailure(t *testing.T) {
	page := &fakePage{
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(true, true, false, false, false),
			fields(true, true, false, false, false),
			fields(false, false, false, false, false),
		},
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://github.com/",
		detectFails: 2,
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "demo",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status == StatusFailed {
		t.Fatalf("transient detect failure was not retried: %q", res.Reason)
	}
	page.mu.Lock()
	typed := strings.Join(page.typed, "|")
	page.mu.Unlock()
	if !strings.Contains(typed, "synthetic-password") {
		t.Fatalf("typed = %q, want the password", typed)
	}
}

func TestRunWaitsForLateFocusableField(t *testing.T) {
	page := &fakePage{
		first:       fields(true, true, false, false, false),
		afterSubmit: fields(false, false, false, false, false),
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://github.com/",
		focusMisses: 3,
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "github.com", Credential: "demo"},
		CDPURL:   url,
		Username: "demo",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status == StatusFailed {
		t.Fatalf("late field was not awaited: %q", res.Reason)
	}
	page.mu.Lock()
	typed := strings.Join(page.typed, "|")
	page.mu.Unlock()
	if !strings.Contains(typed, "demo") || !strings.Contains(typed, "synthetic-password") {
		t.Fatalf("typed = %q", typed)
	}
}

func TestRunReportsCaptchaInjectedAfterError(t *testing.T) {
	page := &fakePage{
		origin: "https://dash.cloudflare.com/login",
		detects: []map[string]any{
			fields(true, true, false, false, false),
			fields(true, true, false, false, false),
			fields(false, false, false, true, false),
		},
		outcome: map[string]any{"error": true, "session": false},
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site:     Site{Host: "cloudflare.com", Credential: "demo"},
		CDPURL:   url,
		Username: "demo",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonCaptcha {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
}

func TestRunUsesOTPPathToRevealPasswordStep(t *testing.T) {
	page := &fakePage{
		origin: "https://accounts.google.com/v3/signin/challenge/pk",
		detects: []map[string]any{
			fields(false, false, false, false, true),
			fields(true, true, false, false, false),
			fields(false, false, false, false, false),
		},
		outcome:     map[string]any{"error": false, "session": true},
		afterOrigin: "https://myaccount.google.com/",
	}
	url := startFakePage(t, page)
	res, err := Run(context.Background(), Options{
		Site: Site{
			Host:       "google.com",
			Credential: "demo",
			OTPPath:    []string{"다른 방법 시도", "비밀번호 입력"},
		},
		CDPURL:   url,
		Username: "alice@example.com",
		Password: []byte("synthetic-password"),
	})
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Status != StatusOK {
		t.Fatalf("status = %q reason = %q", res.Status, res.Reason)
	}
	page.mu.Lock()
	clicks := page.clicks
	typed := strings.Join(page.typed, "|")
	page.mu.Unlock()
	if clicks != 2 {
		t.Fatalf("clicks = %d, want 2", clicks)
	}
	if !strings.Contains(typed, "alice@example.com") || !strings.Contains(typed, "synthetic-password") {
		t.Fatalf("typed = %q", typed)
	}
}

func TestObservePinnedIdentifierStep(t *testing.T) {
	for _, tc := range []struct {
		origin         string
		split, session bool
		want           SessionState
	}{
		{"https://github.com", true, false, SessionSignedOut},
		{"", true, false, SessionUnknown},
		{"https://github.com", false, false, SessionUnknown},
		{"https://github.com", true, true, SessionSignedIn},
	} {
		f := fields(true, false, false, false, false)
		f["split"] = tc.split
		page := &fakePage{origin: "https://github.com/login", first: f, outcome: map[string]any{"session": tc.session}}
		got, err := Observe(context.Background(), Options{Site: Site{Host: "github.com", Origin: tc.origin}, CDPURL: startFakePage(t, page)})
		if err != nil || got.State != tc.want {
			t.Errorf("got %s, %v, want %s", got.State, err, tc.want)
		}
	}
}

func TestBoundLoginRefusesNavigation(t *testing.T) {
	for _, tc := range []struct {
		name       string
		identifier bool
		page       *fakePage
	}{
		{"identifier render", true, &fakePage{frames: []string{"https://github.com/login", "https://elsewhere.invalid/"}, detects: []map[string]any{fields(false, false, false, false, false), fields(true, false, false, false, false)}}},
		{"identifier focus", true, &fakePage{navigateOnFocus: true, first: fields(true, false, false, false, false)}},
		{"password focus", false, &fakePage{navigateOnFocus: true, first: fields(false, true, false, false, false)}},
		{"unapproved comparison", false, &fakePage{invalidComparison: true, first: fields(true, true, false, false, false)}},
		{"account focus", false, &fakePage{navigateOnFocus: true, first: fields(true, true, false, false, false)}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			page := tc.page
			res, err := Run(context.Background(), Options{Site: Site{Host: "github.com", Origin: "https://github.com"}, CDPURL: startFakePage(t, page), Username: "octocat", Password: []byte("synthetic"), IdentifierOnly: tc.identifier})
			page.mu.Lock()
			defer page.mu.Unlock()
			if err != nil || res.Reason != ReasonOriginChanged || len(page.typed) != 0 || page.keys != "" || page.submits != 0 || page.enters != 0 {
				t.Fatalf("navigation must stop before input, got %s", res.Reason)
			}
		})
	}
}

func TestBoundObservationRejectsStaleIdentifier(t *testing.T) {
	split := fields(true, false, false, false, false)
	split["split"] = true
	for _, page := range []*fakePage{
		{frames: []string{"https://github.com/login", "https://elsewhere.invalid/"}, detects: []map[string]any{fields(false, false, false, false, false), split}},
		{navigateOnOutcome: true, first: split, outcome: map[string]any{"session": false}},
		{navigateOnOutcome: true, first: split, outcome: map[string]any{"session": true}},
	} {
		got, _ := Observe(context.Background(), Options{Site: Site{Host: "github.com", Origin: "https://github.com"}, CDPURL: startFakePage(t, page)})
		if got.State != SessionUnknown || got.Reason != ReasonOriginChanged {
			t.Errorf("stale observation %s/%s", got.State, got.Reason)
		}
	}
}
