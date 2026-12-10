package servecmd

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/kcerrors"
)

func testApp(t *testing.T) *app.App {
	t.Helper()
	return &app.App{
		Home: t.TempDir(),
		Config: config.Config{Derive: map[string]config.DeriveSpec{
			"known": {Key: "key-name", Material: "material"},
		}},
	}
}

func TestServeRefusesUnsafeStartup(t *testing.T) {
	a := testApp(t)
	cases := []struct {
		name string
		opts serveOptions
	}{
		{"no purpose", serveOptions{Listen: "127.0.0.1:0", TTL: time.Minute}},
		{"ttl too long", serveOptions{Listen: "127.0.0.1:0", TTL: 2 * time.Hour, Purposes: []string{"known"}}},
		{"ttl zero", serveOptions{Listen: "127.0.0.1:0", Purposes: []string{"known"}}},
		{"public listen without tls", serveOptions{Listen: "0.0.0.0:8787", TTL: time.Minute, Purposes: []string{"known"}}},
		{"tls halves", serveOptions{Listen: "0.0.0.0:8787", TTL: time.Minute, Purposes: []string{"known"}, CertFile: "c.pem"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := runServe(context.Background(), a, tc.opts)
			if !errors.Is(err, kcerrors.ErrUsage) {
				t.Fatalf("got %v, want ErrUsage", err)
			}
		})
	}
}

func TestServeRefusesUnknownPurpose(t *testing.T) {
	err := runServe(context.Background(), testApp(t), serveOptions{
		Listen: "127.0.0.1:0", TTL: time.Minute, Purposes: []string{"unknown"},
	})
	if !errors.Is(err, kcerrors.ErrDenied) {
		t.Fatalf("got %v, want a fail-closed purpose error", err)
	}
}

func TestReadTokenRequiresOwnerOnlyMode(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, "token")
	if err := os.WriteFile(path, []byte("abc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if token, err := readToken(path, home); err != nil || token != "abc" {
		t.Fatalf("got %q, %v", token, err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := readToken(path, home); !errors.Is(err, kcerrors.ErrDenied) {
		t.Fatalf("got %v, want ErrDenied", err)
	}
	if _, err := readToken(filepath.Join(home, "missing"), home); !errors.Is(err, kcerrors.ErrBlocked) {
		t.Fatalf("got %v, want ErrBlocked", err)
	}
}

func TestStatusErrorMapsRefusals(t *testing.T) {
	cases := map[int]error{
		http.StatusUnauthorized:        kcerrors.ErrDenied,
		http.StatusForbidden:           kcerrors.ErrDenied,
		http.StatusNotFound:            kcerrors.ErrNotFound,
		http.StatusConflict:            kcerrors.ErrBlocked,
		http.StatusInternalServerError: kcerrors.ErrBlocked,
	}
	for status, want := range cases {
		err := statusError(&http.Response{StatusCode: status})
		if !errors.Is(err, want) {
			t.Fatalf("status %d: got %v, want %v", status, err, want)
		}
	}
}
