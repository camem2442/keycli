package statefile

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestWriteAtomicCreatesPrivateFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.toml")
	if err := WriteAtomicString(path, "a = 1\n", 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "a = 1\n" {
		t.Fatalf("content %q", raw)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("perm %v", info.Mode().Perm())
	}
	leftovers, _ := filepath.Glob(filepath.Join(dir, ".config.toml-*.tmp"))
	if len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}

func TestWriteAtomicOverwritesCompletely(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := WriteAtomic(path, bytes.Repeat([]byte("x"), 4096), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := WriteAtomic(path, []byte("short"), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "short" {
		t.Fatalf("stale tail survived: %d bytes", len(raw))
	}
}

func TestWriteAtomicConcurrentWritersNeverTear(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	patterns := [][]byte{
		bytes.Repeat([]byte("A"), 8192),
		bytes.Repeat([]byte("B"), 8192),
		bytes.Repeat([]byte("C"), 8192),
	}
	var wg sync.WaitGroup
	for _, p := range patterns {
		wg.Add(1)
		go func(p []byte) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				if err := WriteAtomic(path, p, 0o600); err != nil {
					t.Errorf("write: %v", err)
					return
				}
			}
		}(p)
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	for {
		select {
		case <-done:
			return
		default:
		}
		raw, err := os.ReadFile(path)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		ok := false
		for _, p := range patterns {
			if bytes.Equal(raw, p) {
				ok = true
				break
			}
		}
		if !ok {
			t.Fatalf("reader saw a torn document of %d bytes", len(raw))
		}
	}
}

func TestWithLockSerializesWriters(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	var counter int
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if err := WithLock(path, func() error {
					counter++
					return nil
				}); err != nil {
					t.Errorf("lock: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()
	if counter != 100 {
		t.Fatalf("lock did not serialize: %d", counter)
	}
}
