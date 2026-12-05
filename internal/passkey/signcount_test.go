package passkey

import (
	"encoding/base64"
	"testing"
)

func testCredential(t *testing.T, rpID string, count int64) Credential {
	t.Helper()
	id := base64.RawURLEncoding.EncodeToString([]byte("credential-id-1"))
	secret, err := SecretName(rpID, id)
	if err != nil {
		t.Fatal(err)
	}
	return Credential{
		RPID:          rpID,
		CredentialID:  id,
		Alg:           AlgES256,
		PublicKeyCOSE: base64.RawURLEncoding.EncodeToString([]byte{1, 2, 3}),
		Secret:        secret,
		SignCount:     count,
	}
}

func TestAdvanceSignCountNeverMovesBackwards(t *testing.T) {
	f := File{V: FileVersion, Credentials: []Credential{testCredential(t, "example.com", 7)}}
	if !advanceSignCount(&f, "example.com", f.Credentials[0].CredentialID, 6, "t1") {
		t.Fatal("credential not found")
	}
	if got := f.Credentials[0].SignCount; got != 7 {
		t.Fatalf("counter moved backwards to %d", got)
	}
	if f.Credentials[0].LastUsedAt != "t1" {
		t.Fatalf("last used not updated: %q", f.Credentials[0].LastUsedAt)
	}
	if !advanceSignCount(&f, "example.com", f.Credentials[0].CredentialID, 8, "t2") {
		t.Fatal("credential not found")
	}
	if got := f.Credentials[0].SignCount; got != 8 {
		t.Fatalf("counter did not advance: %d", got)
	}
}

func TestAdvanceSignCountIgnoresOtherCredentials(t *testing.T) {
	cred := testCredential(t, "example.com", 3)
	f := File{V: FileVersion, Credentials: []Credential{cred}}
	if advanceSignCount(&f, "example.com", "different-id", 9, "t") {
		t.Fatal("unknown credential matched")
	}
	if advanceSignCount(&f, "other.example", cred.CredentialID, 9, "t") {
		t.Fatal("wrong RP matched")
	}
	if f.Credentials[0].SignCount != 3 {
		t.Fatalf("unrelated credential changed: %d", f.Credentials[0].SignCount)
	}
}

func TestOutOfOrderWritesKeepTheHigherCounter(t *testing.T) {
	home := t.TempDir()
	cred := testCredential(t, "example.com", 5)
	if err := Save(home, File{V: FileVersion, Credentials: []Credential{cred}}); err != nil {
		t.Fatal(err)
	}
	// Login A receives 7 and writes first; login B receives 6 and finishes
	// later. The stored counter must stay at 7.
	for _, count := range []int64{7, 6} {
		if _, err := Update(home, func(f *File) error {
			advanceSignCount(f, cred.RPID, cred.CredentialID, count, "t")
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if got.Credentials[0].SignCount != 7 {
		t.Fatalf("stored counter regressed to %d", got.Credentials[0].SignCount)
	}
}
