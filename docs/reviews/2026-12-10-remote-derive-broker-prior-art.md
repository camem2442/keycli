---
status: proposal
owner: delivery
---

# Remote derivation broker — prior art (2026-12-10)

Question: **how can another host (a cloud agent session) *use* a secret in the
local store without the secret value travelling?**

Scope: pattern comparison only. Nothing here asserts that we implemented or
verified a broker. Each row records what a product's own documentation states,
which is not proof that it behaves that way on our hosts.

## 1. Sources compared

| Source | Mechanism | Checked fact (2026-12-10) | Signal for us |
| --- | --- | --- | --- |
| Vault Transit (`/transit/hmac/:name`) | Crypto as a service: keys never leave; policy is "one key, one operation" | Separate HMAC endpoint, `hmac` key type, and export only works when the key is marked exportable | A derived-only surface is a real, shipped shape |
| CyberArk Conjur Secretless Broker | Client connects to a broker; the broker holds the credential and talks to the target | Concept documentation | Classic "capability without value" |
| `secretless-ai` local broker | Random bearer token written to a `0600` file; **`/resolve` answers 404 until a policy file exists**, 403 when no rule matches; `--no-resolve` disables value returns; also listens on a `0600` UDS | Runbook | Default-deny, token file, and a value path that can be absent |
| `bb-credential-broker` | `/delegate` (external, JWT) then `/token` (in-cluster, source CIDR restricted); any broker error fails closed | README | Split dangerous lookups from the outer endpoint; network as second control |
| `agent-credential-broker` | Leases fix `agent+system+resource+action+ttl`; adapters stay narrow; "do not add a generic run-arbitrary-command-with-secret-env endpoint" | README security notes | TTL lease plus an explicit ban on a generic exec endpoint |
| MCP Streamable HTTP | Local servers should bind 127.0.0.1, must validate `Origin` (DNS rebinding), should authenticate; stdio is not a sandbox | Spec 2026-07-28 and local-server security guide | `Origin` check and loopback default for any HTTP listener |
| codlet RFC-004 | `HMAC(key, "app/v1/" || domain || 0x00 || secret)`, key versions stored, no fallback key | RFC text | Fixed domain label and no fallback key |

## 2. Where the sources converge

1. **Return the derived result, not the key.** Vault Transit and the secretless
   family reach the same conclusion independently.
2. **Default deny with an explicit allowlist.** No policy means the value path
   does not exist (404), not "disabled by a flag".
3. **Separate operations by risk.** A value read and a derived computation must
   not share one endpoint behind one boolean.
4. **Short lifetime.** Token, lease and TTL are used together, at least two of
   the three.
5. **Audit decisions only.** No values, no keys, no raw inputs in the log.
6. **Never expose a generic exec endpoint.** "Run any command with the secret in
   its environment" is a remote shell, not a broker.

## 3. Counter-evidence and limits

- HMAC is a **chosen-message oracle**. If the caller chooses the message, it can
  obtain the PRF output for any input without learning the key. Vault manages
  that with policy and audit; a single-owner local tool pays a large price for
  the same control. Fixing the message on the server side (a `purpose` name)
  removes the oracle from the surface entirely. None of the sources above
  document that reduction; that part is **inference, not verified**.
- All of the above assume many users or tenants. Copying AppRole, SPIFFE or
  mTLS into a single-user local tool adds cost without adding a boundary.
- `secretless-ai`'s `/grant` (the broker calls downstream on the caller's
  behalf) is out of scope: our downstream targets are not a fixed set.

## 4. Smallest insertion points in the current code (proposal, unimplemented at
review time)

See `docs/contracts/derive-broker-v1.md` for the shipped contract. In short:
`kc serve` (loopback listener, bearer token in a `0600` file, `--purpose`
allowlist, `--ttl`) plus `kc derive` (thin client). Purposes live in the owner's
`config.toml`, so the key name and the material are never caller-controlled.

## 5. Status

- External pattern comparison: **complete** (table above).
- Adoption in our code: see the contract document; real remote use from a cloud
  host is **NOT VERIFIED**.
- Not verified: no Vault or secretless product was installed and exercised; only
  their documentation was read.
