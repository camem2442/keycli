package login

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/kcerrors"
)

func targetListServer(t *testing.T, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/json/list" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestResolveCDPPassesPageTargetThrough(t *testing.T) {
	raw := "ws://127.0.0.1:9222/devtools/page/ABC"

	got, err := ResolveCDP(context.Background(), raw, "github.com", false)
	if err != nil {
		t.Fatalf("ResolveCDP: %v", err)
	}
	if got != raw {
		t.Fatalf("got %q, want %q", got, raw)
	}
}

func TestResolveCDPPicksTheApprovedSite(t *testing.T) {
	endpoint := targetListServer(t, `[
      {"id":"p1","type":"page","url":"https://console.cloud.google.com/","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/P1"},
      {"id":"p2","type":"page","url":"https://github.com/login","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/P2"}
    ]`)

	got, err := ResolveCDP(context.Background(), endpoint, "github.com", false)
	if err != nil {
		t.Fatalf("ResolveCDP: %v", err)
	}
	if got != "ws://127.0.0.1:9222/devtools/page/P2" {
		t.Fatalf("picked the wrong page: %q", got)
	}
}

func TestResolveCDPRefusesAmbiguousPages(t *testing.T) {
	endpoint := targetListServer(t, `[
      {"id":"p1","type":"page","url":"https://github.com/login","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/P1"},
      {"id":"p2","type":"page","url":"https://github.com/settings","webSocketDebuggerUrl":"ws://127.0.0.1:9222/devtools/page/P2"}
    ]`)

	_, err := ResolveCDP(context.Background(), endpoint, "github.com", false)
	if err == nil || !strings.Contains(err.Error(), "pass --cdp") {
		t.Fatalf("expected an ambiguity error, got %v", err)
	}
	if kcerrors.Code(err) != kcerrors.ExitUsage {
		t.Fatalf("ambiguity should be a usage error, got code %d", kcerrors.Code(err))
	}
}

func TestResolveCDPRejectsRemoteEndpoint(t *testing.T) {
	_, err := ResolveCDP(context.Background(), "http://192.0.2.10:9222", "github.com", false)
	if err == nil {
		t.Fatal("expected a loopback rejection")
	}
	if kcerrors.Code(err) != kcerrors.ExitUsage {
		t.Fatalf("remote endpoint should be a usage error, got code %d", kcerrors.Code(err))
	}
}
