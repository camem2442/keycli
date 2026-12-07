---
status: source-only-pilot
date: 2026-11-23
extends: portable-native-oauth-discovery-r0.md
---

# Portable native OAuth discovery fetch R0

Package: `internal/auth/oauth/discoveryfetch`

The parser in `portable-native-oauth-discovery-r0` is **deliberately free of
network** (the `oauth` package doc: "performs no network, browser, filesystem, or
secret-store operations"). This package owns only the opposite side, one step:
GET the well-known URL **once** and pass the body to `oauth.ParseDiscovery`.

The package is split so that the pure boundary is visible in the import graph.
Code that imports `oauth` can still tell at the type level that there is no network.

## Flow

```text
oauth.DiscoveryURL(issuer)        // issuer pin → well-known URL (HTTPS enforced)
GET, Accept: application/json     // no credentials
requireSameURL(target, resp.Request)
status == 200
Content-Type == application/json or application/*+json
io.LimitReader(body, MaxBytes+1)
oauth.ParseDiscovery(body, issuer) // re-validate, including issuer exact match
```

## Refusal rules

| condition | error |
| --- | --- |
| `doer` is nil, request fails, response/body is nil, read fails, ctx cancelled | `ErrTransport` |
| the response's `Request.URL` differs from the requested well-known URL, or `Request` is absent | `ErrRedirect` |
| status ≠ 200 | `ErrStatus` |
| Content-Type is not JSON (e.g. `text/html` from a login page) | `ErrContentType` (**policy**; RFC 8414 does not specify a media type) |
| body exceeds `MaxBytes` (default `oauth.MaxDiscoveryBytes` = 64KB) | `ErrTooLarge` |
| the issuer itself is not trustworthy | `oauth.ErrDiscoveryIssuer` (before attempting the request) |
| the document describes a different issuer | `oauth.ErrDiscoveryIssuer` |
| any other document defect | `oauth.ErrDiscovery*` |

Transport-layer errors are wrapped in `ErrTransport` but **preserve the cause with
`%w`**. The caller can distinguish timeouts with
`errors.Is(err, context.DeadlineExceeded)` or `net.Error`.

**Redirects are refused after the fact.** `*http.Client` follows redirects by
default, so the URL we requested is compared with the URL that actually produced
the response. The comparison is post-hoc because the `Doer` interface does not
expose `CheckRedirect`, and since we send no credentials the damage from following
is limited to "we almost accepted another issuer's document".

**The 64KB body cap equals the parser cap.** Cutting here first keeps the parser
from reading a huge input.

## What this does not claim

1. **No cache** — a network call per invocation. Expiry, ETag and If-None-Match are not implemented.
2. **No retry or backoff** — one failure is returned as is. Retry is a policy decision and the caller's job.
3. **TLS verification is the `Doer`'s responsibility** — `*http.Client` verifies by default. A caller injecting a custom `Doer` must know that, and this package cannot enforce verification.
4. **`Doer` trust** — if a `Doer` misreports `Request.URL`, the pin check is fooled. That is code in the same process, so it is outside the threat model.
5. **DCR, JWKS, token exchange** — not implemented.
6. **Proxy, mTLS, observability** — injected by the caller through `Doer`.

## Verification

```text
gofmt -l internal/auth/oauth/discoveryfetch/   no output
go vet ./internal/auth/oauth/discoveryfetch/...  PASS
go test -count=1 ./internal/auth/oauth/discoveryfetch/...  PASS
go test -race -count=1 ...                                  PASS
go build ./...                                              PASS
```

The tests use no network (fake `Doer`). Mutation testing confirmed that the tests
actually pin the defenses.

| mutation | result |
| --- | --- |
| reduce URL comparison to host only | `TestFetchRefusesRedirectedResponse` **FAIL** (path and scheme sub-cases) |
| drop scheme from URL comparison | `TestFetchRefusesRedirectedResponse/scheme_downgrade` **FAIL** |
| remove Content-Type check | `TestFetchRefusesStatusAndContentType` **FAIL** |
| remove body cap | `TestFetchBoundsTheBody` **FAIL** |
| remove the `maxBytes+1` overflow guard | `TestFetchBoundsTheBody` **FAIL** (`MaxInt64` case) |
| report the read-error cause with `%v` | `TestFetchTimeoutInterruptsABodyRead` **FAIL** |
| remove the `Accept` header | `TestFetchReturnsParsedMetadata` **FAIL** |

Timeout semantics are pinned by tests: `Timeout == 0` means `DefaultTimeout` (10s), a
negative value adds no extra deadline and leaves it to the caller's ctx, and a
positive value applies that value. That the deadline covers **the body read too**
is confirmed with a blocking `Body.Read`.

One-off check against a real provider (temporary test, not committed):

```text
Fetch(ctx, &http.Client{}, "https://white-brook-b162.cloudflareaccess.com",
      Policy{Timeout: 15 * time.Second})
→ issuer/ token/ revoke 3개 엔드포인트 수용 (0.68s)
```

## Remaining unverified

- Linux/Flip3 exact-head gate — **NOT VERIFIED**
- Execution verification of real redirect, proxy and TLS failure paths — **NOT VERIFIED** (confirmed only with a fake `Doer`)
- Cache and retry are absent by design (see "What this does not claim" above)
