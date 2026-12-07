---
status: historical
owner: delivery
last_verified_commit: bf7a8b3ea50844b5312d1abfddf10ad982a16af7
---

# S0 — Baseline Freeze receipt (2026-11-11)

## Frozen baseline

| Repository | Branch | HEAD | Tree |
|---|---|---|---|
| keycli (product source) | `landing/keycli-v010-source-history-20261110` | `18d4cf1` | `de942184` |
| keycli (host bridge/OCI) | `opencode/kc-hostbridge-20261110` | **`bf7a8b3`** | `7caa1bcb` |
| workspace-infra | `opencode/keycli-delivery-receipt-20261110` | **`abe6f62`** | `709f35a1` |
| `origin/main` (keycli) | — | `4c972d98` | `6568e233` |
| landing payload | — | `80bdd82b` | `ee735340` |

Confirmed that the prior baseline `7f19eb8` is an ancestor of `bf7a8b3` (`git merge-base --is-ancestor`).

## Worktree / WIP

| Path | State | Action |
|---|---|---|
| keycli shared checkout | `0e45e9c` (`docs/policy-lifecycle-closeout`), dirty 0 | **Not touched** |
| workspace-infra shared checkout | `99657d1`, 11 existing WIP items | **Not touched** |
| keycli `v010-landing` / `v010-hostbridge` | clean | For work |
| workspace-infra `keycli-delivery-receipt-20261110` | clean | For work |

## Map of existing implementation

| Layer | Location | Role |
|---|---|---|
| Claim / generation / lease | `workspace-infra/tooling/goal_execution_store.py` (`SqliteClaimStore`, `admit_mutation`, `fenced`) | claim fencing (atomic takeover, STALE_GENERATION, SESSION_MISMATCH, DUPLICATE, lease) |
| Grant / budget | `tooling/goal_authority_core.py` (`resolve_authority`, `consume_budget`) | authorize/budget (including the nullable-budget fix) |
| Host admission | `tooling/keycli_host_admission.py` | one decision immediately before an effect (HOST-01~30) |
| Receipt projection | `tooling/keycli_delivery_receipt.py` | read-only, non-authoritative |
| Policy receipt | `tooling/keycli_policy_receipt.py` | P5 policy projection (existing, unmodified) |
| Journal | `keycli/internal/delivery/journal` | local flock, durable intent, `UNKNOWN_EFFECT` latch |
| Host bridge | `keycli/internal/hostbridge` | callback gating (in-process) |
| OCI WIF | `keycli/internal/identity/ociwif` | source-only |
| Isolation canary | `keycli/scripts/isolation-canary.sh` | dry-run by default, `--execute` requires a peer UID |

**There is no effect fencing implementation** → the internal workspace-infra decision `docs/contracts/effect-fencing-decision-v1.md` (not available in this public checkout; historical reference, not newly verified).

## Regression results (measured on this HEAD)

| Check | Command | Result |
|---|---|---|
| keycli full Go | `go test -tags=kc_testhooks ./...` (Go 1.22.12) | **39/39 packages ok, 0 failures** |
| keycli docs / policy | `verify.sh --suite docs` / `policy` | ok / ok |
| infra KeyCLI suites | `verify.py --suite keycli-delivery-receipt --suite keycli-host-admission` | **82 PASS** |
| infra authority | `verify.py --suite authority` (CPython 3.12) | **122 PASS** |
| Total (infra) | the 3 suites above | **204 PASS, 0 failures** |

Used the documented **CPython 3.12**, not the `python3` default (3.10.8). On 3.10,
`test_goal_managed_delivery` fails because `-P` is unsupported, which is not a source problem.

## Remaining HOLD (not owned by this work)

| Item | State | Owner |
|---|---|---|
| `planning-docs`: `clv-44-phase3-parallel-plan-2026-11-04.md` link | file does not exist in any ref → HOLD | CLV planning writer |

## Gate

```
BASELINE_PASS = PASS
S1 (cross-UID) = BLOCKED (no permission to execute as a peer UID)
```

S0 evidence is owned by this document, [2026-11-11-evidence-closure.md](2026-11-11-evidence-closure.md),
and [2026-11-11-cross-uid-alternatives.md](2026-11-11-cross-uid-alternatives.md).
