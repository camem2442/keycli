package otpstate

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestMissingStateIsEmpty(t *testing.T) {
	f, err := Load(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if f.V != FileVersion || len(f.Entries) != 0 {
		t.Fatalf("unexpected state: %+v", f)
	}
}

func TestNextCounterIncrementsAndPersists(t *testing.T) {
	home := t.TempDir()
	for i, want := range []int64{0, 1, 2} {
		got, err := NextCounter(home, "steam.otp", 0)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Fatalf("use %d = %d, want %d", i, got, want)
		}
	}
	info, err := os.Stat(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("state permissions = %o", perm)
	}
}

func TestNextCounterUsesURIFloorAfterImport(t *testing.T) {
	home := t.TempDir()
	got, err := NextCounter(home, "bank.otp", 41)
	if err != nil {
		t.Fatal(err)
	}
	if got != 41 {
		t.Fatalf("first use = %d, want the URI floor 41", got)
	}
	got, err = NextCounter(home, "bank.otp", 41)
	if err != nil {
		t.Fatal(err)
	}
	if got != 42 {
		t.Fatalf("second use = %d, want 42", got)
	}
}

func TestNextCounterNeverGoesBackwards(t *testing.T) {
	home := t.TempDir()
	if _, err := NextCounter(home, "bank.otp", 41); err != nil {
		t.Fatal(err)
	}
	// The URI still says 41 but the entry has already used it.
	got, err := NextCounter(home, "bank.otp", 41)
	if err != nil {
		t.Fatal(err)
	}
	if got != 42 {
		t.Fatalf("reused counter: got %d, want 42", got)
	}
	// A counter advanced outside keycli (URI 50) must skip ahead.
	got, err = NextCounter(home, "bank.otp", 50)
	if err != nil {
		t.Fatal(err)
	}
	if got != 50 {
		t.Fatalf("URI floor ignored: got %d, want 50", got)
	}
	// An older URI never rewinds the counter.
	got, err = NextCounter(home, "bank.otp", 10)
	if err != nil {
		t.Fatal(err)
	}
	if got != 51 {
		t.Fatalf("counter rewound: got %d, want 51", got)
	}
}

func TestReserveStepIsOnce(t *testing.T) {
	home := t.TempDir()
	ok, err := ReserveStep(home, "gh.otp", 100)
	if err != nil || !ok {
		t.Fatalf("first reserve: ok=%v err=%v", ok, err)
	}
	ok, err = ReserveStep(home, "gh.otp", 100)
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("the same step was reserved twice")
	}
	ok, err = ReserveStep(home, "gh.otp", 101)
	if err != nil || !ok {
		t.Fatalf("next step: ok=%v err=%v", ok, err)
	}
}

func TestCorruptStateIsNotOverwritten(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(home), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NextCounter(home, "x", 0); err == nil {
		t.Fatal("corrupt state was accepted")
	}
	raw, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{not json" {
		t.Fatal("corrupt state was overwritten")
	}
}

func TestConcurrentCountersAreUnique(t *testing.T) {
	home := t.TempDir()
	const n = 20
	var wg sync.WaitGroup
	seen := make([]int64, n)
	errs := make([]error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			seen[i], errs[i] = NextCounter(home, "concurrent.otp", 0)
		}(i)
	}
	wg.Wait()
	unique := map[int64]bool{}
	for i := range seen {
		if errs[i] != nil {
			t.Fatal(errs[i])
		}
		if unique[seen[i]] {
			t.Fatalf("counter %d was handed out twice", seen[i])
		}
		unique[seen[i]] = true
	}
}
