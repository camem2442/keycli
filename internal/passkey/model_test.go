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

func TestCredentialIDEncodings(t *testing.T) {
	// 0xfb 0xff 0xbf produce '+' and '/' in standard Base64, so the std/url
	// alphabets really differ here.
	raw := []byte{0xfb, 0xff, 0xbf, 0x01}
	variants := []string{
		base64.RawURLEncoding.EncodeToString(raw),
		base64.URLEncoding.EncodeToString(raw),
		base64.StdEncoding.EncodeToString(raw), // Chrome's CDP spelling
		base64.RawStdEncoding.EncodeToString(raw),
	}
	if !strings.Contains(variants[2], "+") || !strings.Contains(variants[2], "/") {
		t.Fatalf("test bytes do not exercise the standard alphabet: %q", variants[2])
	}
	if !strings.Contains(variants[0], "-") || !strings.Contains(variants[0], "_") {
		t.Fatalf("test bytes do not exercise the URL alphabet: %q", variants[0])
	}
	for _, v := range variants {
		id, err := canonicalCredentialID(v)
		if err != nil {
			t.Fatalf("canonical %q: %v", v, err)
		}
		if id != variants[0] {
			t.Fatalf("canonical %q = %q, want %q", v, id, variants[0])
		}
		out, err := encodeCredentialIDForBrowser(id)
		if err != nil {
			t.Fatal(err)
		}
		if out != variants[2] {
			t.Fatalf("browser encoding = %q, want standard padded %q", out, variants[2])
		}
	}
	for _, bad := range []string{"", "!!!", "AB", "AA\n", " AA"} {
		if _, err := canonicalCredentialID(bad); err == nil {
			t.Fatalf("invalid credential id %q accepted", bad)
		}
	}
	c := Credential{
		RPID:          "github.com",
		CredentialID:  variants[2], // padded standard Base64
		Alg:           AlgES256,
		PublicKeyCOSE: base64.RawURLEncoding.EncodeToString([]byte("cose")),
	}
	name, err := SecretName(c.RPID, c.CredentialID)
	if err != nil {
		t.Fatal(err)
	}
	c.Secret = name
	if err := c.Validate(); err != nil {
		t.Fatalf("standard Base64 credential id rejected: %v", err)
	}
}
