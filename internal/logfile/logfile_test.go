package logfile

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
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

func TestAppendLineKeepShiftsGenerations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	for _, line := range []string{"aaaa", "bbbb", "cccc", "dddd"} {
		if err := AppendLineKeep(path, []byte(line), 5, 3, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for generation, want := range map[int]string{1: "cccc\n", 2: "bbbb\n", 3: "aaaa\n"} {
		raw, err := os.ReadFile(path + "." + strconv.Itoa(generation))
		if err != nil {
			t.Fatalf("generation %d: %v", generation, err)
		}
		if string(raw) != want {
			t.Fatalf("generation %d = %q, want %q", generation, raw, want)
		}
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "dddd\n" {
		t.Fatalf("current content %q", current)
	}
}

func TestAppendLineKeepOneDoesNotCreateAdditionalArchives(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.log")
	// A generation from an earlier, larger keep count must be left in place.
	if err := os.WriteFile(path+".2", []byte("older\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"aaaa", "bbbb", "cccc"} {
		if err := AppendLineKeep(path, []byte(line), 5, 1, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	archive, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(archive) != "bbbb\n" {
		t.Fatalf("archive content %q", archive)
	}
	preserved, err := os.ReadFile(path + ".2")
	if err != nil {
		t.Fatalf("pre-existing .2 was removed: %v", err)
	}
	if string(preserved) != "older\n" {
		t.Fatalf("pre-existing .2 changed to %q", preserved)
	}
	if _, err := os.Stat(path + ".3"); !os.IsNotExist(err) {
		t.Fatalf("keep=1 created a third archive: %v", err)
	}
}

func TestRotateKeepsActiveLogWhenShiftFailsAfterFirst(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.log")
	for name, content := range map[string]string{
		path:        "current\n",
		path + ".1": "one\n",
		path + ".2": "two\n",
	} {
		if err := os.WriteFile(name, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	calls := 0
	rename := func(src, dst string) error {
		calls++
		if calls == 2 {
			return errors.New("injected rename failure")
		}
		return os.Rename(src, dst)
	}
	if err := rotateWith(path, 5, 3, rename); err == nil {
		t.Fatal("rotation should report the injected failure")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "current\n" {
		t.Fatalf("active log changed: %q", current)
	}
	one, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatal(err)
	}
	if string(one) != "one\n" {
		t.Fatalf(".1 changed: %q", one)
	}
	two, err := os.ReadFile(path + ".3")
	if err != nil {
		t.Fatalf("shifted generation lost: %v", err)
	}
	if string(two) != "two\n" {
		t.Fatalf(".3 = %q, want the shifted .2", two)
	}
	if _, err := os.Stat(path + ".2"); !os.IsNotExist(err) {
		t.Fatalf(".2 should be free after the failed shift: %v", err)
	}
}

func TestAppendLineKeepsFilesWhenRotationFails(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "test.log")
	archive1 := path + ".1"
	archive2 := path + ".2"
	if err := os.WriteFile(path, []byte("current\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive1, []byte("older\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// A non-empty directory at .2 makes the first shift rename fail.
	if err := os.MkdirAll(filepath.Join(archive2, "block"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := AppendLineKeep(path, []byte("next"), 5, 2, 0o600); err == nil {
		t.Fatal("rotation with a blocked archive path should fail")
	}
	current, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(current) != "current\n" {
		t.Fatalf("failed rotation changed the current log: %q", current)
	}
	previous, err := os.ReadFile(archive1)
	if err != nil {
		t.Fatal(err)
	}
	if string(previous) != "older\n" {
		t.Fatalf("failed rotation changed the previous archive: %q", previous)
	}
	if _, err := os.Stat(filepath.Join(archive2, "block")); err != nil {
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
