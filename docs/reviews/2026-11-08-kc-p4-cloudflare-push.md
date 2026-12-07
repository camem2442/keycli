# P4 — Real-path verification of `kc push cloudflare` (2026-11-08, macOS)

Scope: confirm with a throwaway Worker whether `kc push cloudflare` **actually puts the secret into a real Worker**.
No production Worker rotation is performed.

- Binary: `kc version v0.7.2-44-g0c94333 (0c94333)`
- Account: `b398955bcfe917a4af61d179af967b6a` (Development Infrastructure)
- Worker: `kc-push-pilot-1794120569` (one-shot, deleted after completion)
- Value: **synthetic** (`pilot-cf-<epoch>`)

## Method

1. Issue a **one-shot Editor token** with `cloudflare_agent` (`Workers Scripts Write`, account scope).
2. Deploy a minimal Worker with that token (`workers_dev=false`, no routes).
3. Store the synthetic secret with `kc set`.
4. Run `kc push cloudflare <NAME> --worker <W> --wrangler-config <path>`.
   - Internally passes the value to `wrangler secret put NAME --name W --config path` **via stdin**.
5. Confirm only the name via the Worker's `GET .../secrets`.
6. Delete the Worker → the secret disappears with it. Delete the token. Delete the local secret.

## Results

| Step | Result |
| --- | --- |
| Editor token issued | success, id `94d8558e…` |
| Worker deployed | version `1b372c68-a8a0-48f1-bf9b-878ff7132301` |
| `kc push cloudflare` | **exit 0** |
| Worker secrets | `['kc_push_pilot_secret']` |
| Query after Worker deletion | **404** |
| Editor token deleted | HTTP 200 (performed with the issuing principal) |
| Remaining account tokens | `['dev_cf_worker_read']` 1 item |
| Local cleanup | `kc rm` exit 0, temporary files deleted |

## Operational findings

- **An Editor token cannot delete itself** (`DELETE /tokens/{id}` → 403). Deletion must be
  performed with the issuing principal (`cloudflare_agent`) that holds
  `Account API Tokens Write`.
  Any procedure using one-shot tokens must always name "a principal with delete permission".
- `wrangler secret put` **entails an immediate deploy**. Therefore this verification was performed
  on a one-shot Worker, not a production Worker. This is how the brief's "no production rotation" was honored.

## Limits

- Single Worker, 1 synthetic value. `--worker-env`, the scope equivalent of `--repos`, bulk secrets, and the rollback path are **NOT VERIFIED**.
- Free-plan limits and the budget for repeated runs were not measured.
- `kc push` has no delete surface. Cleanup was done with `wrangler delete` and API calls.

## Status

| Item | Status |
| --- | --- |
| `kc push cloudflare` real PUT (via stdin) | **COMPLETE** |
| Secret revocation by deleting the Worker | **COMPLETE** |
| One-shot token issue/revoke | **COMPLETE** |
| Scope, limits, rollback, multiple secrets | **NOT VERIFIED** |
