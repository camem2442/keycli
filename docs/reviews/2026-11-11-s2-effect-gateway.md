---
status: historical
owner: delivery
last_verified_commit: c713384
---

# S2 — Single Effect Gateway implementation and verification (2026-11-11)

## Baseline

| Item | Value |
|---|---|
| keycli baseline HEAD | `c713384` (tree `658875c4`) |
| workspace-infra | `606e3ed` |
| Design basis | `effect-fencing-decision-v1.md` |
| Lima VM | `kc-isolation-20261111` — **kept Stopped** (not started) |

## Reuse matrix

| Requirement | Existing implementation | Newly written |
|---|---|---|
| durable intent / duplicate prevention / target latch | `journal.Store.Dispatch` | none (call only) |
| `UNKNOWN_EFFECT` latch / reconcile only | `journal` | none |
| admission immediately before effect | `hostbridge.Bridge.Authorize` | none |
| claim generation/session/lease | `SqliteClaimStore` (Python) | `ClaimAuthority` interface (adapter owned by the host) |
| request authentication | none | **new**: per-session HMAC key + canonical payload |
| execution serialization | journal `flock` | none (call only) |
| single provider call path | none | **new**: `Provider` interface + `Submit` |

Added only 3 new files plus 2 verification functions (6 lines) to the journal.

## Minimal diff

| File | Change |
|---|---|
| `internal/effectgateway/contract.go` | new |
| `internal/effectgateway/gateway.go` | new |
| `internal/effectgateway/gateway_test.go` | new (14 tests) |
| `internal/delivery/journal/journal.go` | export `ValidOperationID`, `ValidDigest` (+6 lines) |
| `docs/contracts/effect-gateway-v1.md` | new |

## State transition table

| Input/event | journal | receipt |
|---|---|---|
| One normal request | `ACKNOWLEDGED` | `APPLIED` (1 call) |
| Resend of the same mutation | no change | `DUPLICATE` (0 calls) |
| Forged signature / session swap | no record | `ErrUnauthenticated` |
| stale generation | no record | `ErrStaleGeneration` |
| lease expired / not ACTIVE | no record | `ErrClaimLeaseExpired` / `ErrClaimNotActive` |
| owner mismatch | no record | `ErrOwnerMismatch` |
| admission rejected | no record | `ErrAdmissionRejected` |
| effect boundary recheck failure | `OBSERVED_NO_EFFECT` | `NO_EFFECT` (0 calls) |
| provider response lost | `UNKNOWN_EFFECT` | `UNKNOWN_EFFECT` (1 call) |
| authority lookup failure | **no record** | `ErrAuthorityUnavail` |

## Synthetic provider ledger

| Test | provider calls | Note |
|---|---|---|
| normal | 1 | `ACKNOWLEDGED` |
| duplicate | 1 (cumulative) | 2nd request 0 |
| 8 concurrent | **1** | applied=1, the rest duplicate/busy |
| retry after crash | 0 | already recorded in the journal |
| response lost | 1 | still 1 after retry |
| effect boundary recheck | 0 | claim change detected |
| authority failure | 0 | journal not recorded |

## Test environment and results

| Item | Result |
|---|---|
| `go test ./internal/effectgateway/` (Go 1.22.12) | **14 PASS** |
| keycli full `go test -tags=kc_testhooks ./...` | **40/40 packages ok** |
| `go vet` (effectgateway, journal) | ok |
| `verify.sh --suite docs` / `policy` | ok / ok |
| infra `verify.py --suite keycli-* --suite authority` (CPython 3.12) | **204 PASS** |
| CLV planning-docs | existing HOLD retained (unrelated to this change) |

## Verdict

```
EFFECT_GATEWAY_FUNCTIONAL   PASS
SINGLE_PROCESS_SERIALIZATION PASS  (journal flock, non-blocking → ErrGatewayBusy)
STALE_WRITER_REJECTION      PASS  (checked twice: admission + effect boundary)
UNKNOWN_EFFECT_RECOVERY     PASS  (latch retained, no automatic finalization or retry)
CROSS_HOST_EFFECT_FENCING   NOT_VERIFIED  (single process, single journal root)
CREDENTIAL_ISOLATION        NOT_VERIFIED  (Mac single UID; VM results do not apply to this process)
```

## Remaining TOCTOU

| Window | Current | What remains |
|---|---|---|
| admit → effect | effect boundary recheck | the tiny gap between the claim lookup and the provider call |
| end of `fenced()` → effect | unused (long transaction rejected) | same as above |
| response lost after effect | `UNKNOWN_EFFECT` | provider truth only via reconcile |
| other hosts | none | S3 required |

## Interfaces needed for S3 (implementation not started)

1. **writer↔gateway transport**: private network (Tailscale) + mutual authentication. The current `Envelope` is transport-independent, so it can be carried as-is.
2. **session key distribution**: issued by the host at claim time. Only a `KeyRing` implementation needs to be added.
3. **claim adapter**: a `ClaimAuthority` implementation that reads `SqliteClaimStore` (calls the existing Python store).
4. **2-host contention scenario**: Mac/Flip3 each submit an `Envelope` for the same `TargetDigest` → only one `APPLIED`.
5. **stale writer resumption test**: resend the envelope of a previous generation after takeover → `ErrStaleGeneration`.

`CROSS_HOST_EFFECT_FENCING` is declared only when 4 and 5 above actually pass.
