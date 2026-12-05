// Package totp derives one-time codes from an otpauth URI.
//
// It implements the generator side of RFC 6238 (TOTP), RFC 4226 (HOTP) and the
// Steam Guard variant. The seed is a secret: no error returned here repeats
// it, and Config is not printable.
package totp

import (
	"crypto/hmac"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"encoding/base32"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"hash"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Kind is the code family of one entry.
type Kind string

const (
	// KindTOTP is the RFC 6238 time-based code.
	KindTOTP Kind = "totp"
	// KindHOTP is the RFC 4226 counter-based code. Its counter must be
	// persisted between uses or the same code repeats.
	KindHOTP Kind = "hotp"
	// KindSteam is Steam Guard: five characters from a custom alphabet.
	KindSteam Kind = "steam"
)

// Config is one one-time-code entry.
type Config struct {
	kind      Kind
	secret    []byte
	algorithm string
	digits    int
	period    int
	counter   int64
}

// Kind reports the code family.
func (c Config) Kind() Kind { return c.kind }

// Counter is the counter embedded in a HOTP URI (0 when absent).
func (c Config) Counter() int64 { return c.counter }

// String keeps a Config out of logs and error messages.
func (Config) String() string { return "totp.Config{redacted}" }

// GoString keeps a Config out of %#v output.
func (Config) GoString() string { return "totp.Config{redacted}" }

// Digits and Period expose the non-secret parameters.
func (c Config) Digits() int { return c.digits }

func (c Config) Period() int { return c.period }

// Algorithm exposes the HMAC algorithm name.
func (c Config) Algorithm() string { return c.algorithm }

// Parse accepts an otpauth://totp URI, including Apple's label-less spelling
// ("otpauth://totp?secret=…"), or a bare Base32 seed with the RFC defaults.
func Parse(value string) (Config, error) {
	raw := strings.TrimSpace(value)
	if raw == "" {
		return Config{}, errors.New("empty otp value")
	}
	if !strings.Contains(strings.ToLower(raw), "://") {
		secret, err := decodeBase32(raw)
		if err != nil {
			return Config{}, err
		}
		return Config{secret: secret, algorithm: "SHA1", digits: 6, period: 30}, nil
	}

	lower := strings.ToLower(raw)
	if !strings.HasPrefix(lower, "otpauth://") {
		return Config{}, errors.New("unsupported otp URI scheme")
	}
	switch {
	case strings.HasPrefix(lower, "otpauth://totp"):
	case strings.HasPrefix(lower, "otpauth://hotp"):
	default:
		return Config{}, errors.New("unsupported otp URI type")
	}

	query := ""
	if i := strings.IndexByte(raw, '?'); i >= 0 {
		query = raw[i+1:]
	}
	params := map[string]string{}
	for _, pair := range strings.Split(query, "&") {
		if pair == "" {
			continue
		}
		key, val, _ := strings.Cut(pair, "=")
		params[strings.ToLower(unescape(key))] = unescape(val)
	}

	secretRaw := params["secret"]
	if secretRaw == "" {
		return Config{}, errors.New("otp URI has no secret parameter")
	}

	// Steam Guard stores the shared secret as Base64; everything else uses
	// Base32. The encoder parameter is the only signal we trust.
	steam := strings.EqualFold(params["encoder"], "steam")
	var secret []byte
	var err error
	if steam {
		secret, err = decodeSteamSecret(secretRaw)
	} else {
		secret, err = decodeBase32(secretRaw)
	}
	if err != nil {
		return Config{}, err
	}

	cfg := Config{kind: KindTOTP, secret: secret, algorithm: "SHA1", digits: 6, period: 30}
	if strings.HasPrefix(lower, "otpauth://hotp") {
		cfg.kind = KindHOTP
		if raw := params["counter"]; raw != "" {
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || n < 0 {
				return Config{}, errors.New("otp counter must be a non-negative integer")
			}
			cfg.counter = n
		}
	}
	if steam {
		if cfg.kind != KindTOTP {
			return Config{}, errors.New("Steam encoding is only supported for time-based codes")
		}
		// Steam Guard is fixed to HMAC-SHA1, 30 seconds, five characters.
		cfg.kind = KindSteam
		cfg.algorithm = "SHA1"
		cfg.period = 30
		return cfg, nil
	}
	if alg := strings.ToUpper(params["algorithm"]); alg != "" {
		switch alg {
		case "SHA1", "SHA256", "SHA512":
			cfg.algorithm = alg
		default:
			return Config{}, fmt.Errorf("unsupported otp algorithm %q", alg)
		}
	}
	if d := params["digits"]; d != "" {
		n, err := strconv.Atoi(d)
		if err != nil || n < 6 || n > 8 {
			return Config{}, errors.New("otp digits must be 6, 7 or 8")
		}
		cfg.digits = n
	}
	if p := params["period"]; p != "" {
		n, err := strconv.Atoi(p)
		if err != nil || n < 1 || n > 300 {
			return Config{}, errors.New("otp period must be between 1 and 300 seconds")
		}
		cfg.period = n
	}
	return cfg, nil
}

// Step is the time step that contains t.
func (c Config) Step(t time.Time) (int64, error) {
	if c.kind == KindHOTP {
		return 0, errors.New("HOTP uses a counter, not a time step")
	}
	if c.period <= 0 || len(c.secret) == 0 {
		return 0, errors.New("otp config is not initialised")
	}
	step := t.Unix() / int64(c.period)
	if step < 0 {
		return 0, errors.New("time before the unix epoch")
	}
	return step, nil
}

// Code returns the code for the step that contains t. HOTP has no time step
// and returns an error; use CounterCode with a reserved counter.
func (c Config) Code(t time.Time) (string, error) {
	step, err := c.Step(t)
	if err != nil {
		return "", err
	}
	if c.kind == KindSteam {
		return c.steamCode(step)
	}
	return c.truncate(step)
}

// CounterCode returns the HOTP code for an explicitly reserved counter.
func (c Config) CounterCode(counter int64) (string, error) {
	if c.kind != KindHOTP {
		return "", errors.New("this entry is not counter-based")
	}
	if counter < 0 {
		return "", errors.New("otp counter must be non-negative")
	}
	return c.truncate(counter)
}

func (c Config) truncate(counter int64) (string, error) {
	if len(c.secret) == 0 {
		return "", errors.New("otp config is not initialised")
	}
	msg := counterBytes(counter)
	mac := hmac.New(c.hash, c.secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	binary32 := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	mod := uint32(1)
	for i := 0; i < c.digits; i++ {
		mod *= 10
	}
	return fmt.Sprintf("%0*d", c.digits, binary32%mod), nil
}

// steamAlphabet is the Steam Guard character set.
const steamAlphabet = "23456789BCDFGHJKMNPQRTVWXY"

func (c Config) steamCode(counter int64) (string, error) {
	if len(c.secret) == 0 {
		return "", errors.New("otp config is not initialised")
	}
	msg := counterBytes(counter)
	mac := hmac.New(sha1.New, c.secret)
	mac.Write(msg[:])
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0x0f
	value := (uint32(sum[offset]&0x7f) << 24) |
		(uint32(sum[offset+1]) << 16) |
		(uint32(sum[offset+2]) << 8) |
		uint32(sum[offset+3])
	out := make([]byte, 5)
	for i := range out {
		out[i] = steamAlphabet[value%uint32(len(steamAlphabet))]
		value /= uint32(len(steamAlphabet))
	}
	return string(out), nil
}

func counterBytes(counter int64) [8]byte {
	var msg [8]byte
	binary.BigEndian.PutUint64(msg[:], uint64(counter))
	return msg
}

func (c Config) hash() hash.Hash {
	switch c.algorithm {
	case "SHA256":
		return sha256.New()
	case "SHA512":
		return sha512.New()
	default:
		return sha1.New()
	}
}

// unescape decodes %XX in a query component and leaves '+' alone, because a
// Base64 secret can contain a literal plus.
func unescape(value string) string {
	if decoded, err := url.PathUnescape(value); err == nil {
		return decoded
	}
	return value
}

// decodeSteamSecret accepts the Base64 shared secret Steam uses, falling back
// to Base32 for exports that rewrote it.
func decodeSteamSecret(value string) ([]byte, error) {
	clean := strings.Join(strings.Fields(value), "")
	if clean == "" {
		return nil, errors.New("otp secret is empty")
	}
	looksBase64 := strings.ContainsAny(clean, "abcdefghijklmnopqrstuvwxyz+/=")
	if looksBase64 {
		if raw, err := base64.StdEncoding.DecodeString(clean); err == nil && len(raw) > 0 {
			return raw, nil
		}
		if raw, err := base64.RawStdEncoding.DecodeString(clean); err == nil && len(raw) > 0 {
			return raw, nil
		}
	}
	if raw, err := decodeBase32(clean); err == nil {
		return raw, nil
	}
	if raw, err := base64.StdEncoding.DecodeString(clean); err == nil && len(raw) > 0 {
		return raw, nil
	}
	return nil, errors.New("otp secret is neither Base64 nor Base32")
}

func decodeBase32(value string) ([]byte, error) {
	clean := strings.ToUpper(strings.Join(strings.Fields(value), ""))
	clean = strings.TrimRight(clean, "=")
	if clean == "" {
		return nil, errors.New("otp secret is empty")
	}
	// Base32 (RFC 4648) is A-Z and 2-7. Lowercase was folded above.
	for _, r := range clean {
		if !((r >= 'A' && r <= 'Z') || (r >= '2' && r <= '7')) {
			return nil, errors.New("otp secret is not valid Base32")
		}
	}
	if pad := len(clean) % 8; pad != 0 {
		clean += strings.Repeat("=", 8-pad)
	}
	secret, err := base32.StdEncoding.DecodeString(clean)
	if err != nil {
		return nil, errors.New("otp secret is not valid Base32")
	}
	return secret, nil
}
