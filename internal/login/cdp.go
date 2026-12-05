package login

import (
	"context"

	cdpclient "github.com/camem2442/keycli/internal/cdp"
)

// cdp is the shared page-target client. The alias keeps the existing login
// call sites readable while `internal/cdp` is reused by the passkey broker.
type cdp = cdpclient.Client

// ValidateCDPURL rejects anything that is not a loopback page target.
func ValidateCDPURL(raw string) error {
	return cdpclient.ValidateURL(raw)
}

func dialCDP(ctx context.Context, raw string) (*cdp, error) {
	return cdpclient.Dial(ctx, raw)
}
