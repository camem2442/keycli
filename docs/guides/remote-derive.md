---
status: implemented
owner: delivery
---

# Using a local secret from a remote agent session

A cloud agent session (for example a Claude or Cursor cloud environment) cannot
read the owner's Keychain. Copying the secret into the cloud is the usual
workaround and the usual mistake. The derivation broker is the alternative: the
owner host computes the derived value, and only that value crosses the network.

Contract: [derive-broker-v1](../contracts/derive-broker-v1.md).

## 1. Declare the purpose (owner host, once)

```toml
# ~/.config/kc/config.toml
[derive."example-token-fingerprint"]
key = "EXAMPLE_TOKEN"
material = "example-app/v1\u0000fingerprint"
```

Confirm the secret is resolvable and long enough:

```sh
kc get --no-newline EXAMPLE_TOKEN | wc -c   # 16..4096
```

## 2. Start the broker for one task

```sh
kc serve --purpose example-token-fingerprint --ttl 10m
# kc: serving example-token-fingerprint on 127.0.0.1:53142 (token file /Users/me/.kc/serve.token, ttl 10m0s)
```

The process stops at the TTL, on Ctrl-C, or on SIGTERM, and removes the token
file each time.

## 3. Reach it from the other host

Loopback-only is the default and stays the default. Pick one of:

- **Same machine, another process** — nothing to do, `--url http://127.0.0.1:PORT`.
- **Another machine on the tailnet** — bind loopback and forward with a tunnel
  that owns the certificate (`ssh -L`, `tailscale serve`, or the existing
  portbridge path). Do not expose the broker's plaintext port directly.
- **Explicit TLS listener** — `--listen 0.0.0.0:PORT --tls-cert ... --tls-key ...`
  works, but a terminating proxy is the supported shape.

## 4. Ask for the value

```sh
kc derive --purpose example-token-fingerprint --url http://127.0.0.1:53142
# 8caa1fb7...2cca4b
```

or without `kc` installed remotely:

```sh
curl -sS -X POST http://127.0.0.1:53142/v1/derive \
  -H "Authorization: Bearer $(cat ~/.kc/serve.token)" \
  -H 'Content-Type: application/json' \
  -d '{"purpose":"example-token-fingerprint"}'
```

## 5. What the remote session can and cannot do

| Can | Cannot |
| --- | --- |
| Ask for allowlisted purposes | List secrets, read values, or run commands |
| Retry the same purpose | Choose a different key name or message |
| See the audit entry it produced | See the token, key, or material in a response |

Refusals are final. If the remote session needs a new purpose, the owner adds it
to `config.toml` and restarts `kc serve`; the server never widens itself.

## 6. Cleanup

Nothing to clean up if the TTL expired: the server exits and deletes the token
file. If a run is interrupted by a crash, the leftover token file makes the next
start fail loudly — delete it deliberately after confirming no broker is
running.

## Verification status

- Linux unit tests: `go test -tags=kc_testhooks ./internal/derive/... ./internal/broker/... ./internal/cli/servecmd/...` **PASS**.
- Cross-process smoke (2026-12-10, macOS): isolated `HOME`, `order = ["env","store"]`,
  temporary 32-byte key, real `kc serve` + `kc derive` + `curl`. The derived value matched
  an independent HMAC-SHA256 computation; `401` without a token, `403` for an unlisted
  purpose, `404` for `/v1/get`; token file `0600` and removed on SIGTERM; audit lines
  contained no values.
- Real use from a cloud agent session (different host, tunnel/proxy): **NOT VERIFIED**.
  The owner's Keychain and any production secret were not used.
