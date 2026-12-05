// Package otputil derives one-time codes for CLI commands. Only the code is
// returned; the seed stays in the resolver and is never logged.
package otputil

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/middleware"
	"github.com/camem2442/keycli/internal/otpstate"
	"github.com/camem2442/keycli/internal/totp"
)

// Code reads one entry through the named command's policy/audit path and
// returns its current code. Errors never carry the seed; callers print only
// the code.
func Code(ctx context.Context, a *app.App, command, name string, now time.Time) (totp.Config, string, error) {
	value, _, err := a.Resolver.Get(middleware.WithCommand(ctx, command), name)
	if err != nil {
		return totp.Config{}, "", err
	}
	cfg, err := totp.Parse(string(value))
	if err != nil {
		return totp.Config{}, "", fmt.Errorf("%s: %w", name, err)
	}
	code, err := CodeFor(a.Home, StateKey(a, name), cfg, now, false)
	if err != nil {
		return totp.Config{}, "", err
	}
	return cfg, code, nil
}

// StateKey is the canonical, case-folded identity used for counter/step
// state. Aliases and differently cased spellings must share one entry.
func StateKey(a *app.App, name string) string {
	return strings.ToLower(a.Resolver.CanonicalName(name))
}

// CodeFor derives a code, reserving the HOTP counter or (with fresh) the
// TOTP step before returning it. Errors never carry the seed.
func CodeFor(home, name string, cfg totp.Config, now time.Time, fresh bool) (string, error) {
	if cfg.Kind() == totp.KindHOTP {
		counter, err := otpstate.NextCounter(home, name, cfg.Counter())
		if err != nil {
			return "", err
		}
		return cfg.CounterCode(counter)
	}
	if fresh {
		step, err := cfg.Step(now)
		if err != nil {
			return "", err
		}
		ok, err := otpstate.ReserveStep(home, name, step)
		if err != nil {
			return "", err
		}
		if !ok {
			period := int64(cfg.Period())
			wait := time.Duration(period-now.Unix()%period) * time.Second
			return "", fmt.Errorf("a code for this step was already used; retry in %s: %w", wait.Round(time.Second), kcerrors.ErrBlocked)
		}
	}
	return cfg.Code(now)
}

// EnvKey derives a valid environment variable name for a generated code.
func EnvKey(name string) string {
	var b []byte
	for i := 0; i < len(name); i++ {
		c := name[i]
		switch {
		case c >= 'a' && c <= 'z':
			b = append(b, c-'a'+'A')
		case c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
			b = append(b, c)
		default:
			if len(b) > 0 && b[len(b)-1] != '_' {
				b = append(b, '_')
			}
		}
	}
	key := string(b)
	for len(key) > 0 && key[0] >= '0' && key[0] <= '9' {
		key = key[1:]
	}
	if key == "" {
		key = "OTP"
	}
	if strings.HasSuffix(key, "_OTP") {
		return key
	}
	return key + "_OTP"
}
