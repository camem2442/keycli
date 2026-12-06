package interactive

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/resolve"
)

type fakeBackend struct {
	values   map[string][]byte
	items    []backend.Item
	getErr   error
	listErr  error
	setErr   error
	setName  string
	setValue []byte
	setMeta  backend.Meta
	caps     backend.Capabilities
}

func (f *fakeBackend) InstanceName() string { return "fake" }
func (f *fakeBackend) Kind() string         { return "fake" }
func (f *fakeBackend) Caps() backend.Capabilities {
	caps := f.caps
	caps.CanWrite, caps.CanList = true, true
	return caps
}
func (f *fakeBackend) Available(context.Context) (bool, string, error) { return true, "", nil }
func (f *fakeBackend) Get(_ context.Context, name string) ([]byte, error) {
	if f.getErr != nil {
		return nil, f.getErr
	}
	v, ok := f.values[name]
	if !ok {
		return nil, fmt.Errorf("%w: %s", kcerrors.ErrNotFound, name)
	}
	return v, nil
}
func (f *fakeBackend) List(context.Context) ([]backend.Item, error) {
	if f.listErr != nil {
		return nil, f.listErr
	}
	return f.items, nil
}
func (f *fakeBackend) Set(_ context.Context, name string, value []byte, meta backend.Meta) error {
	if f.setErr != nil {
		return f.setErr
	}
	f.setName, f.setValue, f.setMeta = name, value, meta
	if f.values == nil {
		f.values = map[string][]byte{}
	}
	f.values[name] = value
	return nil
}
func (f *fakeBackend) Delete(context.Context, string) error { return nil }

func interactiveApp(t *testing.T, b backend.Backend) *app.App {
	t.Helper()
	home := t.TempDir()
	cfg := config.Default(home)
	a := &app.App{Home: home, Config: cfg, ConfigPath: filepath.Join(home, "config.toml")}
	a.Resolver = resolve.New(cfg, []backend.Backend{b}, home, func(string) {})
	return a
}

func TestManagerWindow(t *testing.T) {
	for _, tc := range []struct {
		name               string
		cursor, total, max int
		wantStart, wantEnd int
	}{
		{"empty", 0, 0, 4, 0, 0},
		{"fits", 0, 2, 4, 0, 2},
		{"first page", 1, 10, 4, 0, 4},
		{"scrolled", 5, 10, 4, 2, 6},
		{"last page", 9, 10, 4, 6, 10},
		{"clamps tiny display", 3, 10, 0, 3, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			start, end := managerWindow(tc.cursor, tc.total, tc.max)
			if start != tc.wantStart || end != tc.wantEnd {
				t.Fatalf("window = (%d,%d), want (%d,%d)", start, end, tc.wantStart, tc.wantEnd)
			}
		})
	}
}

func TestRenderManagerShowsSelectionDetailsAndBadges(t *testing.T) {
	expires := "2026-12-31"
	items := []resolve.ListItem{
		{Name: "alpha", Backend: "store", Aliases: []string{"a"}, Note: "first"},
		{Name: "beta", Backend: "env", Source: "env", PolicyDenied: true, Expires: &expires},
	}
	out := renderManager(items, items, 1, 0, 2, "", "", false)
	for _, want := range []string{"alpha", "beta", "❯", "[policy-denied]", "env (env)", "만료일:", expires, "저장소:"} {
		if !bytes.Contains([]byte(out), []byte(want)) {
			t.Fatalf("render missing %q:\n%s", want, out)
		}
	}
}

func TestRenderManagerEmptyAndWindow(t *testing.T) {
	items := []resolve.ListItem{{Name: "s0"}, {Name: "s1"}, {Name: "s2"}}
	out := renderManager(items, items, 2, 1, 2, "", "", false)
	if bytes.Contains([]byte(out), []byte("s0")) {
		t.Fatalf("off-window item rendered:\n%s", out)
	}
	if !bytes.Contains([]byte(out), []byte("s2")) {
		t.Fatalf("selected item missing:\n%s", out)
	}

	empty := renderManager(nil, nil, 0, 0, 0, "missing", "", false)
	if !bytes.Contains([]byte(empty), []byte("일치하는 시크릿이 없습니다")) {
		t.Fatalf("empty list message missing:\n%s", empty)
	}
	if !bytes.Contains([]byte(empty), []byte("missing")) {
		t.Fatalf("query missing:\n%s", empty)
	}
}

func TestRenderManagerStatusColor(t *testing.T) {
	items := []resolve.ListItem{{Name: "alpha"}}
	ok := renderManager(items, items, 0, 0, 1, "", "완료", false)
	if !bytes.Contains([]byte(ok), []byte(Green+"완료")) {
		t.Fatalf("success status not green:\n%s", ok)
	}
	bad := renderManager(items, items, 0, 0, 1, "", "실패", true)
	if !bytes.Contains([]byte(bad), []byte(Red+"실패")) {
		t.Fatalf("error status not red:\n%s", bad)
	}
}

func TestCopySecretPaths(t *testing.T) {
	value := []byte("s3cret")
	a := interactiveApp(t, &fakeBackend{values: map[string][]byte{"demo": value}})

	msg, isErr := copySecret(context.Background(), a, "demo", nil)
	if !isErr || !bytes.Contains([]byte(msg), []byte("차단")) {
		t.Fatalf("nil copy func = %q, %v", msg, isErr)
	}

	var copied string
	msg, isErr = copySecret(context.Background(), a, "demo", func(_ *app.App, text string, _ bool) error {
		copied = text
		return nil
	})
	if isErr || !bytes.Contains([]byte(msg), []byte("복사 완료")) || copied != string(value) {
		t.Fatalf("success = %q, %v, copied %q", msg, isErr, copied)
	}

	msg, isErr = copySecret(context.Background(), a, "missing", func(*app.App, string, bool) error { return nil })
	if !isErr || !bytes.Contains([]byte(msg), []byte("복사 실패")) {
		t.Fatalf("missing = %q, %v", msg, isErr)
	}

	denied := interactiveApp(t, &fakeBackend{getErr: fmt.Errorf("policy: %w", kcerrors.ErrDenied)})
	msg, isErr = copySecret(context.Background(), denied, "demo", func(*app.App, string, bool) error { return nil })
	if !isErr || !bytes.Contains([]byte(msg), []byte("정책에 의해")) {
		t.Fatalf("denied = %q, %v", msg, isErr)
	}

	msg, isErr = copySecret(context.Background(), a, "demo", func(*app.App, string, bool) error {
		return errors.New("clipboard unavailable")
	})
	if !isErr || !bytes.Contains([]byte(msg), []byte("클립보드 복사 실패")) {
		t.Fatalf("copy error = %q, %v", msg, isErr)
	}
}

func TestLoadItemsSortsAndPropagatesError(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{items: []backend.Item{
		{Name: "zeta", Expires: ptrTime(time.Now())},
		{Name: "alpha"},
	}})
	items, err := loadItems(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Name != "alpha" || items[1].Name != "zeta" {
		t.Fatalf("items = %+v", items)
	}

	boom := errors.New("list failed")
	a = interactiveApp(t, &fakeBackend{listErr: boom})
	if _, err := loadItems(context.Background(), a); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func ptrTime(t time.Time) *time.Time { return &t }
