---
status: implemented
owner: delivery
---

# Derivation broker (v1)

`kc serve` exposes a small loopback HTTP surface. A caller asks for a **purpose**
and receives the derived hex value; the secret itself never leaves the host and
the caller cannot choose the key name or the hashed message.

Source and Linux unit tests are **COMPLETE** for the scope below. Real use from
another host (a cloud agent session, another machine on the tailnet) is
**NOT VERIFIED**.

## Why not `get`

`kc get` over a network would be a secret exfiltration endpoint. The broker
answers exactly one question — "what is `HMAC-SHA256(key, material)` for purpose
P?" — and has no value-returning route at all. Unknown paths, including
`/v1/get`, return `404` rather than a disabled-endpoint error.

Because the material comes from the owner's config, the broker is **not** a
chosen-message HMAC oracle. The caller selects a purpose name, nothing else.

## Configuration (owner side)

```toml
# ~/.config/kc/config.toml
[derive."mocktimer-account-erasure-key-pin"]
key = "ACCOUNT_ERASURE_HMAC_KEY"                                     # kc secret name
material = "mocktimer-account-erasure/v1\u0000config\u0000key-pin"   # fixed bytes
```

Rules:

- `key` must be a `kc`-resolvable name; the value never enters a response.
- `material` is fixed bytes, 1–512 bytes. TOML `\u0000` escapes are allowed.
- Purpose names are matched case-insensitively after trimming; there is **no**
  fuzzy, alias, or prefix fallback. An unknown purpose is refused.
- Keys shorter than 16 bytes or longer than 4096 bytes are refused at request
  time (`409 key_rejected`), never silently accepted.

## Serving

```sh
kc serve --purpose mocktimer-account-erasure-key-pin --ttl 15m
```

| Flag | Default | Behaviour |
| --- | --- | --- |
| `--purpose` | none (required) | Repeatable allowlist, max 16. Every name must exist in config or the server refuses to start. |
| `--ttl` | `15m` | Server lifetime; must be `>0` and `<=1h`. |
| `--listen` | `127.0.0.1:0` | Loopback by default. A non-loopback address requires both `--tls-cert` and `--tls-key`. |
| `--token-file` | `~/.kc/serve.token` | Bearer token, created `0600` with `O_EXCL`. |

The token is generated per run (32 random bytes, base64url), is **never printed**,
and the file is removed when the server exits (TTL, signal, or error). A leftover
token file makes startup fail instead of reusing the previous token.

Startup prints one line to stderr: listening address, purposes, token file path,
TTL.

## Request

```
POST /v1/derive
Authorization: Bearer <token>
Content-Type: application/json

{"purpose":"mocktimer-account-erasure-key-pin"}
```

Success: `200 {"purpose":"...","hex":"<64 lowercase hex>"}` with
`Cache-Control: no-store`.

Also available: `GET /healthz` → `{"ok":true}`, `GET /v1/purposes` → exposed
names only. Both require the token.

## Refusals

| Status | Code | Meaning |
| --- | --- | --- |
| 401 | `unauthorized` | Missing or wrong bearer token (constant-time compare). |
| 403 | `origin` | Request carried a non-loopback `Origin` (DNS-rebinding guard). |
| 403 | `not_allowed` | Purpose was not passed as `--purpose`. |
| 400 | `bad_request` | Malformed JSON, unknown fields, empty purpose, body over 2 KiB. |
| 409 | `key_rejected` | Resolved key is outside the 16–4096 byte window. |
| 404 | `unavailable` | The key could not be resolved (not found / policy denied). |
| 404 | `not_found` | No such route — including every value-read path. |

Every refusal is final: there is no fallback to another purpose, another backend,
or an unauthenticated path.

## Client

```sh
kc derive --purpose mocktimer-account-erasure-key-pin --url http://127.0.0.1:8787
```

`--url` is never inferred; `KC_SERVE_URL` is the only alternative. The token file
must be `0600` or the client refuses (`exit 5`). Exit codes follow
`docs/contracts/cli.md`: `5 denied`, `2 not found`, `3 blocked`, `64 usage`.

## Audit

Each request appends one line to the normal audit log: `command=serve.derive`,
`name=<purpose>`, `outcome=ok|denied|notfound|error`, `reason` (`origin`,
`not_allowed`, `key_too_short`, `resolve_failed`, ...), `agent=kc-serve`.
Values, tokens, key names and material never appear.

## What this does not do

- It is **not** a remote vault: no listing of secrets, no value read, no exec.
- It does not protect against another process running as the same user on the
  owner host. The token file and the loopback bind are the boundary; a same-UID
  process can read the token.
- It does not rotate or version keys. If the stored key changes, the derived
  value changes; consumers must re-record it.
- Exposing it beyond loopback is the operator's decision and needs TLS plus a
  proxy; in-process TLS is supported but not the recommended shape.
