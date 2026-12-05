package passkey

import (
	"encoding/base64"
	"strings"
	"testing"
)

func TestSecretNameIsStableAndScoped(t *testing.T) {
	id := base64.RawURLEncoding.EncodeToString([]byte("credential-one"))
	first, err := SecretName("github.com", id)
	if err != nil {
		t.Fatal(err)
	}
	second, err := SecretName("GitHub.COM", id)
	if err != nil {
		t.Fatal(err)
	}
	if first != second {
		t.Fatalf("secret name is not stable: %q != %q", first, second)
	}
	if !strings.HasPrefix(first, "passkey-github-com-") {
		t.Fatalf("unexpected name %q", first)
	}
	other, err := SecretName("github.com", base64.RawURLEncoding.EncodeToString([]byte("credential-two")))
	if err != nil {
		t.Fatal(err)
	}
	if first == other {
		t.Fatal("different credentials share a secret name")
	}
}

func TestSecretNameRejectsEmptyRP(t *testing.T) {
	if _, err := SecretName("---", "abc"); err == nil {
		t.Fatal("expected an error for an unusable rp id")
	}
}

func TestCredentialValidate(t *testing.T) {
	id := base64.RawURLEncoding.EncodeToString([]byte("id"))
	name, err := SecretName("github.com", id)
	if err != nil {
		t.Fatal(err)
	}
	good := Credential{
		RPID:          "github.com",
		CredentialID:  id,
		Alg:           AlgES256,
		PublicKeyCOSE: base64.RawURLEncoding.EncodeToString([]byte("cose")),
		Secret:        name,
	}
	if err := good.Validate(); err != nil {
		t.Fatalf("valid credential rejected: %v", err)
	}
	bad := []Credential{
		{RPID: "", CredentialID: good.CredentialID, Alg: AlgES256, Secret: "s"},
		{RPID: good.RPID, CredentialID: "", Alg: AlgES256, Secret: "s"},
		{RPID: good.RPID, CredentialID: "!!!", Alg: AlgES256, Secret: "s"},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: -257, Secret: "s"},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: AlgES256},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: AlgES256, Secret: "github"},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: AlgES256, Secret: name, PublicKeyCOSE: ""},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: AlgES256, Secret: name, PublicKeyCOSE: "!!"},
		{RPID: good.RPID, CredentialID: good.CredentialID, Alg: AlgES256, Secret: name, PublicKeyCOSE: good.PublicKeyCOSE, SignCount: -2},
	}
	for i, c := range bad {
		if err := c.Validate(); err == nil {
			t.Fatalf("case %d: expected an error", i)
		}
	}
}

func TestCredentialStringIsRedacted(t *testing.T) {
	c := Credential{CredentialID: "secretish", Secret: "name"}
	if got := c.String(); strings.Contains(got, "secretish") {
		t.Fatalf("String leaks the credential id: %s", got)
	}
	if got := c.GoString(); strings.Contains(got, "secretish") {
		t.Fatalf("GoString leaks the credential id: %s", got)
	}
}
