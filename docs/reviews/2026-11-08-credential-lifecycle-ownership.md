# Ownership of credential expiry, rotation and cleanup (2026-11-08)

keycli **neither auto-renews nor performs global sweeps.** The owner of expiry, rotation and revocation is the human.
This document pins that ownership and the boundaries the code enforces.

## 1. Principles

1. **No auto-renewal** — expired secrets are not silently renewed. Failures surface as failures.
2. **No global sweep** — it does not walk the whole store and delete old values.
3. **Expiry is metadata** — `expires` in `kc ls` is a display only, not enforcement. Enforcement is done by the expiry of the platform token.
4. **Overwrite is explicit** — bundle import does not silently replace existing values.

## 2. Credential tiers and expected lifetime

| Tier | Example | Expected lifetime | Rotation owner | Detection |
| --- | --- | --- | --- | --- |
| Platform short-lived token | `dev_cf_worker_read` (24h) | ≤ 24h | Owner | `kc ls` `expires`, API `expires_on` |
| Issuing token | `cloudflare_agent` | Human-managed | Owner | `kc ls` metadata |
| Service token | `dev_study_service_token` | Bound to generation | Owner (per group) | Hash comparison |
| External provider key | `sogang-pw`, `clerk_secret_key` | Provider policy | Owner | None |
| Derived hash | `dev_api_token_sha256` | Same generation as source | Together with source | Hash MATCH |

## 3. What the code enforces (as of 2026-11-08)

- **Rejects import overwrite** — a bundle containing an existing name fails without `--force`.
  ```
  Error: refusing to overwrite 1 existing secret(s): kc_p4_existing (re-run with --force)
  ```
- **No-expiry warning** — on successful import it writes `imported N secret(s) with no expiry — record rotation ownership` to stderr.
- **Guarded import** does not overwrite, using `SetIfAbsent` as before.

Not enforced: blocking use after expiry, automatic deletion, rotation notifications.

## 4. One-shot token cleanup procedure

Pins as a procedure the facts confirmed in P4-1.

1. Create the one-shot token with the issuing principal (`Account API Tokens Write`).
2. After use, delete it **with the issuing principal**. A one-shot token deleting itself is **403**.
3. Check the remaining token list: `GET /accounts/{id}/tokens`.
4. If a local copy (file/env) exists, delete it.

## 5. Reissue example (24h read token)

`dev_cf_worker_read` is reissued every 24 hours. Procedure: issue → replace via `kc set` → confirm 5 Worker GETs return 200 →
**delete the previous token**. The 2026-11-08 run replaced in this order and confirmed that 1 account token remained.

## 6. Status

| Item | Status |
| --- | --- |
| Import overwrite rejection + expiry warning | **COMPLETE** (3 unit tests) |
| One-shot token revocation procedure documented | **COMPLETE** |
| Blocking use after expiry, automatic deletion, rotation notifications | **Non-goal** (v0.8 non-goals) |
