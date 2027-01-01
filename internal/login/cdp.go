package login

import (
	"context"
	"fmt"
	"strings"

	cdpclient "github.com/camem2442/keycli/internal/cdp"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/site"
)

// One browser target can serve many documents. Scope each invocation to
// the first available document, including its same-origin subframes.
type cdp struct {
	*cdpclient.Client
	document string
	changed  bool
}

// ValidateCDPURL rejects anything that is not a loopback page target.
func ValidateCDPURL(raw string) error {
	return cdpclient.ValidateURL(raw)
}

// PageTargetID is the tab a run was pointed at, or "" when --cdp was not one.
func PageTargetID(raw string) string {
	return cdpclient.TargetID(raw)
}

// ResolveCDP turns --cdp into a page WebSocket URL. A ws:// page target is
// used as given. A loopback http(s) DevTools endpoint (for example
// http://127.0.0.1:9222) is resolved to the single open page that belongs to
// siteHost, so the caller does not have to copy a webSocketDebuggerUrl by
// hand. It never guesses between several pages.
func ResolveCDP(ctx context.Context, raw, siteHost string, allowHTTP bool) (string, error) {
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://") {
		target, err := cdpclient.ResolvePageTarget(ctx, raw, func(t cdpclient.PageTarget) bool {
			return site.MatchOrigin(siteHost, t.URL, allowHTTP) == nil
		})
		if err != nil {
			return "", fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
		}
		if err := ValidateCDPURL(target.WSURL); err != nil {
			return "", fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
		}
		return target.WSURL, nil
	}
	if err := ValidateCDPURL(raw); err != nil {
		return "", fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
	}
	return raw, nil
}

func dialCDP(ctx context.Context, raw string) (*cdp, error) {
	client, err := cdpclient.Dial(ctx, raw)
	if err != nil {
		return nil, err
	}
	return &cdp{Client: client}, nil
}
