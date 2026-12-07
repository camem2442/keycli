---
status: historical
owner: keycli-delivery
---

# Cloudflare Free-only pilot prescreen (2026-11-10)

## Verdict

```
CF_READONLY_AUDIT = NOT_VERIFIED   (no approved host binding or credentials → 0 GETs)
CF_FREE_PROOF     = HOLD
CF_WRITER_AUTHORITY = HOLD
CF_BOOTSTRAP      = NOT_AUTHORIZED
CF_STAGE          = NOT_AUTHORIZED
CF_CLEANUP        = NOT_AUTHORIZED
```

## Why even the read-only lookups were not performed

This work has **no approved host binding or credential path that can access a Cloudflare account.**
The invariant of not reading real entries in `~/.kc`, the Keychain, `KC_KEY` or operational tokens
applies as-is. Therefore the "pre-checks" below were **not performed**, and past observations
(Workers 6, Billing 403, entitlements empty) are not reused as current values.

## What was confirmed at the code level (no provider contact)

| Item | Basis | Result |
|---|---|---|
| Does not use `wrangler secret put` | `internal/target/cloudflare/version_stage.go` only uses the `wrangler versions secret put` path | confirmed |
| Check for no change to active deployment/traffic weight | `version_observe.go` `validWeights`, comparison of deployment ID and version sets | confirmed |
| Verify Version tag via an independent API, not Wrangler output | #55 `TestVersionTagNeedsIndependentWorkerVersionAPIProof` | confirmed |
| Free-only signed gate | `delivery/freegate/gate.go` ed25519 + pinned account ID + real inventory match | confirmed |
| Block without a provider read when Free evidence is missing | `TestMissingOrForgedFreeEvidenceBlocksWithoutProviderRead` | confirmed |
| No automatic retry on uncertain responses | `TestVersionStageUnknownEffectAndRedaction`, journal `UNKNOWN_EFFECT` | confirmed |

That is, **the code path is fail-closed**, but the Free plan, permissions and inventory of the actual
account were not proven.

## Pre-checks required before execution (only on an approved host)

| # | Check | Pass criterion | Current |
|---|---|---|---|
| 1 | Account ownership | account ID matches the designated Development Infrastructure account | not confirmed |
| 2 | Full Worker list | the list at query time exactly matches the signed evidence | not confirmed |
| 3 | Free plan evidence | per-account entitlement or dashboard-signed evidence | not confirmed |
| 4 | Paid add-ons | 0 paid bindings such as Workers Paid/D1/R2/KV/DO | not confirmed |
| 5 | Writer ownership | no concurrent Writer on the same target (claim generation) | not confirmed |
| 6 | Permission scope | minimal permissions (1 non-production Worker, 1 secret) | not confirmed |

`default_usage_model=standard` or an empty entitlement is **not proof of Free.**

## Disposable Worker design (applied upon approval)

| Constraint | Value |
|---|---|
| New Worker | 1, must not overwrite an existing Worker |
| routes / custom domain / cron | 0 |
| D1 / R2 / KV / DO bindings | 0 |
| production traffic | 0 |
| bootstrap operation | 1 time |
| inactive secret version | 1 (`wrangler versions secret put`) |
| observation | before/after read-only, compare active deployment ID + traffic weights |
| cleanup | delete exactly 1 Worker after separate approval |

Version URLs may cause side effects on connected resources, so they are not called except on the
non-production Worker.

## Free-only Gate items and current state

| Item | Requirement | Current |
|---|---|---|
| `owner_attestation_fresh` | within the signed evidence validity period | not confirmed |
| `account_id_exact` | pinned account ID matches | not confirmed |
| `worker_inventory_exact` | queried list == signed list | not confirmed |
| `plan_scope_exact` | Free scope exact | not confirmed |
| `free_entitlement_evidence` | per-account evidence present | not confirmed |
| `no_paid_bindings` | 0 paid bindings | not confirmed |
| `cleanup_authority` | cleanup authority separately approved | not confirmed |

Signature verification only confirms provenance and content match; it does not guarantee provider
billing outcomes. Even if all read-only checks pass, `authoritative=false` and
`authorizes_execution=false` are kept.

## Next approval targets

1. Host binding for Cloudflare read-only queries (pinned account ID, minimal-permission token)
2. Decide how to obtain Free plan evidence (dashboard-signed evidence vs entitlement API)
3. Only after 1–6 above pass, a single `CF_PILOT_BOOTSTRAP` approval
