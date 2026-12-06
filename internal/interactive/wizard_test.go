package interactive

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/backend"
)

// wizardDeps builds a wizard run backed by a scripted pipe, so every prompt
// consumes the next line instead of the terminal.
func wizardDeps(input string, clipboard string, password []byte) (wizardIO, *bytes.Buffer, *[]string) {
	out := &bytes.Buffer{}
	var cleared []string
	return wizardIO{
		session: newPromptSession(strings.NewReader(input), out),
		out:     out,
		readClipboard: func() (string, error) {
			return clipboard, nil
		},
		clearClipboard: func() error {
			cleared = append(cleared, "clear")
			return nil
		},
		readPassword: func(string) ([]byte, error) {
			return password, nil
		},
	}, out, &cleared
}

func TestRunSetWizardPlainValue(t *testing.T) {
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, out, _ := wizardDeps("demo\n3\ns3cret\nfirst note\n2026-12-31\n", "", nil)

	name, err := runSetWizard(context.Background(), a, "", wio)
	if err != nil {
		t.Fatal(err)
	}
	if name != "demo" || b.setName != "demo" || string(b.setValue) != "s3cret" {
		t.Fatalf("name=%q set=%q value=%q", name, b.setName, b.setValue)
	}
	if b.setMeta.Note != "first note" {
		t.Fatalf("note = %q", b.setMeta.Note)
	}
	if b.setMeta.Expires == nil || !b.setMeta.Expires.Equal(time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("expiry = %v", b.setMeta.Expires)
	}
	if !bytes.Contains(out.Bytes(), []byte("저장되었습니다")) {
		t.Fatalf("success message missing:\n%s", out)
	}
}

func TestRunSetWizardRepromptsEmptyName(t *testing.T) {
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, out, _ := wizardDeps("\n   \nreal\n3\nv\n\n\n", "", nil)

	name, err := runSetWizard(context.Background(), a, "", wio)
	if err != nil {
		t.Fatal(err)
	}
	if name != "real" || b.setName != "real" || b.setMeta.Expires != nil {
		t.Fatalf("name=%q set=%q exp=%v", name, b.setName, b.setMeta.Expires)
	}
	if !bytes.Contains(out.Bytes(), []byte("이름을 입력해주세요")) {
		t.Fatalf("missing name retry message:\n%s", out)
	}
}

func TestRunSetWizardRetriesInvalidExpiry(t *testing.T) {
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, out, _ := wizardDeps("demo\n3\nv\n\n2026-13-01\n2026-12-31\n", "", nil)

	if _, err := runSetWizard(context.Background(), a, "demo", wio); err != nil {
		t.Fatal(err)
	}
	if b.setMeta.Expires == nil {
		t.Fatal("expiry not parsed after retry")
	}
	if !bytes.Contains(out.Bytes(), []byte("올바른 날짜 형식")) {
		t.Fatalf("missing date retry message:\n%s", out)
	}
}

func TestRunSetWizardRejectsEmptyPlainValue(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{})
	wio, _, _ := wizardDeps("demo\n3\n\n", "", nil)

	_, err := runSetWizard(context.Background(), a, "", wio)
	if err == nil || !strings.Contains(err.Error(), "비어 있습니다") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunSetWizardClipboardPath(t *testing.T) {
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, out, cleared := wizardDeps("demo\n1\n\n\n", "from-clip\n\n", nil)

	if _, err := runSetWizard(context.Background(), a, "", wio); err != nil {
		t.Fatal(err)
	}
	if string(b.setValue) != "from-clip" {
		t.Fatalf("value = %q", b.setValue)
	}
	if len(*cleared) != 1 {
		t.Fatalf("clipboard clear calls = %d", len(*cleared))
	}
	if !bytes.Contains(out.Bytes(), []byte("클립보드에서 9 바이트")) {
		t.Fatalf("missing clipboard notice:\n%s", out)
	}
}

func TestRunSetWizardClipboardEmptyFails(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{})
	wio, _, _ := wizardDeps("demo\n1\n", "", nil)

	_, err := runSetWizard(context.Background(), a, "", wio)
	if err == nil || !strings.Contains(err.Error(), "클립보드") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunSetWizardPasswordPath(t *testing.T) {
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, _, _ := wizardDeps("demo\n2\n\n\n", "", []byte("hidden-value"))

	if _, err := runSetWizard(context.Background(), a, "", wio); err != nil {
		t.Fatal(err)
	}
	if string(b.setValue) != "hidden-value" {
		t.Fatalf("value = %q", b.setValue)
	}
}

func TestRunSetWizardEmptyPasswordFails(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{})
	wio, _, _ := wizardDeps("demo\n2\n", "", nil)

	_, err := runSetWizard(context.Background(), a, "", wio)
	if err == nil || !strings.Contains(err.Error(), "비어 있습니다") {
		t.Fatalf("err = %v", err)
	}
}

func TestRunSetWizardPropagatesSetError(t *testing.T) {
	boom := errors.New("backend write failed")
	a := interactiveApp(t, &fakeBackend{setErr: boom})
	wio, _, _ := wizardDeps("demo\n3\nv\n\n\n", "", nil)

	if _, err := runSetWizard(context.Background(), a, "", wio); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestRunSetWizardPropagatesReadError(t *testing.T) {
	boom := errors.New("pipe closed")
	a := interactiveApp(t, &fakeBackend{})
	out := &bytes.Buffer{}
	wio := wizardIO{
		session:        newPromptSession(failingReader{err: boom}, out),
		out:            out,
		readClipboard:  func() (string, error) { return "", nil },
		clearClipboard: func() error { return nil },
		readPassword:   func(string) ([]byte, error) { return nil, nil },
	}

	if _, err := runSetWizard(context.Background(), a, "", wio); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestPromptSessionKeepsPipedLines(t *testing.T) {
	// One reader for the whole session: the answer to the second prompt must
	// not be swallowed by the first read's buffer.
	out := &bytes.Buffer{}
	s := newPromptSession(strings.NewReader("demo\n3\n"), out)
	first, err := s.Line("name", "")
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Choice("pick", []string{"a", "b", "c"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if first != "demo" || second != 2 {
		t.Fatalf("first=%q second=%d", first, second)
	}
}

func TestWizardPreservesStoredMetadata(t *testing.T) {
	kind := "login"
	b := &fakeBackend{
		items: []backend.Item{{Name: "demo", Kind: kind, URL: "https://github.com", Username: "octocat"}},
	}
	b.caps.HasMetadata = true
	a := interactiveApp(t, b)
	wio, _, _ := wizardDeps("demo\n3\nv\n\n\n", "", nil)

	if _, err := runSetWizard(context.Background(), a, "", wio); err != nil {
		t.Fatal(err)
	}
	if b.setMeta.Kind != kind || b.setMeta.URL != "https://github.com" || b.setMeta.Username != "octocat" {
		t.Fatalf("stored metadata not preserved: %+v", b.setMeta)
	}
}

func TestRunSetWizardCancelsOnClosedInput(t *testing.T) {
	// Ctrl+D at the required name prompt must stop instead of retrying an
	// empty answer forever.
	b := &fakeBackend{}
	a := interactiveApp(t, b)
	wio, _, _ := wizardDeps("", "", nil)

	if _, err := runSetWizard(context.Background(), a, "", wio); !errors.Is(err, ErrCanceled) {
		t.Fatalf("err = %v, want ErrCanceled", err)
	}
	if b.setName != "" {
		t.Fatalf("canceled wizard wrote %q", b.setName)
	}
}

func TestRunSetWizardCancelsAfterBlankNameThenEOF(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{})
	wio, out, _ := wizardDeps("   \n", "", nil)

	if _, err := runSetWizard(context.Background(), a, "", wio); !errors.Is(err, ErrCanceled) {
		t.Fatalf("err = %v, want ErrCanceled", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("이름을 입력해주세요")) {
		t.Fatalf("blank name was not retried before EOF:\n%s", out)
	}
}
