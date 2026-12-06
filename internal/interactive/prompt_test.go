package interactive

import (
	"bufio"
	"bytes"
	"errors"
	"io"
	"strings"
	"testing"
)

type failingReader struct{ err error }

func (r failingReader) Read([]byte) (int, error) { return 0, r.err }

func TestPromptLine(t *testing.T) {
	for _, tc := range []struct {
		name    string
		input   string
		def     string
		want    string
		wantErr bool
	}{
		{"value", "hello\n", "", "hello", false},
		{"trims space", "  hello  \n", "", "hello", false},
		{"empty uses default", "\n", "fallback", "fallback", false},
		{"eof keeps partial line", "partial", "", "partial", false},
		{"empty without default", "\n", "", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := promptLine(strings.NewReader(tc.input), &out, "label", tc.def)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if !strings.Contains(out.String(), "label") {
				t.Fatalf("prompt text %q", out.String())
			}
		})
	}
}

func TestPromptLinePropagatesReadError(t *testing.T) {
	boom := errors.New("boom")
	if _, err := promptLine(failingReader{err: boom}, io.Discard, "label", ""); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestPromptConfirm(t *testing.T) {
	for _, tc := range []struct {
		name       string
		input      string
		defaultYes bool
		want       bool
	}{
		{"yes", "y\n", false, true},
		{"yes word", "YES\n", false, true},
		{"no", "n\n", true, false},
		{"empty default no", "\n", false, false},
		{"empty default yes", "\n", true, true},
		{"garbage is no", "maybe\n", true, false},
		{"eof default", "", true, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			got, err := promptConfirm(strings.NewReader(tc.input), &out, "ok?", tc.defaultYes)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if !strings.Contains(out.String(), "ok?") {
				t.Fatalf("prompt text %q", out.String())
			}
		})
	}
}

func TestPromptConfirmPropagatesReadError(t *testing.T) {
	boom := errors.New("boom")
	if _, err := promptConfirm(failingReader{err: boom}, io.Discard, "ok?", false); !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestPromptChoice(t *testing.T) {
	var out bytes.Buffer
	got, err := promptChoice(strings.NewReader("2\n"), &out, "pick", []string{"one", "two", "three"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got != 1 {
		t.Fatalf("choice = %d, want 1", got)
	}
	if !strings.Contains(out.String(), "*"+Cyan+"1)") || !strings.Contains(out.String(), "2)") {
		t.Fatalf("choice list missing default marker: %q", out.String())
	}
}

func TestPromptChoiceRetriesInvalidInput(t *testing.T) {
	var out bytes.Buffer
	got, err := promptChoice(strings.NewReader("9\nx\n3\n"), &out, "pick", []string{"one", "two", "three"}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if got != 2 {
		t.Fatalf("choice = %d, want 2", got)
	}
	if !strings.Contains(out.String(), "올바른 번호를 입력하세요 (1-3)") {
		t.Fatalf("missing retry message: %q", out.String())
	}
}

func TestPromptChoiceEOF(t *testing.T) {
	// EOF before a valid choice returns the wrapped read result, not a panic.
	if _, err := promptChoice(strings.NewReader(""), io.Discard, "pick", []string{"one"}, 0); err != nil {
		t.Fatalf("empty input should use the default index, got %v", err)
	}
}

func TestReadLineStatusDistinguishesEOFFromBlank(t *testing.T) {
	for _, tc := range []struct {
		name      string
		input     string
		def       string
		want      string
		wantAtEOF bool
	}{
		{"empty line is an answer", "\n", "", "", false},
		{"whitespace line retries", "   \n", "", "", false},
		{"bare EOF", "", "", "", true},
		{"partial final line is data", "demo", "", "demo", false},
		{"default line is an answer", "\n", "fallback", "fallback", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, atEOF, err := readLineStatus(bufio.NewReader(strings.NewReader(tc.input)), io.Discard, "label", tc.def)
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want || atEOF != tc.wantAtEOF {
				t.Fatalf("got %q/%v, want %q/%v", got, atEOF, tc.want, tc.wantAtEOF)
			}
		})
	}
}

func TestPromptPasswordInjectedReader(t *testing.T) {
	var out bytes.Buffer
	gotFD := -1
	got, err := promptPassword(7, &out, "비밀 값 입력", func(fd int) ([]byte, error) {
		gotFD = fd
		return []byte("hidden-value"), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "hidden-value" || gotFD != 7 {
		t.Fatalf("value=%q fd=%d", got, gotFD)
	}
	if out.String() != "비밀 값 입력: \n" {
		t.Fatalf("prompt output = %q", out.String())
	}
}

func TestPromptPasswordPropagatesReadError(t *testing.T) {
	var out bytes.Buffer
	boom := errors.New("no tty")
	got, err := promptPassword(0, &out, "비밀 값 입력", func(int) ([]byte, error) {
		return nil, boom
	})
	if !errors.Is(err, boom) || got != nil {
		t.Fatalf("got %q, err %v", got, err)
	}
	// The label and the newline are still written so the terminal is left on
	// a fresh line after the failed read.
	if out.String() != "비밀 값 입력: \n" {
		t.Fatalf("prompt output = %q", out.String())
	}
}
