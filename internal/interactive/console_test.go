package interactive

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/resolve"
)

type fakeConsole struct {
	terminal bool
	keys     []KeyPress
	idx      int
	height   int
	rawErr   error
	readErr  error
	restored int
	out      strings.Builder
}

func (f *fakeConsole) IsTerminal() bool { return f.terminal }

func (f *fakeConsole) MakeRaw() (func(), error) {
	if f.rawErr != nil {
		return nil, f.rawErr
	}
	return func() { f.restored++ }, nil
}

func (f *fakeConsole) Size() (int, int, error) { return 80, f.height, nil }

func (f *fakeConsole) ReadKey() (KeyPress, error) {
	if f.readErr != nil {
		return KeyPress{}, f.readErr
	}
	if f.idx >= len(f.keys) {
		return KeyPress{}, io.EOF
	}
	kp := f.keys[f.idx]
	f.idx++
	return kp, nil
}

func (f *fakeConsole) Write(s string) { f.out.WriteString(s) }

func managerFixture(t *testing.T) (*app.App, *fakeBackend) {
	t.Helper()
	b := &fakeBackend{
		values: map[string][]byte{"alpha": []byte("first"), "beta": []byte("s3cret")},
		items: []backend.Item{
			{Name: "alpha"},
			{Name: "beta"},
		},
	}
	return interactiveApp(t, b), b
}

func TestRunManagerRejectsNonTerminal(t *testing.T) {
	// The public entrypoint checks the real stdin before loading anything.
	boom := errors.New("load must not run")
	a := interactiveApp(t, &fakeBackend{listErr: boom})
	err := runManager(context.Background(), a, nil, &fakeConsole{})
	if err == nil || !strings.Contains(err.Error(), "터미널") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunManagerCopiesSelectedAndExits(t *testing.T) {
	a, _ := managerFixture(t)
	c := &fakeConsole{
		terminal: true,
		keys:     []KeyPress{{Key: KeyDown}, {Key: KeyEnter}, {Key: KeyRune, Rune: 'q'}},
	}
	var copied string
	err := runManager(context.Background(), a, func(_ *app.App, text string, _ bool) error {
		copied = text
		return nil
	}, c)
	if err != nil {
		t.Fatal(err)
	}
	if copied != "s3cret" {
		t.Fatalf("copied %q, want the selected beta value", copied)
	}
	if !strings.Contains(c.out.String(), "복사 완료") || !strings.Contains(c.out.String(), "beta") {
		t.Fatalf("render/copy notice missing:\n%s", c.out.String())
	}
	if c.restored != len(c.keys) {
		t.Fatalf("restored %d times, want %d", c.restored, len(c.keys))
	}
}

func TestRunManagerFilterAndClear(t *testing.T) {
	a, _ := managerFixture(t)
	c := &fakeConsole{
		terminal: true,
		keys: []KeyPress{
			{Key: KeyRune, Rune: 'z'}, // no match
			{Key: KeyEscape},          // clear the filter
			{Key: KeyEnter},           // copy the first item
			{Key: KeyRune, Rune: 'q'},
		},
	}
	var copied string
	if err := runManager(context.Background(), a, func(_ *app.App, text string, _ bool) error {
		copied = text
		return nil
	}, c); err != nil {
		t.Fatal(err)
	}
	if copied != "first" {
		t.Fatalf("copied %q after clear, want alpha", copied)
	}
	if !strings.Contains(c.out.String(), "일치하는 시크릿이 없습니다") {
		t.Fatalf("empty-filter render missing:\n%s", c.out.String())
	}
}

func TestRunManagerReadErrorRestoresTerminal(t *testing.T) {
	a, _ := managerFixture(t)
	boom := errors.New("read failed")
	c := &fakeConsole{terminal: true, readErr: boom}
	if err := runManager(context.Background(), a, nil, c); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if c.restored != 1 {
		t.Fatalf("restored %d times, want 1", c.restored)
	}
}

func TestRunManagerMakeRawError(t *testing.T) {
	a, _ := managerFixture(t)
	boom := errors.New("raw failed")
	c := &fakeConsole{terminal: true, rawErr: boom}
	if err := runManager(context.Background(), a, nil, c); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if c.restored != 0 {
		t.Fatalf("restored %d times without raw mode", c.restored)
	}
}

func TestPickSecretRejectsNonTerminal(t *testing.T) {
	items := []resolve.ListItem{{Name: "alpha"}}
	if _, err := pickSecret(items, "", &fakeConsole{}); err == nil || !strings.Contains(err.Error(), "터미널") {
		t.Fatalf("err = %v", err)
	}
}

func TestPickSecretNoItems(t *testing.T) {
	if _, err := PickSecret(context.Background(), nil, ""); err == nil || !strings.Contains(err.Error(), "등록된 시크릿이 없습니다") {
		t.Fatalf("err = %v", err)
	}
}

func TestPickSecretSelectsWithKeys(t *testing.T) {
	items := []resolve.ListItem{{Name: "alpha"}, {Name: "beta"}, {Name: "gamma"}}
	c := &fakeConsole{terminal: true, keys: []KeyPress{{Key: KeyDown}, {Key: KeyEnter}}}
	got, err := pickSecret(items, "고르세요", c)
	if err != nil {
		t.Fatal(err)
	}
	if got == nil || got.Name != "beta" {
		t.Fatalf("selected %+v", got)
	}
	if !strings.Contains(c.out.String(), "고르세요") {
		t.Fatalf("title missing:\n%s", c.out.String())
	}
	if c.restored != 1 || !strings.Contains(c.out.String(), ShowCursor) {
		t.Fatalf("terminal not restored: restored=%d out=%q", c.restored, c.out.String())
	}
}

func TestPickSecretCancel(t *testing.T) {
	items := []resolve.ListItem{{Name: "alpha"}}
	c := &fakeConsole{terminal: true, keys: []KeyPress{{Key: KeyEscape}}}
	if _, err := pickSecret(items, "", c); !errors.Is(err, ErrCanceled) {
		t.Fatalf("err = %v, want ErrCanceled", err)
	}
	if c.restored != 1 || !strings.Contains(c.out.String(), ShowCursor) {
		t.Fatalf("terminal not restored: restored=%d out=%q", c.restored, c.out.String())
	}
}

func TestPickSecretReadError(t *testing.T) {
	items := []resolve.ListItem{{Name: "alpha"}}
	boom := errors.New("read failed")
	c := &fakeConsole{terminal: true, readErr: boom}
	if _, err := pickSecret(items, "", c); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
	if c.restored != 1 || !strings.Contains(c.out.String(), ShowCursor) {
		t.Fatalf("terminal not restored: restored=%d out=%q", c.restored, c.out.String())
	}
}
