// Package derive computes purpose-scoped derived values (HMAC-SHA256) from a
// locally resolved secret without ever returning the secret itself.
//
// The caller does not supply a message: the key name and the material both come
// from the owner's config, so exposing this package over a network does not
// hand out a chosen-message HMAC oracle.
package derive

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/camem2442/keycli/internal/config"
)

// Errors are fail-closed: every one of them means "do not use a fallback".
var (
	ErrUnknownPurpose  = errors.New("derive: unknown purpose")
	ErrEmptyKeyName    = errors.New("derive: purpose has no key name")
	ErrEmptyMaterial   = errors.New("derive: purpose has no material")
	ErrMaterialTooLong = errors.New("derive: material exceeds 512 bytes")
	ErrKeyTooShort     = errors.New("derive: key material is shorter than 16 bytes")
	ErrKeyTooLong      = errors.New("derive: key material is longer than 4096 bytes")
)

// Bounds keep a mistyped config from turning into a silent weak key or a
// multi-megabyte HMAC input.
const (
	MinKeyBytes      = 16
	MaxKeyBytes      = 4096
	MaxMaterialBytes = 512
)

// Getter is the read surface the broker needs. resolve.Resolver satisfies it.
type Getter interface {
	GetWithSource(ctx context.Context, name string) ([]byte, string, string, error)
}

// Spec is the owner-approved definition of one purpose.
type Spec struct {
	Purpose  string
	Key      string
	Material []byte
}

// Lookup resolves an exact purpose name against the owner's config. It never
// falls back to a derived or fuzzy name.
func Lookup(cfg config.Config, purpose string) (Spec, error) {
	name := strings.ToLower(strings.TrimSpace(purpose))
	if name == "" {
		return Spec{}, ErrUnknownPurpose
	}
	raw, ok := cfg.Derive[name]
	if !ok {
		return Spec{}, ErrUnknownPurpose
	}
	spec := Spec{
		Purpose:  name,
		Key:      strings.TrimSpace(raw.Key),
		Material: []byte(raw.Material),
	}
	if spec.Key == "" {
		return Spec{}, ErrEmptyKeyName
	}
	if len(spec.Material) == 0 {
		return Spec{}, ErrEmptyMaterial
	}
	if len(spec.Material) > MaxMaterialBytes {
		return Spec{}, ErrMaterialTooLong
	}
	return spec, nil
}

// Sum resolves the spec's key and returns the lower-case hex HMAC-SHA256 of the
// spec's fixed material. The key is never returned, logged or echoed.
func Sum(ctx context.Context, g Getter, spec Spec) (string, error) {
	if len(spec.Material) == 0 {
		return "", ErrEmptyMaterial
	}
	if len(spec.Material) > MaxMaterialBytes {
		return "", ErrMaterialTooLong
	}
	value, _, _, err := g.GetWithSource(ctx, spec.Key)
	if err != nil {
		return "", err
	}
	defer wipe(value)
	if len(value) < MinKeyBytes {
		return "", ErrKeyTooShort
	}
	if len(value) > MaxKeyBytes {
		return "", ErrKeyTooLong
	}
	return HexSum(value, spec.Material), nil
}

// HexSum is the single place that defines the derived encoding.
func HexSum(key, material []byte) string {
	mac := hmac.New(sha256.New, key)
	mac.Write(material)
	return hex.EncodeToString(mac.Sum(nil))
}

func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
