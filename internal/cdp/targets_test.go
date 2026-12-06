package cdp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestValidateEndpoint(t *testing.T) {
	for _, tc := range []struct {
		name    string
		in      string
		want    string
		wantErr bool
	}{
		{"base", "http://127.0.0.1:9222", "http://127.0.0.1:9222", false},
		{"json list", "http://127.0.0.1:9222/json/list", "http://127.0.0.1:9222", false},
		{"localhost", "http://localhost:9333/", "http://localhost:9333", false},
		{"ipv6 loopback", "http://[::1]:9222", "http://[::1]:9222", false},
		{"remote host", "http://192.0.2.10:9222", "", true},
		{"missing port", "http://127.0.0.1", "", true},
		{"userinfo", "http://user:pass@127.0.0.1:9222", "", true},
		{"ws scheme", "ws://127.0.0.1:9222", "", true},
		{"unexpected path", "http://127.0.0.1:9222/json/version", "", true},
		{"query", "http://127.0.0.1:9222/?x=1", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ValidateEndpoint(tc.in)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func targetServer(t *testing.T, body string, status int) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(status)
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func pageList(port int) string {
	return fmt.Sprintf(`[
  {"id":"p1","type":"page","title":"Sign in","url":"https://github.com/login","webSocketDebuggerUrl":"ws://127.0.0.1:%d/devtools/page/P1"},
  {"id":"p2","type":"page","title":"Console","url":"https://console.cloud.google.com/","webSocketDebuggerUrl":"ws://127.0.0.1:%d/devtools/page/P2"},
  {"id":"b1","type":"browser","url":"","webSocketDebuggerUrl":"ws://127.0.0.1:%d/devtools/browser/B1"},
  {"id":"w1","type":"service_worker","url":"https://example.com/sw.js","webSocketDebuggerUrl":"ws://127.0.0.1:%d/devtools/page/W1"},
  {"id":"bad","type":"page","title":"remote","url":"https://example.com/","webSocketDebuggerUrl":"ws://192.0.2.10:9222/devtools/page/BAD"}
]`, port, port, port, port)
}

func TestListTargetsKeepsOnlyLoopbackPages(t *testing.T) {
	endpoint := targetServer(t, pageList(9222), http.StatusOK)

	targets, err := ListTargets(context.Background(), endpoint)
	if err != nil {
		t.Fatalf("ListTargets: %v", err)
	}
	if len(targets) != 2 {
		t.Fatalf("expected 2 page targets, got %d: %+v", len(targets), targets)
	}
	if targets[0].WSURL != "ws://127.0.0.1:9222/devtools/page/P1" {
		t.Fatalf("unexpected first target: %+v", targets[0])
	}
}

func TestListTargetsRejectsBadStatus(t *testing.T) {
	endpoint := targetServer(t, `[]`, http.StatusForbidden)

	if _, err := ListTargets(context.Background(), endpoint); err == nil {
		t.Fatal("expected a status error")
	}
}

func TestResolvePageTargetSingleMatch(t *testing.T) {
	endpoint := targetServer(t, pageList(9222), http.StatusOK)

	got, err := ResolvePageTarget(context.Background(), endpoint, func(t PageTarget) bool {
		return strings.Contains(t.URL, "console.cloud.google.com")
	})
	if err != nil {
		t.Fatalf("ResolvePageTarget: %v", err)
	}
	if got.ID != "p2" {
		t.Fatalf("unexpected target: %+v", got)
	}
}

func TestResolvePageTargetNoMatchListsPages(t *testing.T) {
	endpoint := targetServer(t, pageList(9222), http.StatusOK)

	_, err := ResolvePageTarget(context.Background(), endpoint, func(PageTarget) bool { return false })
	if err == nil {
		t.Fatal("expected a no-match error")
	}
	if !strings.Contains(err.Error(), "github.com/login") {
		t.Fatalf("error should list the open pages, got %v", err)
	}
}

func TestResolvePageTargetAmbiguous(t *testing.T) {
	endpoint := targetServer(t, pageList(9222), http.StatusOK)

	_, err := ResolvePageTarget(context.Background(), endpoint, func(PageTarget) bool { return true })
	if err == nil {
		t.Fatal("expected an ambiguity error")
	}
	if !strings.Contains(err.Error(), "pass --cdp") {
		t.Fatalf("error should ask for an explicit page target, got %v", err)
	}
}

func TestResolvePageTargetEmpty(t *testing.T) {
	endpoint := targetServer(t, `[]`, http.StatusOK)

	_, err := ResolvePageTarget(context.Background(), endpoint, func(PageTarget) bool { return true })
	if err == nil || !strings.Contains(err.Error(), "no page targets") {
		t.Fatalf("expected an empty-browser error, got %v", err)
	}
}
