---
status: source-only-pilot
date: 2026-11-23
extends: portable-native-oauth-r0.md
---

# Portable native OAuth discovery parsing R0

Package: `internal/auth/oauth` (`discovery.go`)

Scope: **pure functions that parse and validate RFC 8414 metadata.** They do not
include network requests, caching, retries or DCR. The caller builds the URL with
`DiscoveryURL`, fetches it over HTTPS, and passes the body to
`ParseDiscovery`. The purpose of this split is to test, without a network, the
trust decision **"is this document really about the issuer I pinned?"**

`portable-native-oauth-r0` only states that "provider endpoints are trusted
caller-supplied metadata and must be obtained through an issuer-pinned RFC 8414
discovery adapter" and leaves the implementation open. This file fills in that
front end.

## DiscoveryURL — RFC 8414 §3.1

| issuer | result |
| --- | --- |
| `https://h` | `https://h/.well-known/oauth-authorization-server` |
| `https://h/` | `https://h/.well-known/oauth-authorization-server` |
| `https://h/tenant` | `https://h/.well-known/oauth-authorization-server/tenant` |
| `https://h/tenant/` | `https://h/.well-known/oauth-authorization-server/tenant` |

For issuers with a path, the path is appended **after** the well-known segment
(prefixing it is the rule of a different specification).
A percent-encoded path is encoded **only once**, and encoded delimiters are
preserved.

- `/a%20b` → `…/a%20b` (it does not become `%2520`)
- `/a%2Fb` → `…/a%2Fb` (a single segment. Using only the decoded `Path` would split it into `/a/b`)

The implementation fills **both** `Path` (decoded) and `RawPath` (escaped) so that
`URL.String()` encodes only once without losing the delimiter information.

**Endpoint length is limited to 2048 characters** (the same upper bound `Begin` applies to the same URL).

## ParseDiscovery — refusal rules

| condition | error |
| --- | --- |
| `issuer` differs **character by character** from the pinned value (including trailing slash, case, host and scheme) | `ErrDiscoveryIssuer` |
| the pinned issuer itself is not https, or contains userinfo, query or fragment | `ErrDiscoveryIssuer` |
| `authorization_endpoint`/`token_endpoint` present but not https, or with userinfo, query, fragment, port 0, or over 2048 characters | `ErrDiscoveryEndpoint` |
| the two endpoints are the same URL | `ErrDiscoveryEndpoint` (**policy**, not an RFC 8414 requirement) |
| `response_types_supported` has no `code` (including when the field is omitted) | `ErrDiscoveryEndpoint` |
| `code_challenge_methods_supported` has no `S256` (including omission) | `ErrDiscoveryPKCE` |
| `token_endpoint_auth_methods_supported` is present and has no `none` | `ErrDiscoveryClientAuth` |
| `revocation_endpoint` is present but not https | `ErrDiscoveryEndpoint` |
| a required member (`issuer`, `authorization_endpoint`, `token_endpoint`) is missing or has the wrong type | `ErrDiscoveryDocument` |
| duplicate keys, not JSON, **truncated JSON**, trailing content, over 64KB, scope-token format violation | `ErrDiscoveryDocument` |

**Member names must match exactly.** `encoding/json` struct matching ignores case
and some Unicode folds, so if both `token_endpoint` and `Token_Endpoint` are present,
the later value wins. This parser therefore decodes the top level as
`map[string]json.RawMessage` and reads **only members with the exact name**. A
member with the wrong spelling is treated as a "missing member".

**The issuer is not normalized.** What RFC 8414 §3.3 requires is an exact match,
and treating `https://issuer` and `https://issuer/` as the same creates an
impersonation opening at that moment.

**PKCE is required.** If `code_challenge_methods_supported` is empty it means "not
advertised", which is unusable for this public-client core, so it is refused.

**Duplicate keys are refused directly.** `encoding/json` silently adopts the last
value, so to block a form that puts a legitimate `issuer` and a malicious
`token_endpoint` in the same document, the parser walks the document token by token.

**Extension members are ignored.** RFC 8414 is an extension registry, and refusing
future members would make us fragile to provider updates. The document **must not
contain duplicate keys anywhere** regardless (including inside extension objects).
The values are ignored, but a document that repeats the same name twice has no
single interpretation, so it is refused fail-closed.

**Refusing two identical endpoint URLs and requiring S256/`none` are policy.** They
are not items required by RFC 8414; they were added because the flow this client
actually uses (public client + authorization code + PKCE) needs them. When attaching
a different provider, these three lines must be reviewed first.

## Remaining boundary (what this file does not claim)

1. Real HTTPS requests, retries, timeouts — **not implemented** (caller/adapter)
2. Metadata caching and expiry policy — **not implemented**
3. DCR (dynamic client registration) — **not implemented**; AI Usage v2 uses the clientID registered in the Cloudflare console
4. `jwks_uri` and key rotation — **not implemented**; Access JWT verification is the job of the origin (a separate service)
5. Execution verification against real provider documentation — **NOT VERIFIED** (below)

## Verification

```text
gofmt -l (changed files)                    no output
go vet ./internal/auth/oauth/...            PASS
go test -count=1 ./internal/auth/oauth/...  PASS
go test -race -count=1 ...                  PASS
go build ./...                              PASS
```

These are local macOS (arm64) results. The Linux/Flip3 exact-head gate and an
**execution that fetches and parses real Cloudflare Access metadata** were not run
in this PR (`NOT VERIFIED`).
