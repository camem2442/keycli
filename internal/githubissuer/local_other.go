//go:build !linux

package githubissuer

import "context"

func Reacquire(_ context.Context, _ string, _ uint32, _, _ string) (Lease, error) {
	return Lease{}, ErrUnavailable
}

func Serve(context.Context, string) error { return ErrUnavailable }

func AcquireFor(context.Context, string, uint32, int64, int64, Scope) (Lease, error) {
	return Lease{}, ErrUnavailable
}

func BootDigest() (string, error) { return "", ErrUnavailable }

func Preflight(string) (PreflightResult, error) { return PreflightResult{}, ErrUnavailable }

func CheckRegistration(context.Context, string, func(PreflightResult) bool) (PreflightResult, error) {
	return PreflightResult{}, ErrUnavailable
}

func ReacquireFor(context.Context, string, uint32, int64, int64, Scope, string) (Lease, error) {
	return Lease{}, ErrUnavailable
}
