// Package otpstate persists the parts of one-time-code use that must survive
// between runs: the HOTP counter and the last time step a code was emitted.
//
// The seeds themselves stay in the secret backend. This file only holds
// counters, so it is metadata, not a secret, but it still lives at 0600 in
// ~/.kc because it reveals which entries exist.
package otpstate

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// FileVersion is the on-disk schema for ~/.kc/otp-state.json.
const FileVersion = 1

// Entry is the state for one secret name.
type Entry struct {
	// Counter is the next HOTP counter to use.
	Counter int64 `json:"counter,omitempty"`
	// Step is the last time step that produced a code for this name.
	Step int64 `json:"step,omitempty"`
	// UpdatedAt is informational only.
	UpdatedAt string `json:"updated_at,omitempty"`
}

// File is the whole state document.
type File struct {
	V       int              `json:"v"`
	Entries map[string]Entry `json:"entries"`
}

// Path returns the state path for one home directory.
func Path(home string) string {
	return filepath.Join(home, ".kc", "otp-state.json")
}

// Load reads the state. A missing file is empty state.
func Load(home string) (File, error) {
	raw, err := os.ReadFile(Path(home))
	if errors.Is(err, os.ErrNotExist) {
		return File{V: FileVersion, Entries: map[string]Entry{}}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("otpstate: read state: %w", err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("otpstate: state is not valid JSON: %w", err)
	}
	if f.V != FileVersion {
		return File{}, fmt.Errorf("otpstate: unsupported state version %d", f.V)
	}
	if f.Entries == nil {
		f.Entries = map[string]Entry{}
	}
	return f, nil
}

// Update runs fn under an exclusive lock and writes the result atomically.
// A corrupt file is never overwritten.
func Update(home string, fn func(*File) error) (File, error) {
	dir := filepath.Join(home, ".kc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return File{}, fmt.Errorf("otpstate: create state dir: %w", err)
	}
	lock := flock.New(Path(home) + ".lock")
	if err := lock.Lock(); err != nil {
		return File{}, fmt.Errorf("otpstate: lock state: %w", err)
	}
	defer func() { _ = lock.Unlock() }()

	f, err := Load(home)
	if err != nil {
		return File{}, err
	}
	if err := fn(&f); err != nil {
		return f, err
	}
	if err := Save(home, f); err != nil {
		return f, err
	}
	return f, nil
}

// Save writes the state with 0600 permissions via a temp file rename.
func Save(home string, f File) error {
	if f.V == 0 {
		f.V = FileVersion
	}
	if f.Entries == nil {
		f.Entries = map[string]Entry{}
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("otpstate: encode state: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(Path(home))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("otpstate: create state dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "otp-state-*.tmp")
	if err != nil {
		return fmt.Errorf("otpstate: temp state: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("otpstate: chmod state: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("otpstate: write state: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("otpstate: sync state: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("otpstate: close state: %w", err)
	}
	if err := os.Rename(name, Path(home)); err != nil {
		return fmt.Errorf("otpstate: replace state: %w", err)
	}
	return nil
}

// NextCounter reserves the next HOTP counter and returns the value to use.
//
// floor is the counter embedded in the otpauth URI. The larger of the stored
// counter and the floor wins, so a counter advanced elsewhere (or an import
// that already used some codes) can skip ahead but never repeat.
func NextCounter(home, name string, floor int64) (int64, error) {
	if floor < 0 {
		return 0, errors.New("otpstate: counter must be non-negative")
	}
	var use int64
	_, err := Update(home, func(f *File) error {
		e := f.Entries[name]
		use = e.Counter
		if use < floor {
			use = floor
		}
		e.Counter = use + 1
		e.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		f.Entries[name] = e
		return nil
	})
	if err != nil {
		return 0, err
	}
	return use, nil
}

// ReserveStep records that a code for step was emitted. It returns false when
// a code from the same or a later step was already emitted for this name.
func ReserveStep(home, name string, step int64) (bool, error) {
	if step < 0 {
		return false, errors.New("otpstate: step must be non-negative")
	}
	reserved := false
	_, err := Update(home, func(f *File) error {
		e := f.Entries[name]
		if e.Step >= step {
			return nil
		}
		e.Step = step
		e.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		f.Entries[name] = e
		reserved = true
		return nil
	})
	return reserved, err
}
