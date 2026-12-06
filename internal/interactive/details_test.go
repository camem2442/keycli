package interactive

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/kcerrors"
)

func TestLoadSecretDetail(t *testing.T) {
	value := []byte("synthetic-value")
	a := interactiveApp(t, &fakeBackend{values: map[string][]byte{"demo": value}})

	d, err := loadSecretDetail(context.Background(), a, "demo")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "demo" || d.BackendName != "fake" || d.Source != "fake:fake" || !bytes.Equal(d.Value, value) {
		t.Fatalf("detail = %+v", d)
	}
}

func TestLoadSecretDetailPropagatesError(t *testing.T) {
	a := interactiveApp(t, &fakeBackend{})
	if _, err := loadSecretDetail(context.Background(), a, "missing"); !errors.Is(err, kcerrors.ErrNotFound) {
		t.Fatalf("err = %v, want not found", err)
	}
}

func TestRenderSecretHeader(t *testing.T) {
	out := renderSecretHeader(secretDetail{Name: "demo", BackendName: "store", Source: "env", Value: []byte("abcde")})
	for _, want := range []string{"demo", "저장소: store", "출처:   env", "크기:   5 바이트"} {
		if !strings.Contains(out, want) {
			t.Fatalf("header missing %q:\n%s", want, out)
		}
	}

	noSource := renderSecretHeader(secretDetail{Name: "demo", BackendName: "store"})
	if strings.Contains(noSource, "출처") {
		t.Fatalf("empty source rendered:\n%s", noSource)
	}
}

func TestRenderSecretValueMasksByDefault(t *testing.T) {
	out := renderSecretValue([]byte("abc"), false)
	if !strings.Contains(out, "***") || !strings.Contains(out, "(마스킹됨)") {
		t.Fatalf("short value not masked:\n%s", out)
	}

	long := []byte("012345678901234567890") // 21 bytes, synthetic
	out = renderSecretValue(long, false)
	if !strings.Contains(out, strings.Repeat("*", 20)+"...") {
		t.Fatalf("long value mask = %q", out)
	}
	if strings.Contains(out, string(long)) {
		t.Fatalf("masked output leaked the value:\n%s", out)
	}
}

func TestRenderSecretValueRevealsOnRequest(t *testing.T) {
	out := renderSecretValue([]byte("synthetic-value"), true)
	if !strings.Contains(out, "synthetic-value") || strings.Contains(out, "마스킹됨") {
		t.Fatalf("revealed value = %q", out)
	}
}
