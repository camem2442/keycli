package passkey

import (
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func cred(id, user string) Credential {
	credentialID := base64.RawURLEncoding.EncodeToString([]byte(id))
	name, err := SecretName("github.com", credentialID)
	if err != nil {
		panic(err)
	}
	return Credential{
		RPID:          "github.com",
		CredentialID:  credentialID,
		UserName:      user,
		Alg:           AlgES256,
		PublicKeyCOSE: base64.RawURLEncoding.EncodeToString([]byte("cose")),
		Secret:        name,
		CreatedAt:     "2026-12-05T00:00:00Z",
	}
}

func TestLoadMissingFileIsEmpty(t *testing.T) {
	home := t.TempDir()
	f, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if f.V != FileVersion || len(f.Credentials) != 0 {
		t.Fatalf("unexpected file: %+v", f)
	}
}

func TestUpdatePersistsWithOwnerOnlyPermissions(t *testing.T) {
	home := t.TempDir()
	_, err := Update(home, func(f *File) error {
		f.Upsert(cred("one", "octocat"))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("metadata permissions = %o, want 600", perm)
	}
	loaded, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.Credentials) != 1 {
		t.Fatalf("got %d credentials", len(loaded.Credentials))
	}
}

func TestUpdateRejectsCorruptMetadataWithoutOverwriting(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(home), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Update(home, func(f *File) error {
		f.Upsert(cred("one", "octocat"))
		return nil
	}); err == nil {
		t.Fatal("expected an error for corrupt metadata")
	}
	raw, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "{not json" {
		t.Fatal("corrupt metadata was overwritten")
	}
}

func TestUpdateRejectsUnsupportedVersion(t *testing.T) {
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Dir(Path(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(home), []byte(`{"v":99,"credentials":[]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(home); err == nil {
		t.Fatal("expected an error for an unsupported version")
	}
}

func TestUpsertReplacesSameCredential(t *testing.T) {
	f := File{V: FileVersion}
	c := cred("one", "octocat")
	f.Upsert(c)
	c.SignCount = 7
	f.Upsert(c)
	if len(f.Credentials) != 1 {
		t.Fatalf("got %d credentials after upsert", len(f.Credentials))
	}
	if f.Credentials[0].SignCount != 7 {
		t.Fatalf("sign count = %d", f.Credentials[0].SignCount)
	}
}

func TestFindPrefersUserAndReturnsSuspect(t *testing.T) {
	f := File{V: FileVersion}
	a := cred("one", "alice")
	b := cred("two", "bob")
	suspect := cred("three", "carol")
	suspect.Suspect = true
	f.Upsert(a)
	f.Upsert(b)
	f.Upsert(suspect)

	if got, ok := f.Find("github.com", "bob"); !ok || got.UserName != "bob" {
		t.Fatalf("did not prefer bob: %+v ok=%v", got, ok)
	}
	if got, ok := f.Find("github.com", ""); !ok || got.UserName != "alice" {
		t.Fatalf("did not fall back to the first credential: %+v ok=%v", got, ok)
	}
	// A suspect credential must come back so Login can report it instead of
	// pretending the RP has no credential.
	if got, ok := f.Find("github.com", "carol"); !ok || !got.Suspect {
		t.Fatalf("suspect credential was hidden: %+v ok=%v", got, ok)
	}
	if _, ok := f.Find("example.com", ""); ok {
		t.Fatal("credential returned for an unregistered rp")
	}
	if f.CountUsable("github.com") != 2 || f.CountUsable("example.com") != 0 {
		t.Fatalf("usable counts: github=%d example=%d", f.CountUsable("github.com"), f.CountUsable("example.com"))
	}
	// A suspect entry must not hide a usable one when no user name is given.
	if got, ok := f.Find("github.com", ""); !ok || got.Suspect {
		t.Fatalf("suspect credential was preferred: %+v ok=%v", got, ok)
	}
}

func TestFindPrefersUsableMatchForTheSameUser(t *testing.T) {
	f := File{V: FileVersion}
	old := cred("old", "octocat")
	old.Suspect = true
	fresh := cred("fresh", "octocat")
	f.Upsert(old)
	f.Upsert(fresh)

	got, ok := f.Find("github.com", "octocat")
	if !ok || got.Suspect || got.CredentialID != fresh.CredentialID {
		t.Fatalf("suspect twin won over the usable credential: %+v ok=%v", got, ok)
	}
}

func TestLoadCanonicalizesLegacyCredentialIDs(t *testing.T) {
	home := t.TempDir()
	rawID := []byte{0xfb, 0xff, 0xbf, 0x01}
	std := base64.StdEncoding.EncodeToString(rawID) // Chrome's CDP spelling
	canonical := base64.RawURLEncoding.EncodeToString(rawID)
	legacy := cred("legacy", "octocat")
	legacy.CredentialID = std
	// Save is bypassed on purpose: it canonicalises, and this test needs a file
	// that still contains the older spelling.
	name, err := SecretName("github.com", std)
	if err != nil {
		t.Fatal(err)
	}
	legacy.Secret = name
	if err := os.MkdirAll(filepath.Dir(Path(home)), 0o700); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(File{V: FileVersion, Credentials: []Credential{legacy}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(home), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.Credentials[0].CredentialID; got != canonical {
		t.Fatalf("credential id = %q, want canonical %q", got, canonical)
	}
	// The canonical spelling must replace the legacy row, not append a twin.
	loaded.Upsert(loaded.Credentials[0])
	if len(loaded.Credentials) != 1 {
		t.Fatalf("upsert appended a duplicate: %d rows", len(loaded.Credentials))
	}
}

func TestSaveCanonicalizesIDsForDirectCallers(t *testing.T) {
	home := t.TempDir()
	rawID := []byte{0xfb, 0xff, 0xbf, 0x01}
	std := base64.StdEncoding.EncodeToString(rawID)
	canonical := base64.RawURLEncoding.EncodeToString(rawID)
	c := cred("save", "octocat")
	c.CredentialID = std
	name, err := SecretName("github.com", std)
	if err != nil {
		t.Fatal(err)
	}
	c.Secret = name
	if err := Save(home, File{V: FileVersion, Credentials: []Credential{c}}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(Path(home))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk File
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	if got := onDisk.Credentials[0].CredentialID; got != canonical {
		t.Fatalf("stored id = %q, want %q", got, canonical)
	}
}

func TestValidateRejectsSecretDerivedFromRawSpelling(t *testing.T) {
	rawID := []byte{0xfb, 0xff, 0xbf, 0x01}
	std := base64.StdEncoding.EncodeToString(rawID)
	// This is what a hypothetical pre-normalisation build wrote: the secret
	// name hashed the literal Base64 text. Such a row must fail closed instead
	// of silently pointing at a different key.
	legacy, err := secretNameFromBytes("github.com", []byte(std))
	if err != nil {
		t.Fatal(err)
	}
	c := Credential{
		RPID:          "github.com",
		CredentialID:  std,
		UserName:      "octocat",
		Alg:           AlgES256,
		PublicKeyCOSE: base64.RawURLEncoding.EncodeToString([]byte("cose")),
		Secret:        legacy,
	}
	if err := c.Validate(); err == nil {
		t.Fatal("secret derived from the raw spelling was accepted")
	}
	// Positive control: the same row validates once the secret uses the
	// canonical derivation.
	if want, err := SecretName("github.com", std); err == nil {
		c.Secret = want
		if err := c.Validate(); err != nil {
			t.Fatalf("canonical secret rejected: %v", err)
		}
	} else {
		t.Fatal(err)
	}
}
