---
status: historical
owner: delivery
last_verified_commit: ed68ccd
---

# S5-D — v0.10.0 dev-channel acceptance evidence (2026-11-11)

Baseline: keycli `ed68ccd` (tree `4145ecfd`), workspace-infra `8d3a48e`.
This document is the evidence read by `./dev release-check --channel dev`.

## Gates and execution results

| Gate | Run | Result |
|---|---|---|
| `SOURCE_REGRESSION` | `go test ./...` (Go 1.22.12) | **40 packages ok, 306 tests PASS, 0 failures** |
| `PROTOCOL_FENCING` | S3/S4 two-host scenario | **12 PASS** (60ms barrier, single effect) |
| `UNKNOWN_EFFECT_RECOVERY` | S4-D lost-response, three stages | **3 PASS** (UNKNOWN_EFFECT → restart DUPLICATE → reconcile OBSERVED_APPLIED) |
| `DEV_PROVIDER_BUILD_LOCK` | `go test -run 'Lock\|Operational\|Runtime\|Report'` | **6 PASS** |
| `DEV_PROVIDER_RUNTIME_LOCK` | runtime/env cases in the same suite | **4 PASS** (env alone, inexact value, forged request, locked provider) |

## Provider double lock

```
build:   -X .../effectgateway.channel=operational   (default: dev)
runtime: KC_PROVIDER_EFFECTS=enabled                (default: unset)
```

- `AllowRealProvider` passes only when both conditions hold.
- Dev binary report: `dev-lock-report.json` → `provider_enabled=false`.
- `-provider live` refuses to start while the lock is engaged.
- The lock decision **takes no request data (Grant/Claim/Envelope) as input** →
  a forged Grant/Claim cannot release it.

## Honest limits

- This gate covers the **dev channel**. `PROVIDER_LIVE=NOT_VERIFIED` and
  `PRODUCT_CREDENTIAL_ISOLATION=NOT_VERIFIED` remain as they are.
- `release-check` verifies evidence integrity (sha256 + commit binding + execution
  count). There is no signature, so it **does not prove that forgery is impossible** —
  anyone with write access to the repository can change the evidence and the
  manifest together and still pass. It does not replace branch protection.
- No real provider adapter exists yet. The lock does not guarantee "absent"; it
  structurally guarantees that "even if present, it cannot enter the execution path".

## Related documents

- Channel contract: workspace-infra `docs/contracts/release-channels-v1.md`
- Isolation matrix: workspace-infra `docs/contracts/host-isolation-acceptance-v1.md`
- S4 evidence: `docs/reviews/2026-11-11-s4-gateway-host.md`
