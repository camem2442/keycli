package file

import (
	"encoding/base64"
	"testing"
)

func TestSecretRecordDecodeValueLegacyAndBase64(t *testing.T) {
	legacy := secretRecord{Value: "old plain text"}
	got, err := legacy.decodeValue()
	if err != nil || string(got) != "old plain text" {
		t.Fatalf("legacy decode: %q %v", got, err)
	}

	raw := []byte{0x00, 0xff, 0xfe}
	encoded := secretRecord{ValueB64: base64.StdEncoding.EncodeToString(raw)}
	got, err = encoded.decodeValue()
	if err != nil || string(got) != string(raw) {
		t.Fatalf("base64 decode: %x %v", got, err)
	}

	broken := secretRecord{ValueB64: "not base64!"}
	if _, err := broken.decodeValue(); err == nil {
		t.Fatal("expected invalid base64 to fail closed")
	}
}
