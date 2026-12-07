---
status: source-only-pilot
date: 2026-11-23
extends: portable-native-oauth-r0.md
---

# Portable native OAuth token lifecycle R0

Package: `internal/auth/oauth` (`lifecycle.go`)

Scope: **pure decisions about tokens the caller already holds.** No network, no keychain,
no filesystem, no clock, no revocation call, no token storage. The caller passes the
token set and the current time and gets an action it must then perform itself.

This closes the deliberate gap left by
[portable-native-oauth-r0](portable-native-oauth-r0.md), which states that "token
exchange or refresh" and Pending consumption belong to the caller. G4 still owns the
adapter, the protected store and the end-to-end proof; this file only removes the
decision ambiguity those pieces would otherwise each invent.

## Decisions

`Plan(tokens, now, policy) (Action, error)`

| condition | result |
| --- | --- |
| access token valid until after `now + Skew` | `UseAccessToken` |
| expired or within `Skew` | `Refresh` if a refresh token exists, otherwise `Reauthorize` |
| no access token + refresh token exists | `Refresh` |
| no access token + no refresh token | `Reauthorize` |
| `TokenType` is non-empty but not Bearer | `Reauthorize` + `ErrTokenSet` |
| `ExpiresAt` is zero | `Refresh` if a refresh token exists, otherwise `Reauthorize` + `ErrTokenSet` (it is not read as indefinite) |
| access/refresh token contains whitespace or non-printable characters | `Reauthorize` + `ErrTokenSet` |

`Skew` exists to prevent the failure of "sending a request just before expiry". A
**negative `Skew` is clamped to 0** — a setting that flips an already-expired token to
"usable" cannot be intentional. The `ExpiresAt == now + Skew` boundary falls to
`Refresh` (the comparison is strict).

`ApplyRefresh(previous, next, now, policy) (Tokens, Rotation, error)`

- A refresh response **without an access token is not adopted**.
- A new access token is not adopted unless it lives until **after** `now + Skew` (a
  value that must be refreshed again as soon as it is stored is not stored).
- **Omitting** the refresh token is treated as "no change" (RFC 6749 §6) and the previous value is kept.
- A returned refresh token that is **the same** as before is **not a rotation** (`RotationNone`).
  Recording it as a rotation would make reuse detection meaningless.
- **scope can only narrow.** A new scope token that was not in the previous grant is
  refused. However, an empty stored scope means **"unknown"**, not "no permissions", so
  the broadening check is skipped to avoid blocking normal refresh from providers that do
  not return scope.
- The scope token itself is validated against the RFC 6749 §3.3 format (reusing the existing `validScopeToken`).
- Before adoption it is run through `Plan` again, blocking combinations that would become unusable immediately after storing.
- A refused refresh **does not change** the stored token set.

`PlanLogout(tokens) Logout`

- If a refresh token exists, `RevokeRefresh=true`, and `ClearStored=true` always.
- With only an access token, no revoke is requested (providers ignore it and it has a short lifetime).

## Handling of secret values

Token values in `Tokens` **allow only printable ASCII (0x21–0x7E)**. This is stricter
than forbidding whitespace, because these values travel verbatim in headers and form
bodies, and non-ASCII is encoded differently by each provider.

`Tokens` does not expose values through `String()`/`GoString()`, and
**`MarshalJSON` returns an error** (a redacted successful response would invite the
misunderstanding that "it was stored"). Tests pin that `fmt`'s `%v`/`%+v`, nested
struct formatting, and direct and nested `json.Marshal` calls all avoid emitting secret
values. Actual storage is still the caller's responsibility (a future per-app protected
backend), and this file does not stand in for storage.

## Remaining G4 boundary (what this document does not claim)

1. RFC 8414 discovery adapter (issuer pinning) — **not implemented**
2. Real token endpoint exchange and refresh calls — **not implemented**
3. Per-app encrypted storage (Mac Keychain / Linux age) — **not implemented**
4. Actual revoke request transmission and failure handling — **not implemented**
5. Pending single-use consumption and login time-window enforcement — caller's
   responsibility, gate **NOT VERIFIED**
6. A provider that does not return `expires_in` is a **terminal state** for this
   client. `Plan` can request `Refresh`, but `ApplyRefresh` does not adopt a response
   without an expiry. The caller must surface this as `Reauthorize` and must not turn it
   into a refresh loop.

## Verification

```text
gofmt -l (these two files) no output
go vet ./internal/auth/oauth/...            PASS
go test -count=1 ./internal/auth/oauth/...  PASS (including 20 lifecycle tests)
go test -race -count=1 ...                  PASS
go build ./...                              PASS
```

These are local macOS (arm64) results; the Linux/Flip3 exact-head gate was not run in this PR.
