package passkey

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"nhooyr.io/websocket"

	"github.com/camem2442/keycli/internal/cdp"
)

// fakeBrowser implements the CDP methods passkey uses.
type fakeBrowser struct {
	mu       sync.Mutex
	origin   string
	href     string
	creds    []RemoteCredential
	rawCreds string
	added    []RemoteCredential
	onClick  func(*fakeBrowser)
	clicked  int
}

func (f *fakeBrowser) serve(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{InsecureSkipVerify: true})
		if err != nil {
			return
		}
		defer conn.Close(websocket.StatusNormalClosure, "")
		ctx := r.Context()
		for {
			_, data, err := conn.Read(ctx)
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
			result := f.handle(t, req.Method, req.Params)
			reply, _ := json.Marshal(map[string]any{"id": req.ID, "result": result})
			if err := conn.Write(ctx, websocket.MessageText, reply); err != nil {
				return
			}
		}
	}))
	url := "ws" + strings.TrimPrefix(srv.URL, "http") + "/devtools/page/test"
	return srv, url
}

func (f *fakeBrowser) handle(t *testing.T, method string, params json.RawMessage) any {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch method {
	case "WebAuthn.enable", "WebAuthn.setUserVerified", "WebAuthn.setAutomaticPresenceSimulation":
		return map[string]any{}
	case "WebAuthn.addVirtualAuthenticator":
		return map[string]any{"authenticatorId": "A1"}
	case "WebAuthn.removeVirtualAuthenticator":
		return map[string]any{}
	case "WebAuthn.getCredentials":
		if f.rawCreds != "" {
			return map[string]any{"credentials": json.RawMessage(f.rawCreds)}
		}
		return map[string]any{"credentials": f.creds}
	case "WebAuthn.addCredential":
		var p struct {
			Credential RemoteCredential `json:"credential"`
		}
		if err := json.Unmarshal(params, &p); err != nil {
			t.Errorf("addCredential params: %v", err)
			return map[string]any{}
		}
		// Chrome echoes the id exactly as it was added (standard Base64), so
		// store it verbatim; canonicalisation must happen on our side.
		f.added = append(f.added, p.Credential)
		f.creds = append(f.creds, p.Credential)
		return map[string]any{}
	case "Runtime.evaluate":
		var p struct {
			Expression string `json:"expression"`
		}
		_ = json.Unmarshal(params, &p)
		expr := p.Expression
		switch {
		case strings.Contains(expr, "location.origin"):
			return evalValue("string", f.origin)
		case strings.Contains(expr, "location.href"):
			return evalValue("string", f.href)
		case strings.Contains(expr, "querySelectorAll"):
			f.clicked++
			if f.onClick != nil {
				f.onClick(f)
			}
			return evalValue("boolean", true)
		default:
			return evalValue("string", "")
		}
	}
	return map[string]any{}
}

func evalValue(typ string, value any) map[string]any {
	return map[string]any{"result": map[string]any{"type": typ, "value": value}}
}

type memSecrets struct {
	values map[string][]byte
	gets   int
	sets   int
}

func (m *memSecrets) Get(_ context.Context, name string) ([]byte, error) {
	m.gets++
	v, ok := m.values[name]
	if !ok {
		return nil, errNoSecret
	}
	return v, nil
}

func (m *memSecrets) Set(_ context.Context, name string, value []byte) error {
	m.sets++
	if m.values == nil {
		m.values = map[string][]byte{}
	}
	m.values[name] = value
	return nil
}

var errNoSecret = &secretError{}

type secretError struct{}

func (*secretError) Error() string { return "no secret" }

func genKey(t *testing.T) ([]byte, string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	cose, err := publicKeyCOSE(der)
	if err != nil {
		t.Fatal(err)
	}
	return der, cose
}

func dialFake(t *testing.T, f *fakeBrowser) (*cdp.Client, func()) {
	t.Helper()
	srv, url := f.serve(t)
	client, err := cdp.Dial(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	return client, func() { client.Close(); srv.Close() }
}

func TestRegisterStoresKeyAndMetadata(t *testing.T) {
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/settings/passkeys"}
	f.onClick = func(f *fakeBrowser) {
		f.creds = append(f.creds, RemoteCredential{
			CredentialID: credID,
			RPID:         "github.com",
			PrivateKey:   base64.StdEncoding.EncodeToString(key),
			UserHandle:   base64.RawURLEncoding.EncodeToString([]byte("uh")),
			SignCount:    0,
			UserName:     "octocat",
		})
	}
	client, done := dialFake(t, f)
	defer done()

	secrets := &memSecrets{}
	home := t.TempDir()
	res, err := Register(context.Background(), client, Options{Site: "github.com", UserName: "octocat"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusRegistered {
		t.Fatalf("status = %s (%s)", res.Status, res.Reason)
	}
	if secrets.sets != 1 {
		t.Fatalf("secret writes = %d", secrets.sets)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Credentials) != 1 {
		t.Fatalf("credentials = %d", len(file.Credentials))
	}
	got := file.Credentials[0]
	if got.RPID != "github.com" || got.CredentialID != credID {
		t.Fatalf("unexpected credential: %+v", got)
	}
	if got.PublicKeyCOSE != cose {
		t.Fatal("stored COSE key does not match the private key")
	}
	stored := secrets.values[got.Secret]
	if !utf8.Valid(stored) {
		t.Fatal("stored secret is not valid UTF-8; the file backend would corrupt it")
	}
	storedKey, err := DecodePrivateKey(string(stored))
	if err != nil {
		t.Fatal(err)
	}
	if string(storedKey) != string(key) {
		t.Fatal("stored secret is not the private key")
	}
}

// textRoundTripSecrets mirrors internal/backend/file: values live as JSON
// strings, so invalid UTF-8 is replaced when the store is written.
type textRoundTripSecrets struct {
	values map[string]string
}

func (t *textRoundTripSecrets) Get(_ context.Context, name string) ([]byte, error) {
	v, ok := t.values[name]
	if !ok {
		return nil, errNoSecret
	}
	return []byte(v), nil
}

func (t *textRoundTripSecrets) Set(_ context.Context, name string, value []byte) error {
	if t.values == nil {
		t.values = map[string]string{}
	}
	blob, err := json.Marshal(string(value))
	if err != nil {
		return err
	}
	var text string
	if err := json.Unmarshal(blob, &text); err != nil {
		return err
	}
	t.values[name] = text
	return nil
}

func TestRegisterAndLoginThroughTextSecretStore(t *testing.T) {
	key, _ := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("text-store-cred"))
	secrets := &textRoundTripSecrets{}
	home := t.TempDir()

	register := &fakeBrowser{origin: "https://github.com", href: "https://github.com/settings/passkeys"}
	register.onClick = func(f *fakeBrowser) {
		f.creds = append(f.creds, RemoteCredential{
			CredentialID: credID,
			RPID:         "github.com",
			PrivateKey:   base64.StdEncoding.EncodeToString(key),
			UserHandle:   base64.RawURLEncoding.EncodeToString([]byte("uh")),
			SignCount:    1,
			UserName:     "octocat",
		})
	}
	client, done := dialFake(t, register)
	defer done()
	res, err := Register(context.Background(), client, Options{Site: "github.com", UserName: "octocat"}, Deps{
		Home: home, Secrets: secrets, Origin: "https://github.com",
		Authorize: func() error { return nil }, Poll: time.Millisecond, Timeout: time.Second,
	})
	if err != nil || res.Status != StatusRegistered {
		t.Fatalf("register = %s (%s) err=%v", res.Status, res.Reason, err)
	}
	for name, value := range secrets.values {
		if !utf8.ValidString(value) {
			t.Fatalf("secret %s is not valid UTF-8", name)
		}
	}

	login := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	login.onClick = func(f *fakeBrowser) {
		for i := range f.creds {
			f.creds[i].SignCount++
		}
	}
	client2, done2 := dialFake(t, login)
	defer done2()
	res, err = Login(context.Background(), client2, Options{Site: "github.com", UserName: "octocat"}, Deps{
		Home: home, Secrets: secrets, Origin: "https://github.com",
		Authorize: func() error { return nil }, Poll: time.Millisecond, Timeout: time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusAsserted {
		t.Fatalf("login = %s (%s)", res.Status, res.Reason)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if file.Credentials[0].SignCount != 2 {
		t.Fatalf("sign count = %d, want 2", file.Credentials[0].SignCount)
	}
}

func TestPrivateKeyEncodingSurvivesTextBackend(t *testing.T) {
	key, _ := genKey(t)
	encoded := EncodePrivateKey(key)
	if strings.Contains(encoded, "\xef\xbf\xbd") {
		t.Fatal("encoded key contains replacement characters")
	}
	// The file backend stores the value as a JSON string. Passing raw DER
	// through that path replaced invalid UTF-8 bytes and made the key
	// undecodable; base64 must round-trip unchanged.
	blob, err := json.Marshal(map[string]string{"value": encoded})
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(blob, &back); err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodePrivateKey(back.Value)
	if err != nil {
		t.Fatal(err)
	}
	if string(decoded) != string(key) {
		t.Fatal("private key changed across a JSON string round-trip")
	}
}

func TestRegisterFailsClosedWithoutGate(t *testing.T) {
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com"}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{}
	if _, err := Register(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:    t.TempDir(),
		Secrets: secrets,
		Origin:  "https://github.com",
	}); err == nil {
		t.Fatal("expected an error without an authorization gate")
	}
	if f.clicked != 0 || secrets.sets != 0 {
		t.Fatalf("gate failure touched the page or the store: clicks=%d sets=%d", f.clicked, secrets.sets)
	}
}

func TestLoginAssertsAndAdvancesSignCount(t *testing.T) {
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, err := SecretName("github.com", credID)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{
			RPID:          "github.com",
			CredentialID:  credID,
			UserName:      "octocat",
			Alg:           AlgES256,
			PublicKeyCOSE: cose,
			Secret:        name,
			SignCount:     3,
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		for i := range f.creds {
			f.creds[i].SignCount++
		}
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}

	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusAsserted {
		t.Fatalf("status = %s (%s)", res.Status, res.Reason)
	}
	if len(f.added) != 1 || canonicalID(t, f.added[0].CredentialID) != credID {
		t.Fatalf("credential was not injected: %+v", f.added)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if file.Credentials[0].SignCount != 4 {
		t.Fatalf("sign count = %d, want 4", file.Credentials[0].SignCount)
	}
}

func TestLoginMatchesCredentialStoredInStandardBase64(t *testing.T) {
	key, cose := genKey(t)
	rawID := []byte{0xfb, 0xff, 0xbf, 0x01}
	canonical := base64.RawURLEncoding.EncodeToString(rawID)
	std := base64.StdEncoding.EncodeToString(rawID) // Chrome's CDP spelling
	if !strings.Contains(std, "+") || !strings.Contains(std, "/") {
		t.Fatalf("test id does not exercise the standard alphabet: %q", std)
	}
	name, err := SecretName("github.com", canonical)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	// Write the older spelling straight to disk; Save would canonicalise it.
	stored := Credential{
		RPID:          "github.com",
		CredentialID:  std,
		UserName:      "octocat",
		Alg:           AlgES256,
		PublicKeyCOSE: cose,
		Secret:        name,
		SignCount:     3,
	}
	if err := os.MkdirAll(filepath.Dir(Path(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(File{V: FileVersion, Credentials: []Credential{stored}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(home), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		for i := range f.creds {
			f.creds[i].SignCount++
		}
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}

	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusAsserted {
		t.Fatalf("status = %s (%s)", res.Status, res.Reason)
	}
	if len(f.added) != 1 || f.added[0].CredentialID != std {
		t.Fatalf("browser did not receive standard Base64: %+v", f.added)
	}
	if canonicalID(t, f.added[0].CredentialID) != canonical {
		t.Fatalf("injected id does not match the stored credential: %+v", f.added)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if file.Credentials[0].SignCount != 4 {
		t.Fatalf("sign count = %d, want 4", file.Credentials[0].SignCount)
	}
}

func canonicalID(t *testing.T, id string) string {
	t.Helper()
	raw, err := decodeCredentialID(id)
	if err != nil {
		t.Fatalf("decode credential id: %v", err)
	}
	return base64.RawURLEncoding.EncodeToString(raw)
}

func TestLoginDoesNotReadKeyWhenOriginMismatches(t *testing.T) {
	home := t.TempDir()
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, _ := SecretName("github.com", credID)
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{RPID: "github.com", CredentialID: credID, Alg: AlgES256, PublicKeyCOSE: cose, Secret: name})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://evil.test", href: "https://evil.test"}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}
	origin, err := BrowserOrigin(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:    home,
		Secrets: secrets,
		Origin:  "https://github.com",
		Authorize: func() error {
			_, authErr := Authorize(approvedConfig(t, true), "github.com", origin, false, nil)
			return authErr
		},
		Poll:    time.Millisecond,
		Timeout: time.Second,
	})
	if err == nil {
		t.Fatal("expected an authorization error")
	}
	if res.Status != StatusDenied || res.Reason != ReasonOriginMismatch {
		t.Fatalf("result = %+v", res)
	}
	if secrets.gets != 0 || f.clicked != 0 {
		t.Fatalf("mismatched origin read the key or clicked: gets=%d clicks=%d", secrets.gets, f.clicked)
	}
}

func TestLoginRejectsTamperedSecretReference(t *testing.T) {
	home := t.TempDir()
	if err := Save(home, File{V: FileVersion, Credentials: []Credential{{
		RPID:         "github.com",
		CredentialID: base64.RawURLEncoding.EncodeToString([]byte("credential-1")),
		Alg:          AlgES256,
		Secret:       "github", // an unrelated secret
	}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(home); err == nil {
		t.Fatal("metadata pointing at another secret was accepted")
	}
}

func TestRegisterRejectsCredentialForAnotherRP(t *testing.T) {
	key, _ := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/settings/passkeys"}
	f.onClick = func(f *fakeBrowser) {
		f.creds = append(f.creds, RemoteCredential{
			CredentialID: credID,
			RPID:         "example.com",
			PrivateKey:   base64.StdEncoding.EncodeToString(key),
			SignCount:    1,
		})
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{}
	home := t.TempDir()
	res, err := Register(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusFailed || res.Reason != ReasonRPMismatch {
		t.Fatalf("result = %+v", res)
	}
	if secrets.sets != 0 {
		t.Fatalf("a foreign-RP key was stored: sets=%d", secrets.sets)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(file.Credentials) != 0 {
		t.Fatalf("metadata was written for a foreign RP: %+v", file.Credentials)
	}
}

func TestLoginAcceptsAuthenticatorWithoutCounter(t *testing.T) {
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, err := SecretName("github.com", credID)
	if err != nil {
		t.Fatal(err)
	}
	home := t.TempDir()
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{
			RPID:          "github.com",
			CredentialID:  credID,
			Alg:           AlgES256,
			PublicKeyCOSE: cose,
			Secret:        name,
			SignCount:     -1, // the authenticator reports 0 forever
		})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		// Leave the counter at 0 but move the page, as a non-counter
		// authenticator would.
		f.href = "https://github.com/dashboard"
		for i := range f.creds {
			f.creds[i].SignCount = 0
		}
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusAsserted {
		t.Fatalf("status = %s (%s)", res.Status, res.Reason)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if file.Credentials[0].SignCount != -1 {
		t.Fatalf("counter-only credential was rewritten: %d", file.Credentials[0].SignCount)
	}
}

func TestCredentialsDecodeMissingCounterAsZero(t *testing.T) {
	// Chrome always sends signCount today, but the decoder must not fail if a
	// build omits it. 0 is the only safe reading, so a counter credential then
	// requires an increment before login is accepted.
	f := &fakeBrowser{
		origin:   "https://github.com",
		href:     "https://github.com",
		rawCreds: `[{"credentialId":"abc","rpId":"github.com","privateKey":"a2V5","isResidentCredential":true}]`,
	}
	client, done := dialFake(t, f)
	defer done()
	auth, err := NewAuthenticator(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := auth.Credentials(context.Background())
	if err != nil {
		t.Fatalf("missing signCount did not decode: %v", err)
	}
	if len(creds) != 1 || creds[0].SignCount != 0 {
		t.Fatalf("unexpected credentials: %+v", creds)
	}
}

func TestCredentialsDecodeNegativeCounter(t *testing.T) {
	f := &fakeBrowser{
		origin:   "https://github.com",
		href:     "https://github.com",
		rawCreds: `[{"credentialId":"abc","rpId":"github.com","privateKey":"a2V5","isResidentCredential":true,"signCount":-1}]`,
	}
	client, done := dialFake(t, f)
	defer done()
	auth, err := NewAuthenticator(context.Background(), client)
	if err != nil {
		t.Fatal(err)
	}
	creds, err := auth.Credentials(context.Background())
	if err != nil {
		t.Fatalf("signCount -1 did not decode: %v", err)
	}
	if len(creds) != 1 || creds[0].SignCount != -1 {
		t.Fatalf("unexpected credentials: %+v", creds)
	}
}

func TestLoginRechecksOriginBeforeReadingKey(t *testing.T) {
	home := t.TempDir()
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, _ := SecretName("github.com", credID)
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{RPID: "github.com", CredentialID: credID, Alg: AlgES256, PublicKeyCOSE: cose, Secret: name})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://evil.test", href: "https://evil.test"}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com", // gate was checked for this origin
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   50 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected the origin re-check to fail")
	}
	if res.Status != StatusDenied || res.Reason != ReasonOriginMismatch {
		t.Fatalf("result = %+v", res)
	}
	if secrets.gets != 0 {
		t.Fatalf("key was read after the origin changed: gets=%d", secrets.gets)
	}
}

func TestRegisterRechecksOriginBeforeStoringKey(t *testing.T) {
	key, _ := genKey(t)
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/settings/passkeys"}
	f.onClick = func(f *fakeBrowser) {
		f.creds = append(f.creds, RemoteCredential{
			CredentialID: base64.RawURLEncoding.EncodeToString([]byte("credential-1")),
			RPID:         "github.com",
			PrivateKey:   base64.StdEncoding.EncodeToString(key),
		})
		f.origin = "https://evil.test" // navigate away while the key is created
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{}
	res, err := Register(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      t.TempDir(),
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err == nil {
		t.Fatal("expected the origin re-check to fail")
	}
	if res.Status != StatusDenied || res.Reason != ReasonOriginMismatch {
		t.Fatalf("result = %+v", res)
	}
	if secrets.sets != 0 {
		t.Fatalf("key was stored after the origin changed: sets=%d", secrets.sets)
	}
}

func TestLoginRequiresCounterIncrement(t *testing.T) {
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, _ := SecretName("github.com", credID)
	home := t.TempDir()
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{RPID: "github.com", CredentialID: credID, Alg: AlgES256, PublicKeyCOSE: cose, Secret: name, SignCount: 3})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		// The page moved but the counter did not advance: no assertion proof.
		f.href = "https://github.com/dashboard"
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   40 * time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonTimeout {
		t.Fatalf("result = %+v", res)
	}
}

func TestLoginDetectsSignCountRegressionAndMarksSuspect(t *testing.T) {
	key, cose := genKey(t)
	credID := base64.RawURLEncoding.EncodeToString([]byte("credential-1"))
	name, _ := SecretName("github.com", credID)
	home := t.TempDir()
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{RPID: "github.com", CredentialID: credID, Alg: AlgES256, PublicKeyCOSE: cose, Secret: name, SignCount: 5})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		for i := range f.creds {
			f.creds[i].SignCount = 3
		}
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{name: []byte(EncodePrivateKey(key))}}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonSignCountRegression {
		t.Fatalf("result = %+v", res)
	}
	file, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if !file.Credentials[0].Suspect {
		t.Fatal("regressed credential was not marked suspect")
	}
	if file.Credentials[0].SignCount != 5 {
		t.Fatalf("counter was overwritten: %d", file.Credentials[0].SignCount)
	}
}

func TestLoginRejectsAmbiguousCredentials(t *testing.T) {
	home := t.TempDir()
	key, cose := genKey(t)
	for _, id := range []string{"one", "two"} {
		credID := base64.RawURLEncoding.EncodeToString([]byte(id))
		name, _ := SecretName("github.com", credID)
		if _, err := Update(home, func(f *File) error {
			f.Upsert(Credential{RPID: "github.com", CredentialID: credID, UserName: id, Alg: AlgES256, PublicKeyCOSE: cose, Secret: name})
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	_ = key
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusNeedsUser || res.Reason != ReasonAmbiguousCredential {
		t.Fatalf("result = %+v", res)
	}
	if secrets.gets != 0 || f.clicked != 0 {
		t.Fatalf("ambiguous choice touched the key or the page: gets=%d clicks=%d", secrets.gets, f.clicked)
	}
}

func TestLoginPrefersUsableCredentialOverSuspect(t *testing.T) {
	key, cose := genKey(t)
	validID := base64.RawURLEncoding.EncodeToString([]byte("valid"))
	suspectID := base64.RawURLEncoding.EncodeToString([]byte("suspect"))
	validName, _ := SecretName("github.com", validID)
	suspectName, _ := SecretName("github.com", suspectID)
	home := t.TempDir()
	if _, err := Update(home, func(f *File) error {
		f.Upsert(Credential{RPID: "github.com", CredentialID: suspectID, UserName: "old", Alg: AlgES256, PublicKeyCOSE: cose, Secret: suspectName, Suspect: true})
		f.Upsert(Credential{RPID: "github.com", CredentialID: validID, UserName: "current", Alg: AlgES256, PublicKeyCOSE: cose, Secret: validName, SignCount: 2})
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f := &fakeBrowser{origin: "https://github.com", href: "https://github.com/login"}
	f.onClick = func(f *fakeBrowser) {
		if len(f.creds) != 1 || canonicalID(t, f.creds[0].CredentialID) != validID {
			t.Errorf("wrong credential injected: %+v", f.creds)
		}
		for i := range f.creds {
			f.creds[i].SignCount++
		}
	}
	client, done := dialFake(t, f)
	defer done()
	secrets := &memSecrets{values: map[string][]byte{validName: []byte(EncodePrivateKey(key))}}
	res, err := Login(context.Background(), client, Options{Site: "github.com"}, Deps{
		Home:      home,
		Secrets:   secrets,
		Origin:    "https://github.com",
		Authorize: func() error { return nil },
		Poll:      time.Millisecond,
		Timeout:   time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Status != StatusAsserted {
		t.Fatalf("result = %+v", res)
	}
}
