package logfile

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestAppendLineAddsNewlineAndMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	if err := AppendLine(path, []byte("first"), DefaultMaxBytes, 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "first\n" {
		t.Fatalf("content %q", raw)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", info.Mode().Perm())
	}
}

func TestAppendLineRotatesAtLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	if err := AppendLine(path, []byte(strings.Repeat("a", 60)), 50, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, []byte("second"), 50, 0o600); err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("expected rotated file: %v", err)
	}
	if !strings.HasPrefix(string(old), "aaaa") {
		t.Fatalf("rotated content %q", old)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "second\n" {
		t.Fatalf("current content %q", current)
	}
}

func TestAppendLineReplacesPreviousArchive(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	for _, line := range []string{"aaaa", "bbbb", "cccc"} {
		if err := AppendLine(path, []byte(line), 5, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(archive) != "bbbb\n" {
		t.Fatalf("archive content %q, want the previous generation", archive)
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "cccc\n" {
		t.Fatalf("current content %q", current)
	}
}

func TestAppendLineKeepsFilesWhenRotationFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.log")
	if err := os.WriteFile(path, []byte("current\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A non-empty directory at the archive path makes rename fail.
	archive := path + ".1"
	if err := os.MkdirAll(filepath.Join(archive, "block"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := AppendLine(path, []byte("next"), 5, 0o600); err == nil {
		t.Fatal("rotation with a blocked archive path should fail")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "current\n" {
		t.Fatalf("failed rotation changed the current log: %q", current)
	}
	if _, err := os.Stat(filepath.Join(archive, "block")); err != nil {
		t.Fatalf("failed rotation removed the archive path: %v", err)
	}
}

func TestAppendLineConcurrentWritersKeepWholeLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if err := AppendLine(path, []byte("0123456789"), DefaultMaxBytes, 0o600); err != nil {
					t.Errorf("append: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 100 {
		t.Fatalf("line count %d", len(lines))
	}
	for _, line := range lines {
		if line != "0123456789" {
			t.Fatalf("torn line %q", line)
		}
	}
}
