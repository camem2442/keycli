---
status: source-only-pilot
date: 2026-11-23
extends: portable-native-oauth-r0.md
---

# Portable native OAuth token exchange R0

Packages:
- `internal/auth/oauth` — `BuildExchange` (request form), `ParseTokenResponse`/`ParseTokenError` (response parser), **pure**
- `internal/auth/oauth/tokenexchange` — form POST and response receipt, network

`Begin` in `portable-native-oauth-r0` opens the browser and handles the callback but
left "The caller owns ... token exchange" to the caller. This file fills in that exchange.
The parser and builder still have no clock, network or store, and the caller passes `now`.

## Request — RFC 6749 §4.1.3

| field | value | reason |
| --- | --- | --- |
| `grant_type` | `authorization_code` | fixed |
| `code` | callback code | refuses empty, whitespace, control characters, over 4096 characters |
| `redirect_uri` | `Pending.RedirectURI` | must **match** `client.RedirectURI` |
| `client_id` | `Client.ID` | public client, so no secret |
| `code_verifier` | `Pending.CodeVerifier` | RFC 7636: 43–128 unreserved characters |
| `resource` | `Pending.Resource` | only when present, matches `Client.Resource` (RFC 8707) |

If `Pending.Issuer` differs from `Provider.Issuer` it is refused. Sending a code
created by `Begin` to a different issuer is the start of reuse and misdelivery.

**`scope` is not sent.** Omitting it from the code exchange is the RFC 6749 shape,
and some providers reject the request if the field is present.

## Response — RFC 6749 §5

| condition | result |
| --- | --- |
| `access_token` missing, empty, whitespace/non-ASCII, over 8192 characters | `ErrTokenResponse` |
| `token_type` present and not `Bearer` (case-insensitive) | `ErrTokenResponse` |
| `token_type` omitted/empty | allowed (this client sends only bearer) |
| `refresh_token` present and whitespace/non-ASCII, over 8192 characters | `ErrTokenResponse` |
| `expires_in` not an integer (string, decimal, exponent), ≤0, over 1 year | `ErrTokenResponse` |
| `expires_in` omitted | allowed, `ExpiresAt` is zero (lifetime unknown) |
| `scope` token violates the RFC 6749 §3.3 format | `ErrTokenResponse` |
| duplicate keys, not JSON, trailing content, over 64KB | `ErrTokenResponse` |
| `error` and `access_token` together | `ErrTokenResponse` (neither can be trusted) |

### Error classification

| code | error | meaning |
| --- | --- | --- |
| `invalid_request` `invalid_client` `invalid_grant` `unauthorized_client` `unsupported_grant_type` `invalid_scope` `access_denied` | `ErrTokenRejected` | retrying the same request is pointless → re-authenticate |
| `server_error` `temporarily_unavailable` | `ErrTokenTransient` | can be retried later (no automatic retry) |
| anything else | `ErrTokenResponse` | unclassifiable |

`error_description` is **not included in the error message.** This avoids creating a
path that leaks server-supplied text into logs or receipts.

The `error` code is not included verbatim either. It is quoted with `%q` and included
only when it is at most 64 characters and matches the scope-token format (printable
ASCII, excluding `"` and `\`); anything else ends as `ErrTokenResponse`. This keeps
CR/LF or an arbitrarily long string from landing in a single log line.

`scope` is **checked on the raw bytes first** (space or 0x21–0x7E, excluding `"` and
`\`). `strings.Fields` also accepts tabs and newlines as separators, so splitting
first would store raw input containing control characters as is.

## Network adapter

| condition | error |
| --- | --- |
| provider/issuer/token endpoint not https, or userinfo/query/fragment, or over 2048 characters | `oauth.ErrExchange` (before attempting the request) |
| form exceeds 16KB | `ErrRequest` |
| doer nil, request fails, response/body nil, read fails, ctx cancelled | `ErrTransport` (cause preserved with `%w`) |
| response `Request.URL` differs from the endpoint | `ErrRedirect` |
| status ≠ 200 | `ErrStatus` (+ classified `ErrTokenRejected`/`ErrTokenTransient`) |
| 200 but Content-Type is not JSON | `ErrContentType` |
| body over 64KB | `ErrTooLarge` |

**A non-200 response never returns credentials.** Even if the body looks like a
success document, it is `ErrStatus`. No credentials are sent (no `Authorization`),
the request body is not put in the error message, and only error codes that pass
validation are quoted from the response.

**Status is determined before size.** Even if a 401 body exceeds the cap, it returns
`ErrStatus` (+ classification) instead of `ErrTooLarge`, because the information the
caller can act on is the status code.

**The form and the endpoint cannot be separated.** `Exchange` takes `Provider`,
`Client`, `Pending` and the code, and calls `BuildExchange` internally. Accepting the
form separately would allow the mistake of sending one issuer's form to another host,
and that mistake is a verifier leak.

## What this does not claim

1. **refresh call** — `ApplyRefresh` only decides after receiving a response. HTTP refresh is not implemented.
2. **retry and backoff** — none. `ErrTokenTransient` is a classification, not a scheduler.
3. **DCR** — client_id is a pre-registered value.
4. **token storage** — `Tokens` refuses `MarshalJSON`, but actual custody is the Keychain/age adapter's job.
5. **revoke transmission** — not implemented (`PlanLogout` only plans).
6. **TLS verification** — the `Doer`'s responsibility (`*http.Client` defaults).

## Verification

```text
gofmt -l (changed files)                     no output
go vet ./internal/auth/oauth/...             PASS
go test -count=1 ./internal/auth/oauth/...   PASS
go test -race -count=1 ...                   PASS
go build ./...                               PASS
```

Mutation testing confirmed the defenses are pinned (each mutation was one line, reverted after running).

| mutation | failing test |
| --- | --- |
| remove endpoint identity check | `TestExchangeRefusesRedirectedResponse` |
| treat non-200 as success | `TestExchangeNeverAcceptsCredentialsFromANon200` |
| remove the 200 Content-Type check | `TestExchangeRequiresJSONOnSuccess` |
| remove body cap | `TestExchangeBoundsTheResponse` |
| remove issuer match check | `TestBuildExchangeRefusesMismatchedState` |
| remove verifier format check | `TestBuildExchangeRefusesMismatchedState` |
| remove the error+access_token ambiguity check | `TestParseTokenResponseRefusesAmbiguousErrorDocument` |
| remove the `expires_in` cap | `TestParseTokenResponseBoundsExpiresIn` |
| remove `safeToken` from access_token | `TestParseTokenResponseRejectsUnusableCredentials` |
| remove `error` code validation | `TestParseTokenErrorSanitisesHostileCodes` |
| remove the raw-byte `scope` check | `TestParseTokenResponseRejectsMalformedScope` |
| remove the issuer https check | `TestBuildExchangeRefusesMismatchedState/insecure_issuer` |
| determine size before status | `TestExchangeKeepsTheStatusWhenAnErrorBodyIsOversized` |

One-off check of the **error path** against a real provider (temporary test, not
committed): sending a fake code to the real Cloudflare token endpoint yielded
`401 invalid_client` → `ErrStatus` + `ErrTokenRejected`, with no credentials. The
call with the current signature is `Exchange(ctx, &http.Client{}, provider, client, pending, "not-a-real-code", time.Now(), Policy{Timeout: 15 * time.Second})`.

```text
tokens_empty=true status_err=true rejected=true transient=false
err=… unexpected status: 401: … invalid_client
```

## Remaining unverified

- **Real successful exchange measurement** — requires a code from a real interactive login. **NOT VERIFIED**
- Linux/Flip3 exact-head gate — **NOT VERIFIED**
- refresh, revoke and storage adapters — not implemented (see "What this does not claim" above)
