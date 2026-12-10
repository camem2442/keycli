package broker

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/derive"
	"github.com/camem2442/keycli/internal/middleware/audit"
)

const (
	testToken    = "test-token-value"
	testKey      = "0123456789abcdef0123456789abcdef"
	testPurpose  = "mocktimer-pin"
	testMaterial = "mocktimer-account-erasure/v1\x00config\x00key-pin"
	testVector   = "8caa1fb72d9f789b8ecfa54fcebf2d62ebf502205154906c1883da61df2cca4b"
)

type fakeGetter struct {
	value []byte
	err   error
}

func (f *fakeGetter) GetWithSource(context.Context, string) ([]byte, string, string, error) {
	return f.value, "test", "fake", f.err
}

func newTestServer(t *testing.T, getter derive.Getter) (*Server, string) {
	t.Helper()
	home := t.TempDir()
	writer := audit.NewWriter(home, config.Config{}, func(string) {})
	return &Server{
		Token:  testToken,
		Getter: getter,
		Purposes: map[string]derive.Spec{
			testPurpose: {Purpose: testPurpose, Key: testKey, Material: []byte(testMaterial)},
		},
		Audit: writer,
		Now:   func() time.Time { return time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC) },
		PID:   4242,
	}, filepath.Join(home, ".kc", "audit.log")
}

func do(t *testing.T, s *Server, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r io.Reader
	if body != "" {
		r = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, r)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func authHeader() map[string]string {
	return map[string]string{"Authorization": "Bearer " + testToken}
}

func TestDeriveReturnsPinnedValueAndNoSecret(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	rec := do(t, s, http.MethodPost, PathDerive, `{"purpose":"`+testPurpose+`"}`, authHeader())
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d body %s", rec.Code, rec.Body.String())
	}
	var out deriveResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Hex != testVector {
		t.Fatalf("got %s, want %s", out.Hex, testVector)
	}
	if strings.Contains(rec.Body.String(), testKey) {
		t.Fatal("response leaked the key")
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("derived value must not be cacheable")
	}
}

func TestAuthIsRequired(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	for _, headers := range []map[string]string{
		nil,
		{"Authorization": "Bearer wrong"},
		{"Authorization": testToken},
	} {
		rec := do(t, s, http.MethodPost, PathDerive, `{"purpose":"`+testPurpose+`"}`, headers)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("headers %v: status %d, want 401", headers, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodGet, PathHealth, "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("health without token: %d", rec.Code)
	}
}

func TestUnlistedPurposeIsForbidden(t *testing.T) {
	s, auditPath := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	rec := do(t, s, http.MethodPost, PathDerive, `{"purpose":"other"}`, authHeader())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status %d", rec.Code)
	}
	lines := readAudit(t, auditPath)
	if len(lines) != 1 || lines[0].Name != "other" || lines[0].Outcome != "denied" {
		t.Fatalf("unexpected audit: %+v", lines)
	}
}

func TestUnknownFieldAndOversizedBodyAreRejected(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	if rec := do(t, s, http.MethodPost, PathDerive, `{"purpose":"`+testPurpose+`","message":"chosen"}`, authHeader()); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field: status %d", rec.Code)
	}
	big := `{"purpose":"` + strings.Repeat("a", MaxBodyBytes) + `"}`
	if rec := do(t, s, http.MethodPost, PathDerive, big, authHeader()); rec.Code != http.StatusBadRequest {
		t.Fatalf("oversized body: status %d", rec.Code)
	}
}

func TestOriginMustBeLoopback(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	body := `{"purpose":"` + testPurpose + `"}`
	evil := authHeader()
	evil["Origin"] = "https://evil.example"
	if rec := do(t, s, http.MethodPost, PathDerive, body, evil); rec.Code != http.StatusForbidden {
		t.Fatalf("remote origin: status %d, want 403", rec.Code)
	}
	local := authHeader()
	local["Origin"] = "http://127.0.0.1:5173"
	if rec := do(t, s, http.MethodPost, PathDerive, body, local); rec.Code != http.StatusOK {
		t.Fatalf("loopback origin: status %d", rec.Code)
	}
}

func TestValueReadPathsDoNotExist(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	for _, path := range []string{"/v1/get", "/v1/secrets", "/", PathDerive + "/" + testPurpose} {
		if rec := do(t, s, http.MethodGet, path, "", authHeader()); rec.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d, want 404", path, rec.Code)
		}
	}
	if rec := do(t, s, http.MethodGet, PathDerive, "", authHeader()); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET derive: status %d", rec.Code)
	}
}

func TestKeyRejectionIsFailClosedAndAudited(t *testing.T) {
	s, auditPath := newTestServer(t, &fakeGetter{value: []byte("short")})
	rec := do(t, s, http.MethodPost, PathDerive, `{"purpose":"`+testPurpose+`"}`, authHeader())
	if rec.Code != http.StatusConflict {
		t.Fatalf("status %d, want 409", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "short") {
		t.Fatal("response leaked key material")
	}
	lines := readAudit(t, auditPath)
	if len(lines) != 1 || lines[0].Reason != "key_too_short" {
		t.Fatalf("unexpected audit: %+v", lines)
	}
}

func TestPurposesListsOnlyExposedNames(t *testing.T) {
	s, _ := newTestServer(t, &fakeGetter{value: []byte(testKey)})
	rec := do(t, s, http.MethodGet, PathPurposes, "", authHeader())
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if rec.Body.String() != "{\"purposes\":[\""+testPurpose+"\"]}\n" {
		t.Fatalf("unexpected body %q", rec.Body.String())
	}
}

func readAudit(t *testing.T, path string) []audit.Record {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read audit: %v", err)
	}
	var out []audit.Record
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if line == "" {
			continue
		}
		var rec audit.Record
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatal(err)
		}
		out = append(out, rec)
	}
	return out
}
