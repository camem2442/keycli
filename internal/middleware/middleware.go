package middleware

import "context"

// Lookup resolves a secret name to its raw value.
type Lookup func(ctx context.Context, name string) ([]byte, string, error)

// Middleware wraps a Lookup chain.
type Middleware func(next Lookup) Lookup
