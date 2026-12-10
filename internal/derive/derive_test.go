package derive

import (
	"context"
	"errors"
	"testing"

	"github.com/camem2442/keycli/internal/config"
)

func cfgWith(purpose, key, material string) config.Config {
	return config.Config{Derive: map[string]config.DeriveSpec{purpose: {Key: key, Material: material}}}
}

const (
	testPurpose  = "mocktimer-pin"
	testKey      = "0123456789abcdef0123456789abcdef"
	testMaterial = "mocktimer-account-erasure/v1\x00config\x00key-pin"
	// Pinned by an independent HMAC-SHA256 implementation.
	testVector = "8caa1fb72d9f789b8ecfa54fcebf2d62ebf502205154906c1883da61df2cca4b"
)

type fakeGetter struct {
	value []byte
	err   error
	asked []string
}

func (f *fakeGetter) GetWithSource(_ context.Context, name string) ([]byte, string, string, error) {
	f.asked = append(f.asked, name)
	return f.value, "test", "fake", f.err
}

func TestLookupUnknownPurposeFailsClosed(t *testing.T) {
	if _, err := Lookup(cfgWith(testPurpose, testKey, testMaterial), "other"); !errors.Is(err, ErrUnknownPurpose) {
		t.Fatalf("got %v, want ErrUnknownPurpose", err)
	}
}

func TestLookupNormalizesAndValidates(t *testing.T) {
	cfg := config.Config{Derive: map[string]config.DeriveSpec{"mixed": {Key: " key-name ", Material: "m"}}}
	spec, err := Lookup(cfg, "MIXED")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if spec.Key != "key-name" || string(spec.Material) != "m" {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	if _, err := Lookup(cfgWith(testPurpose, "", testMaterial), testPurpose); !errors.Is(err, ErrEmptyKeyName) {
		t.Fatalf("got %v, want ErrEmptyKeyName", err)
	}
	if _, err := Lookup(cfgWith(testPurpose, testKey, ""), testPurpose); !errors.Is(err, ErrEmptyMaterial) {
		t.Fatalf("got %v, want ErrEmptyMaterial", err)
	}
}

func TestSumMatchesKnownVector(t *testing.T) {
	spec, err := Lookup(cfgWith(testPurpose, testKey, testMaterial), testPurpose)
	if err != nil {
		t.Fatal(err)
	}
	g := &fakeGetter{value: []byte(testKey)}
	got, err := Sum(context.Background(), g, spec)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if got != testVector {
		t.Fatalf("got %s, want %s", got, testVector)
	}
	if len(g.asked) != 1 || g.asked[0] != testKey {
		t.Fatalf("key name not resolved exactly: %v", g.asked)
	}
}

func TestSumRejectsShortKeyAndPropagatesLookupErrors(t *testing.T) {
	spec, err := Lookup(cfgWith(testPurpose, testKey, testMaterial), testPurpose)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Sum(context.Background(), &fakeGetter{value: []byte("short")}, spec); !errors.Is(err, ErrKeyTooShort) {
		t.Fatalf("got %v, want ErrKeyTooShort", err)
	}
	want := errors.New("boom")
	if _, err := Sum(context.Background(), &fakeGetter{err: want}, spec); !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestSumRejectsLongMaterial(t *testing.T) {
	long := make([]byte, MaxMaterialBytes+1)
	spec := Spec{Key: testKey, Material: long}
	if _, err := Sum(context.Background(), &fakeGetter{value: []byte(testKey)}, spec); !errors.Is(err, ErrMaterialTooLong) {
		t.Fatalf("got %v, want ErrMaterialTooLong", err)
	}
}
