package passkey

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/gofrs/flock"
)

// FileVersion is the on-disk schema for ~/.kc/passkeys.json.
const FileVersion = 1

// File is the credential metadata document. It never holds a private key.
type File struct {
	V           int          `json:"v"`
	Credentials []Credential `json:"credentials"`
}

// Path returns the metadata path for one home directory.
func Path(home string) string {
	return filepath.Join(home, ".kc", "passkeys.json")
}

// Load reads the metadata file. A missing file is not an error.
func Load(home string) (File, error) {
	raw, err := os.ReadFile(Path(home))
	if errors.Is(err, os.ErrNotExist) {
		return File{V: FileVersion}, nil
	}
	if err != nil {
		return File{}, fmt.Errorf("passkey: read metadata: %w", err)
	}
	var f File
	if err := json.Unmarshal(raw, &f); err != nil {
		return File{}, fmt.Errorf("passkey: metadata is not valid JSON: %w", err)
	}
	if f.V != FileVersion {
		return File{}, fmt.Errorf("passkey: unsupported metadata version %d", f.V)
	}
	for i, c := range f.Credentials {
		if err := c.Validate(); err != nil {
			return File{}, fmt.Errorf("passkey: entry %d: %w", i, err)
		}
	}
	// Metadata written by an older build or another tool may spell the id as
	// standard Base64. Normalise on load so every identity comparison (Find,
	// Upsert, signCount matching) sees one spelling.
	canonicalizeCredentialIDs(f.Credentials)
	return f, nil
}

// Update runs fn under an exclusive lock and writes the result atomically.
func Update(home string, fn func(*File) error) (File, error) {
	dir := filepath.Join(home, ".kc")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return File{}, fmt.Errorf("passkey: create metadata dir: %w", err)
	}
	lock := flock.New(Path(home) + ".lock")
	if err := lock.Lock(); err != nil {
		return File{}, fmt.Errorf("passkey: lock metadata: %w", err)
	}
	defer func() { _ = lock.Unlock() }()

	f, err := Load(home)
	if err != nil {
		return File{}, err
	}
	if err := fn(&f); err != nil {
		return f, err
	}
	// Keep the returned value identical to what Save writes.
	canonicalizeCredentialIDs(f.Credentials)
	if err := Save(home, f); err != nil {
		return f, err
	}
	return f, nil
}

// Save writes the metadata file with 0600 permissions via a temp file rename.
func Save(home string, f File) error {
	if f.V == 0 {
		f.V = FileVersion
	}
	// Never write an id in a second spelling, even for callers that skipped
	// Load/Upsert. Copy the slice so the caller's values are not mutated.
	if f.Credentials != nil {
		creds := make([]Credential, len(f.Credentials))
		copy(creds, f.Credentials)
		canonicalizeCredentialIDs(creds)
		f.Credentials = creds
	}
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return fmt.Errorf("passkey: encode metadata: %w", err)
	}
	raw = append(raw, '\n')
	dir := filepath.Dir(Path(home))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("passkey: create metadata dir: %w", err)
	}
	tmp, err := os.CreateTemp(dir, "passkeys-*.tmp")
	if err != nil {
		return fmt.Errorf("passkey: temp metadata: %w", err)
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("passkey: chmod metadata: %w", err)
	}
	if _, err := tmp.Write(raw); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("passkey: write metadata: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("passkey: sync metadata: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("passkey: close metadata: %w", err)
	}
	if err := os.Rename(name, Path(home)); err != nil {
		return fmt.Errorf("passkey: replace metadata: %w", err)
	}
	return nil
}

// Find returns the first credential for an RP, preferring a user name match.
// A requested user name never falls back to a different account. Suspect
// credentials are returned so the caller can report them instead of silently
// treating the RP as unregistered.
// canonicalizeCredentialIDs rewrites ids to the one spelling used in metadata
// and in every identity comparison.
func canonicalizeCredentialIDs(creds []Credential) {
	for i := range creds {
		if id, err := canonicalCredentialID(creds[i].CredentialID); err == nil {
			creds[i].CredentialID = id
		}
	}
}

func (f File) Find(rpID, userName string) (Credential, bool) {
	var usable, suspect *Credential
	for i := range f.Credentials {
		c := f.Credentials[i]
		if c.RPID != rpID {
			continue
		}
		if userName != "" && c.UserName != userName {
			continue
		}
		if c.Suspect {
			// Still returned when nothing usable exists, so the caller can
			// report suspect_credential instead of no_credential.
			if suspect == nil {
				suspect = &f.Credentials[i]
			}
			continue
		}
		if usable == nil {
			usable = &f.Credentials[i]
		}
	}
	if usable != nil {
		return *usable, true
	}
	if suspect != nil {
		return *suspect, true
	}
	return Credential{}, false
}

// CountUsable returns how many non-suspect credentials exist for an RP.
func (f File) CountUsable(rpID string) int {
	n := 0
	for i := range f.Credentials {
		if f.Credentials[i].RPID == rpID && !f.Credentials[i].Suspect {
			n++
		}
	}
	return n
}

// Upsert replaces the credential with the same ID, or appends a new one.
func (f *File) Upsert(c Credential) {
	canonicalizeCredentialIDs([]Credential{c})
	if id, err := canonicalCredentialID(c.CredentialID); err == nil {
		c.CredentialID = id
	}
	canonicalizeCredentialIDs(f.Credentials)
	for i := range f.Credentials {
		if f.Credentials[i].CredentialID == c.CredentialID && f.Credentials[i].RPID == c.RPID {
			f.Credentials[i] = c
			return
		}
	}
	f.Credentials = append(f.Credentials, c)
}
