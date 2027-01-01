package login

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestScriptsUseLowercaseJSMethods guards a real regression: a bulk rename of
// the Go CDP client (call -> Call) also rewrote Array.prototype.slice.call
// inside the page scripts. The JS still parses, the walk silently throws, and
// login filling finds no fields. Only an explicit check catches that.
func TestScriptsUseLowercaseJSMethods(t *testing.T) {
	src, err := os.ReadFile("script.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "script.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	offenders := []string{".Call(", ".Eval(", ".EvalBool(", ".EvalString(", ".InsertText(", ".PressEnter("}
	found := 0
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("unquote %s: %v", fset.Position(lit.Pos()), err)
		}
		for _, bad := range offenders {
			if strings.Contains(text, bad) {
				t.Errorf("%s: page script contains Go-style %q", fset.Position(lit.Pos()), bad)
				found++
			}
		}
		return true
	})
	if found > 0 {
		t.Fatalf("%d page scripts were rewritten by a Go identifier rename", found)
	}
	if !strings.Contains(string(src), ".slice.call(") {
		t.Fatal("frame walk no longer calls Array.prototype.slice.call")
	}
}

// TestFrameScriptWalksFrames runs the frame-walking script in node with a
// minimal document stub. A silent exception inside the walk makes crossFrame
// return false, which would let a cross-origin frame look absent.
func TestFrameScriptWalksFrames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	// Compile every page script as well: a syntax error would also be caught
	// at runtime by the same try/catch and look like "no fields".
	compile := []string{
		exprLocation, exprDetect, exprOutcome, exprSessionOutcome, exprSubmit,
		exprFocusUsername, exprFocusPassword, exprFocusOTP,
		exprChangeUsername, exprChangePassword, exprChangeOTP,
		clickLabelExpr("More options"),
		hasLabelExpr("More options"),
	}
	var checks strings.Builder
	for _, expr := range compile {
		quoted, err := json.Marshal(expr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&checks, "new Function(%s);\n", quoted)
	}
	harness := `globalThis.location = {href: 'https://example.test/'};
` + checks.String() + `
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const sameDoc = {
  querySelectorAll: () => [],
  defaultView: { getComputedStyle: style },
};
const sameOriginFrame = { contentDocument: sameDoc, src: 'https://same.example/x' };
const crossOriginFrame = { contentDocument: null, src: 'https://cross.example/x',
  clientWidth: 400, clientHeight: 300 };
// A cross-origin frame too small to hold a form is not an opaque form.
const tinyCrossOriginFrame = { contentDocument: null, src: 'https://pixel.example/x',
  clientWidth: 0, clientHeight: 0 };
globalThis.document = {
  querySelectorAll: () => [tinyCrossOriginFrame, crossOriginFrame, sameOriginFrame],
  defaultView: { getComputedStyle: style },
};
` + jsFrames + `
console.log(JSON.stringify({ cross: crossFrame(), docs: DOCS.length }));
`
	dir := t.TempDir()
	path := filepath.Join(dir, "frames.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got struct {
		Cross bool `json:"cross"`
		Docs  int  `json:"docs"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	if !got.Cross {
		t.Fatal("cross-origin frame was not detected; the frame walk threw silently")
	}
	if got.Docs != 2 {
		t.Fatalf("same-origin frame was not walked: %d documents", got.Docs)
	}
}

// runSubmitScript executes exprSubmit in node against a stub page and
// returns the result and the label of the button that was clicked.
func runSubmitScript(t *testing.T, harness string) (bool, string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(exprSubmit)
	if err != nil {
		t.Fatal(err)
	}
	script := harness + "\nconst ok = eval(" + string(quoted) + ");\nconsole.log(JSON.stringify({ok, clicked}));\n"
	dir := t.TempDir()
	path := filepath.Join(dir, "submit.js")
	if err := os.WriteFile(path, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).CombinedOutput()
	if err != nil {
		t.Fatalf("node failed: %v: %s", err, out)
	}
	var got struct {
		OK      bool   `json:"ok"`
		Clicked string `json:"clicked"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	return got.OK, got.Clicked
}

// TestSubmitClicksButtonWithoutForm covers pages that render no <form> and
// wire a button to their own handler. The submit script used to give up and
// fall back to Enter, which such a page ignores. An SSO button in the same
// container must not win over the submit control.
func TestSubmitClicksButtonWithoutForm(t *testing.T) {
	ok, clicked := runSubmitScript(t, formlessHarness([]string{"Continue with Google", "Submit"}, []string{"Continue"}))
	if !ok || clicked != "Submit" {
		t.Fatalf("submit result ok=%t clicked=%q, want Submit", ok, clicked)
	}
}

// TestSubmitIgnoresSSOWhenNoSubmitButton ensures a container with only an
// SSO control is left alone; a loose "continue" match would click it.
func TestSubmitIgnoresSSOWhenNoSubmitButton(t *testing.T) {
	ok, clicked := runSubmitScript(t, formlessHarness([]string{"Continue with Google"}, nil))
	if ok || clicked != "" {
		t.Fatalf("SSO control was used: ok=%t clicked=%q", ok, clicked)
	}
}

// TestSubmitIgnoresPageLevelContinue ensures a cookie-banner style
// "Continue" outside the password field's container is not clicked.
func TestSubmitIgnoresPageLevelContinue(t *testing.T) {
	ok, clicked := runSubmitScript(t, formlessHarness([]string{"Continue with Google"}, []string{"Continue"}))
	if ok || clicked != "" {
		t.Fatalf("page-level Continue was used: ok=%t clicked=%q", ok, clicked)
	}
}

// formlessHarness builds a page with password -> container -> body. The
// container holds containerButtons; the body holds pageButtons.
func formlessHarness(containerButtons, pageButtons []string) string {
	labels, _ := json.Marshal(containerButtons)
	page, _ := json.Marshal(pageButtons)
	return `globalThis.location = {href: 'https://example.test/login'};
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const rect = () => ({width: 20, height: 10});
let clicked = '';
const makeButton = (label) => ({
  innerText: label, value: '', disabled: false, inert: false,
  getBoundingClientRect: rect,
  getAttribute: () => '',
  click: () => { clicked = label; },
});
const containerButtons = (` + string(labels) + ` || []).map(makeButton);
const pageButtons = (` + string(page) + ` || []).map(makeButton);
const submit = containerButtons.find((b) => b.innerText === 'Submit');
const password = {
  form: null,
  disabled: false,
  readOnly: false,
  closest: () => null,
  getBoundingClientRect: rect,
  getAttribute: () => null,
  compareDocumentPosition: (b) => (b === submit ? 4 : 2),
};
const container = {
  defaultView: { getComputedStyle: style },
  querySelectorAll: (sel) => String(sel).includes('button') ? containerButtons : [],
  parentElement: null,
};
const body = {
  defaultView: { getComputedStyle: style },
  querySelectorAll: (sel) => String(sel).includes('button') ? pageButtons : [],
  parentElement: null,
};
const doc = {
  defaultView: { getComputedStyle: style },
  body,
  querySelectorAll: (sel) => String(sel).includes('iframe') ? [] : [],
  querySelector: (sel) => String(sel).includes('password') ? password : null,
};
password.ownerDocument = doc;
password.parentElement = container;
container.parentElement = body;
for (const b of containerButtons.concat(pageButtons)) b.ownerDocument = doc;
globalThis.document = doc;
` + jsFrames
}

// TestSubmitPrefersExactLabelOverPasskeyButton covers a real Naver login form:
// it holds a "패스키 로그인" control before the actual "로그인" button. A
// containing match clicked the passkey one, the passkey attempt failed and the
// page cleared the filled password.
func TestSubmitPrefersExactLabelOverPasskeyButton(t *testing.T) {
	ok, clicked := runSubmitScript(t, formHarness([]string{"패스키 로그인", "로그인"}))
	if !ok || clicked != "로그인" {
		t.Fatalf("submit result ok=%t clicked=%q, want 로그인", ok, clicked)
	}
}

// TestSubmitAcceptsContainingLabelWhenNoExactOne checks the fallback: a submit
// control whose label only contains the word is still used when no exact label
// exists, and a passkey control is never picked.
func TestSubmitAcceptsContainingLabelWhenNoExactOne(t *testing.T) {
	ok, clicked := runSubmitScript(t, formHarness([]string{"패스키 로그인", "로그인하기"}))
	if !ok || clicked != "로그인하기" {
		t.Fatalf("submit result ok=%t clicked=%q, want 로그인하기", ok, clicked)
	}
}

// TestSubmitDoesNotClickPasskeyOnlyForm ensures a form that offers only a
// passkey control is not submitted through it; the form submit path is used.
func TestSubmitDoesNotClickPasskeyOnlyForm(t *testing.T) {
	ok, clicked := runSubmitScript(t, formHarness([]string{"패스키 로그인"}))
	if !ok || clicked != "" {
		t.Fatalf("passkey control was used: ok=%t clicked=%q", ok, clicked)
	}
}

// formHarness builds a page whose password field belongs to a <form> holding
// the given button labels.
func formHarness(labels []string) string {
	quoted, _ := json.Marshal(labels)
	return `globalThis.location = {href: 'https://example.test/login'};
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const rect = () => ({width: 20, height: 10});
let clicked = '';
let submitted = false;
const makeButton = (label) => ({
  innerText: label, value: '', type: 'button', disabled: false, inert: false,
  getBoundingClientRect: rect,
  getAttribute: () => '',
  click: () => { clicked = label; },
});
const buttons = (` + string(quoted) + ` || []).map(makeButton);
const form = {
  querySelectorAll: () => buttons,
  requestSubmit: () => { submitted = true; },
};
const password = {
  form,
  disabled: false,
  readOnly: false,
  ownerDocument: null,
  closest: () => form,
  getBoundingClientRect: rect,
  getAttribute: () => null,
};
const doc = {
  defaultView: { getComputedStyle: style },
  body: { defaultView: { getComputedStyle: style }, querySelectorAll: () => [] },
  querySelectorAll: () => [],
  querySelector: (sel) => String(sel).includes('password') ? password : null,
};
password.ownerDocument = doc;
for (const b of buttons) b.ownerDocument = doc;
globalThis.document = doc;
` + jsFrames
}

// runOutcomeScript executes exprOutcome against a stub page built from body.
func runOutcomeScript(t *testing.T, body string) (session, errored bool) {
	t.Helper()
	return runOutcomeExpression(t, exprOutcome, body)
}

func runOutcomeExpression(t *testing.T, expr, body string) (session, errored bool) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(expr)
	if err != nil {
		t.Fatal(err)
	}
	harness := body + "\nconsole.log(JSON.stringify((0,eval)(" + string(quoted) + ")));\n"
	path := filepath.Join(t.TempDir(), "outcome.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got map[string]bool
	if err := json.Unmarshal(out, &got); err != nil || len(got) != 2 {
		t.Fatal("page outcome must contain only two boolean flags")
	}
	session, hasSession := got["session"]
	errored, hasError := got["error"]
	if !hasSession || !hasError {
		t.Fatal("page outcome must contain the session and error flags")
	}
	return session, errored
}

func TestObserveGitHubSessionMarkers(t *testing.T) {
	const page = `
function makeDoc(classes, headContent) {
  return {
    body: {classList: {contains: (name) => classes.split(' ').includes(name)},
      innerText: 'You are signed in'},
    querySelector: (sel) => sel === 'head meta[name="user-login"]' && headContent !== null
      ? {getAttribute: (name) => name === 'content' ? headContent : null} : null,
    querySelectorAll: () => [],
  };
}
globalThis.location = new URL('https://github.com/');
globalThis.window = {top: null};
window.top = window;
globalThis.document = makeDoc('logged-in', 'synthetic-account');
`
	cases := []struct {
		name    string
		setup   string
		session bool
	}{
		{name: "home", session: true},
		{name: "settings", setup: "location = new URL('/settings/profile', location);", session: true},
		{name: "subdomain", setup: "location = new URL('https://gist.github.com/');"},
		{name: "other origin", setup: "location = new URL('https://github.com.example.test/');"},
		{name: "other port", setup: "location = new URL('https://github.com:8443/');"},
		{name: "HTTP", setup: "location = new URL('http://github.com/');"},
		{name: "iframe context", setup: "window.top = {};"},
		{name: "same-origin iframe only", setup: `
const child = document;
document = makeDoc('', null);
document.querySelectorAll = (sel) => sel === 'iframe,frame' ? [{contentDocument: child}] : [];
`},
		{name: "conflicting classes", setup: "document = makeDoc('logged-in logged-out', 'synthetic-account');"},
		{name: "no logged-in class", setup: "document = makeDoc('', 'synthetic-account');"},
		{name: "missing head meta", setup: "document = makeDoc('logged-in', null);"},
		{name: "blank content", setup: "document = makeDoc('logged-in', ' \\t ');"},
		{name: "banner text only", setup: "document = makeDoc('', null);"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session, errored := runOutcomeExpression(t, exprSessionOutcome, page+tc.setup)
			if errored || session != tc.session {
				t.Errorf("session = %t, error = %t, want session = %t and no error", session, errored, tc.session)
			}
			if tc.session {
				session, errored := runOutcomeScript(t, page+tc.setup)
				if session || errored {
					t.Errorf("post-submit session = %t, error = %t, want both false", session, errored)
				}
			}
		})
	}
}

// TestOutcomeFindsHiddenLogoutForm covers GitHub's dashboard: the sign-out
// form sits inside a collapsed menu, so nothing is visible yet the page is
// signed in. A hidden logout form action must still count as a session.
func TestOutcomeFindsHiddenLogoutForm(t *testing.T) {
	body := `
globalThis.location = {href: 'https://github.com/'};
const hidden = {display: 'none', visibility: 'hidden', opacity: '0'};
const style = () => hidden;
const form = {
  ownerDocument: null,
  disabled: false,
  readOnly: false,
  getAttribute: (n) => (n === 'action' ? '/logout' : null),
  getBoundingClientRect: () => ({width: 0, height: 0}),
};
const doc = {
  querySelectorAll: (sel) => (sel === 'a[href], form[action]' ? [form] : []),
  defaultView: {getComputedStyle: style},
};
form.ownerDocument = doc;
globalThis.document = doc;
`
	session, errored := runOutcomeScript(t, body)
	if errored {
		t.Fatal("page reported an error")
	}
	if !session {
		t.Fatal("hidden logout form was not treated as a session marker")
	}
}

// TestOutcomeIgnoresHiddenLogoutText proves the relaxed pass is narrow: a
// hidden element that merely says "Sign out" without a link or form action
// must not claim a session.
func TestOutcomeIgnoresHiddenLogoutText(t *testing.T) {
	body := `
globalThis.location = {href: 'https://example.test/login'};
const hidden = {display: 'none', visibility: 'hidden', opacity: '0'};
const style = () => hidden;
const button = {
  ownerDocument: null,
  disabled: false,
  readOnly: false,
  innerText: 'Sign out',
  getAttribute: () => null,
  getBoundingClientRect: () => ({width: 0, height: 0}),
};
const doc = {
  querySelectorAll: (sel) => (sel === 'a,button,[role="button"]' ? [button] : []),
  defaultView: {getComputedStyle: style},
};
button.ownerDocument = doc;
globalThis.document = doc;
`
	session, _ := runOutcomeScript(t, body)
	if session {
		t.Fatal("hidden text alone must not be a session marker")
	}
}

// detectedFields mirrors the booleans exprDetect returns. Only the values a
// test asserts on are kept.
type detectedFields struct {
	Split   bool `json:"split"`
	User    bool `json:"user"`
	Pass    bool `json:"pass"`
	OTP     bool `json:"otp"`
	Captcha bool `json:"captcha"`
	Passkey bool `json:"passkey"`
	Cross   bool `json:"cross"`
}

// runDetectScript executes exprDetect against a stub page built from body.
func runDetectScript(t *testing.T, body string) detectedFields {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(exprDetect)
	if err != nil {
		t.Fatal(err)
	}
	harness := body + "\nconsole.log(JSON.stringify((0,eval)(" + string(quoted) + ")));\n"
	path := filepath.Join(t.TempDir(), "detect.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got detectedFields
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	return got
}

// TestDetectTreatsWebAuthnRouteAsPasskey covers GitHub: the second-factor step
// moves to /sessions/two-factor/webauthn with no passkey button in the DOM.
// TestDetectFindsOraclePasscodeField covers Oracle IDCS: the second factor is a
// single text field whose id is idcs-mfa-mfa-auth-passcode-input|input. Neither
// "passcode" nor "mfa" was a word the detector knew, so the field was reported
// as no_password_field instead of an OTP step.
func TestDetectFindsOraclePasscodeField(t *testing.T) {
	body := `
globalThis.location = {href: 'https://idcs-x.identity.oraclecloud.com/ui/v1/signin', pathname: '/ui/v1/signin'};
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const rect = () => ({width: 200, height: 30});
const field = {
  name: '', id: 'idcs-mfa-mfa-auth-passcode-input|input', placeholder: '', autocomplete: '',
  type: 'text', inputMode: 'numeric', maxLength: 8, disabled: false, readOnly: false,
  ownerDocument: null, getBoundingClientRect: rect, getAttribute: () => '', setAttribute: () => {},
};
const doc = {
  defaultView: {getComputedStyle: style},
  body: {defaultView: {getComputedStyle: style}, querySelectorAll: () => []},
  querySelectorAll: (sel) => String(sel) === 'input' ? [field] : [],
  querySelector: () => null,
};
field.ownerDocument = doc;
globalThis.document = doc;
`
	got := runDetectScript(t, body)
	if !got.OTP {
		t.Fatal("Oracle passcode field was not detected as a one-time code")
	}
}

// TestDetectFindsSiteOwnImageCaptcha covers Naver: a failed submit injects
// <img id="captchaimg"> and <input id="captcha"> instead of a third-party
// widget, so the vendor list alone missed it and the run reported
// login_unconfirmed instead of needs_user/captcha.
func TestDetectFindsSiteOwnImageCaptcha(t *testing.T) {
	body := `
globalThis.location = {href: 'https://nid.naver.com/nidlogin.login', pathname: '/nidlogin.login'};
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const rect = () => ({width: 20, height: 10});
const field = {id: 'captcha', disabled: false, readOnly: false, getBoundingClientRect: rect, getAttribute: () => '', ownerDocument: null};
const doc = {
  defaultView: {getComputedStyle: style},
  querySelectorAll: (sel) => String(sel).includes('captcha') ? [field] : [],
  querySelector: () => null,
};
field.ownerDocument = doc;
globalThis.document = doc;
`
	got := runDetectScript(t, body)
	if !got.Captcha {
		t.Fatal("site-owned image captcha was not detected")
	}
	if got.Pass || got.User {
		t.Fatalf("captcha page was read as a login form: user=%t pass=%t", got.User, got.Pass)
	}
}

// TestDetectCaptchaSelectorStaysNarrow guards the rule that made Naver's plain
// login page look challenged: a captcha-labelled container is present on every
// page, so only the answer field or the challenge image may count.
func TestDetectCaptchaSelectorStaysNarrow(t *testing.T) {
	if strings.Contains(exprDetect, `[class*="captcha" i]`) {
		t.Fatal("exprDetect matches a captcha container class, which is present on ordinary pages")
	}
	for _, want := range []string{`input[id*="captcha" i]`, `img[src*="captcha" i]`} {
		if !strings.Contains(exprDetect, want) {
			t.Fatalf("exprDetect lost %s", want)
		}
	}
}

// TestDetectIgnoresHiddenCaptchaTemplate makes sure a hidden captcha block that
// ships with the page does not force a handoff on a normal login form.
func TestDetectIgnoresHiddenCaptchaTemplate(t *testing.T) {
	body := `
globalThis.location = {href: 'https://example.test/login', pathname: '/login'};
const style = () => ({display: 'none', visibility: 'hidden', opacity: '0'});
const rect = () => ({width: 0, height: 0});
const field = {id: 'captcha', disabled: false, readOnly: false, getBoundingClientRect: rect, getAttribute: () => '', ownerDocument: null};
const doc = {
  defaultView: {getComputedStyle: style},
  querySelectorAll: (sel) => String(sel).includes('captcha') ? [field] : [],
  querySelector: () => null,
};
field.ownerDocument = doc;
globalThis.document = doc;
`
	if got := runDetectScript(t, body); got.Captcha {
		t.Fatal("hidden captcha template was treated as an active captcha")
	}
}

func TestDetectTreatsWebAuthnRouteAsPasskey(t *testing.T) {
	body := `
globalThis.location = {href: 'https://github.com/sessions/two-factor/webauthn', pathname: '/sessions/two-factor/webauthn'};
globalThis.document = {
  querySelectorAll: () => [],
  defaultView: {getComputedStyle: () => ({display: 'block', visibility: 'visible', opacity: '1'})},
};
`
	got := runDetectScript(t, body)
	if got.Pass {
		t.Fatal("stub page must not look like a password form")
	}
	if !got.Passkey {
		t.Fatal("webauthn route was not treated as a passkey step")
	}
}

// TestDetectIgnoresZeroSizeCrossOriginFrames covers Google: its sign-in pages
// always carry cross-origin frames of size 0. Counting any cross-origin frame
// reported iframe_cross_origin on the password and code steps, whose fields
// were in the top document. Measured 2026-12-11: the run reached
// /v3/signin/challenge/totp and still handed off with iframe_cross_origin.
func TestDetectIgnoresZeroSizeCrossOriginFrames(t *testing.T) {
	body := `
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const doc = {
  querySelectorAll: () => [],
  defaultView: {getComputedStyle: style},
};
const email = {
  type: 'email', name: 'identifier', id: 'identifierId', placeholder: '',
  autocomplete: 'username', inputMode: '', maxLength: 0, disabled: false,
  readOnly: false, ownerDocument: doc,
  getComputedStyle: style, setAttribute: () => {},
  getBoundingClientRect: () => ({width: 200, height: 30}),
  getAttribute: () => '',
};
const zeroFrame = {
  src: 'https://accounts.youtube.com/frame', contentDocument: null,
  clientWidth: 0, clientHeight: 0,
};
globalThis.location = {href: 'https://accounts.google.com/v3/signin/identifier', pathname: '/v3/signin/identifier'};
globalThis.document = {
  querySelectorAll: (sel) => {
    if (sel === 'input') return [email];
    if (sel === 'iframe,frame') return [zeroFrame];
    return [];
  },
  defaultView: {getComputedStyle: style},
};
`
	got := runDetectScript(t, body)
	if got.Cross {
		t.Fatal("a zero-size cross-origin frame was reported as an opaque form")
	}
	if !got.User {
		t.Fatal("the identifier field in the top document was missed")
	}
}

// TestDetectStillHandsOffAVisibleOpaqueForm keeps the original intent: a form
// that really is inside a cross-origin frame is not guessed at.
func TestDetectStillHandsOffAVisibleOpaqueForm(t *testing.T) {
	body := `
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const frame = {
  src: 'https://login.example.test/embedded', contentDocument: null,
  clientWidth: 420, clientHeight: 320,
};
globalThis.location = {href: 'https://shop.example.test/checkout', pathname: '/checkout'};
globalThis.document = {
  querySelectorAll: (sel) => (sel === 'iframe,frame' ? [frame] : []),
  defaultView: {getComputedStyle: style},
};
`
	got := runDetectScript(t, body)
	if !got.Cross {
		t.Fatal("a visible cross-origin frame is no longer reported")
	}
}

func TestDetectLeavesPlainLoginPageAlone(t *testing.T) {
	body := `
globalThis.location = {href: 'https://example.test/login', pathname: '/login'};
globalThis.document = {
  querySelectorAll: () => [],
  defaultView: {getComputedStyle: () => ({display: 'block', visibility: 'visible', opacity: '1'})},
};
`
	got := runDetectScript(t, body)
	if got.Passkey {
		t.Fatal("plain login route was misread as a passkey step")
	}
	if got.Captcha {
		t.Fatal("plain login route was misread as a captcha")
	}
}

// runClickScript executes clickLabelExpr against a stub page and reports
// whether a control was clicked and which one.
func runClickScript(t *testing.T, label, body string) (clicked bool, hit string) {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(clickLabelExpr(label))
	if err != nil {
		t.Fatal(err)
	}
	harness := body + `
globalThis.__hit = '';
console.log(JSON.stringify((0,eval)(` + string(quoted) + `) ? globalThis.__hit : ''));
`
	path := filepath.Join(t.TempDir(), "click.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	return got != "", got
}

func clickStubDoc(visible, hidden string) string {
	var pushes []string
	if visible != "" {
		pushes = append(pushes, "nodes.push(make("+strconv.Quote(visible)+", false));")
	}
	if hidden != "" {
		pushes = append(pushes, "nodes.push(make("+strconv.Quote(hidden)+", true));")
	}
	return `
const style = (el) => (el.hidden
  ? {display: 'none', visibility: 'hidden', opacity: '0'}
  : {display: 'block', visibility: 'visible', opacity: '1'});
const make = (text, hidden) => ({
  hidden: hidden,
  disabled: false,
  readOnly: false,
  innerText: text,
  textContent: text,
  ownerDocument: null,
  getAttribute: () => null,
  getBoundingClientRect: () => (hidden ? {width: 0, height: 0} : {width: 80, height: 24}),
  click: function () { globalThis.__hit = this.innerText; },
});
const nodes = [];
` + strings.Join(pushes, "\n") + `
const doc = {
  querySelectorAll: () => nodes,
  defaultView: {getComputedStyle: style},
};
nodes.forEach(n => { n.ownerDocument = doc; });
globalThis.location = {href: 'https://github.com/login', pathname: '/login'};
globalThis.document = doc;
`
}

// TestClickScriptClicksExactVisibleLabel covers the method picker: only the
// visible control with the exact text is clicked.
func TestClickScriptClicksExactVisibleLabel(t *testing.T) {
	clicked, hit := runClickScript(t, "Authenticator app", clickStubDoc("Authenticator app", ""))
	if !clicked || hit != "Authenticator app" {
		t.Fatalf("clicked = %v hit = %q", clicked, hit)
	}
}

// TestClickScriptIgnoresHiddenAndNearMatches proves the click cannot hit a
// hidden control or a label that merely contains the wanted text.
func TestClickScriptIgnoresHiddenAndNearMatches(t *testing.T) {
	if clicked, _ := runClickScript(t, "Authenticator app", clickStubDoc("", "Authenticator app")); clicked {
		t.Fatal("hidden control was clicked")
	}
	if clicked, _ := runClickScript(t, "Authenticator app", clickStubDoc("Use Authenticator app instead", "")); clicked {
		t.Fatal("near-match label was clicked")
	}
}

func runHasScript(t *testing.T, label, body string) bool {
	t.Helper()
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(hasLabelExpr(label))
	if err != nil {
		t.Fatal(err)
	}
	harness := body + "\nconsole.log(JSON.stringify((0,eval)(" + string(quoted) + ")));\n"
	path := filepath.Join(t.TempDir(), "has.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got bool
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	return got
}

func TestHasScriptSeesOnlyVisibleExactLabels(t *testing.T) {
	if !runHasScript(t, "Authenticator app", clickStubDoc("Authenticator app", "")) {
		t.Fatal("visible exact label was not found")
	}
	if runHasScript(t, "Authenticator app", clickStubDoc("", "Authenticator app")) {
		t.Fatal("hidden label was reported present")
	}
	if runHasScript(t, "Authenticator app", clickStubDoc("Authenticator app now", "")) {
		t.Fatal("near-match label was reported present")
	}
}

// detectStubDoc builds a page with one text field and one password field. It
// lets the detect script exercise field matching without a browser.
func detectStubDoc(name, aria string) string {
	return `
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const mk = (type, name, aria) => ({
  type: type,
  name: name,
  id: name,
  placeholder: '',
  autocomplete: '',
  disabled: false,
  readOnly: false,
  ownerDocument: null,
  getAttribute: (n) => (n === 'aria-label' ? aria : null),
  setAttribute: () => {},
  getBoundingClientRect: () => ({width: 120, height: 24}),
});
const user = mk('text', ` + strconv.Quote(name) + `, ` + strconv.Quote(aria) + `);
const pass = mk('password', 'pw', '비밀번호');
const doc = {
  querySelectorAll: () => [user, pass],
  querySelector: () => null,
  defaultView: {getComputedStyle: style},
};
user.ownerDocument = doc;
pass.ownerDocument = doc;
globalThis.location = {href: 'https://nid.naver.com/nidlogin.login', pathname: '/nidlogin.login'};
globalThis.document = doc;
`
}

// TestDetectFindsNonEnglishIDField covers Naver: the ID field is name=id with
// an aria-label of "아이디 또는 전화번호" and no English hint.
func TestDetectFindsNonEnglishIDField(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	quoted, err := json.Marshal(exprDetect)
	if err != nil {
		t.Fatal(err)
	}
	harness := detectStubDoc("id", "아이디 또는 전화번호") + "\nconsole.log(JSON.stringify((0,eval)(" + string(quoted) + ")));\n"
	path := filepath.Join(t.TempDir(), "detect-user.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got struct {
		User bool `json:"user"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	if !got.User {
		t.Fatal("name=id field was not treated as the username")
	}
}

func TestDetectTreatsGooglePasskeyRoute(t *testing.T) {
	body := `
globalThis.location = {href: 'https://accounts.google.com/v3/signin/challenge/pk?x=1', pathname: '/v3/signin/challenge/pk'};
globalThis.document = {
  querySelectorAll: () => [],
  defaultView: {getComputedStyle: () => ({display: 'block', visibility: 'visible', opacity: '1'})},
};
`
	got := runDetectScript(t, body)
	passkey, pass := got.Passkey, got.Pass
	if pass || !passkey {
		t.Fatalf("passkey = %v pass = %v", passkey, pass)
	}
}

func TestDetectCollapsedPassword(t *testing.T) {
	const body = `
const style = e => ({display:'block',visibility:'visible',opacity:'1',overflowY:'hidden'});
const doc = {defaultView:{getComputedStyle:style},querySelector:()=>null,
 querySelectorAll:sel=>sel==='input'?[user,pass]:[]};
const base = {ownerDocument:doc, getBoundingClientRect:()=>({width:460,height:19}),
 getAttribute:()=>'', setAttribute:()=>{}};
const user = {...base,type:'text',id:'account_name'};
const pass = {...base,type:'password',id:'password',parentElement:{clientHeight:0,getAttribute:()=>''}};
globalThis.document=doc;
`
	for _, c := range []struct {
		setup string
		want  bool
	}{
		{"", false}, {"pass.parentElement.clientHeight=56;", true},
		{"pass.parentElement.clientHeight=56; pass.parentElement.getAttribute=()=>'true';", false},
	} {
		got := runDetectScript(t, body+c.setup)
		if !got.User || got.Pass != c.want {
			t.Fatalf("unexpected split-form detection %+v", got)
		}
	}
}

func TestDetectPinnedIdentifierEvidence(t *testing.T) {
	const body = `
const doc = {defaultView:{getComputedStyle:e=>({display:'block',visibility:'visible',opacity:'1'})},
 querySelectorAll:s=>s==='input'?[user,pass]:[],querySelector:()=>null};
const group={querySelectorAll:s=>[pass]};
const base = {ownerDocument:doc, getBoundingClientRect:()=>({width:200,height:30}),
 getAttribute:()=>'',setAttribute:()=>{}};
const user = {...base,type:'email',parentElement:group};
const pass = {...base,type:'password',tabIndex:-1,autocomplete:'current-password',
 parentElement:{getAttribute:()=> 'true'},closest:s=>group};
globalThis.document=doc;
`
	if !runDetectScript(t, body).Split {
		t.Error("missed pinned split-form evidence")
	}
	for _, setup := range []string{"pass.autocomplete='new-password'", "group.querySelectorAll=()=>[pass,pass]", "pass.tabIndex=0", "pass.closest=()=>null"} {
		if runDetectScript(t, body+setup).Split {
			t.Error("accepted ambiguous or unrelated input")
		}
	}
}
