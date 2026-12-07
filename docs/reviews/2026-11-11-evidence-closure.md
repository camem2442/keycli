---
status: historical
owner: delivery
---

# Independent evidence acceptance and closure (2026-11-11, H0–H5)

Independently verified the existing WI-KC/host bridge/OCI implementation **without rewriting it**.
Baseline: keycli `7f19eb8` (tree `6c456bb6`), workspace-infra `b99824a` (tree `da5cbf33`).

## H0 — Evidence re-check

| Target | Result |
|---|---|
| Python (WI-KC-01 22 + WI-KC-02 48 + budget 12) | **82 PASS** (`verify.py --suite keycli-*`) |
| Go hostbridge | **20 PASS** |
| Go OCI WIF | **16 PASS** |
| H20/H21/H22 real journal | same results reproduced (1/8 success, 0 redispatch after restart, 0 retries on lost responses) |
| nullable budget | baseline reproduced → 12 cases PASS |
| independence of the two receipt modules | 0 mutual imports (policy projection vs delivery projection) |

Parts whose source did not change were not re-run as a full suite; only the changed modules were re-executed.

## H1 — Preserving nullable budget semantics

All 12 cases passed, and **a null budget behaves exactly the same as omitting it**
(`remaining_budget=None`, `budget_effect=RESERVE`). scope/effect/stage/expiry are still blocked,
so the approval scope does not widen.

## H2 — Classifying baseline red

| Failure | Classification | Evidence | Action |
|---|---|---|---|
| `test_goal_managed_delivery` 6 items | **environment (interpreter)** | The test spawns `python -P` (3.11+), but the local default is pyenv **3.10.8** → `Unknown option: -P`, exit 2. On the documented runtime **CPython 3.12**, **36/36 PASS**, `authority`+`goal-preflight` **138 PASS** | No code change, only the runtime was switched |
| `planning-docs` 1 item | **pre-existing broken link** | `clv-35-…closeout` links `clv-44-phase3-parallel-plan-2026-11-04.md`, but this file **has never existed in any ref** | Owned by the CLV planning writer → **HOLD** (not modified) |
| `internal/cursor` 1 item | **environment + test defect** | A guard triggered while a real Cursor was running. A test that depends on host state | **Minimal fix**: added the `observeCursor` seam (production behavior unchanged), the test injects the observation → deterministic pass |

Lesson: rather than lumping things together as "baseline red", it was separated into (a) interpreter,
(b) broken link, and (c) host-state-dependent test. None of them automatically passes a required release gate.

## H3 — Crash and duplication

Accepts the existing measurements as-is. No additional tests were needed.
H23 only proves **the local journal root consistency check**, and is not promoted
to cross-host fencing.

## H4 — Permission boundary and isolation

| Gate | Verdict | Evidence |
|---|---|---|
| `SAME_UID_APPLICATION_GUARD` | **PASS (application)** | HOST-11/12/16/28/30: forged decisions are rejected before the effect, same-uid mutations are blocked, token redaction |
| `CROSS_UID_SECRET_ISOLATION` | **NOT_VERIFIED** | `sudo -n` unavailable (password required) → cannot execute as a peer UID. Account creation is out of privilege |
| `CROSS_HOST_WRITER` | **PARTIAL** | Only up to root digest pinning + two independent roots (H23) |
| `TRUSTED_HOST` | **SOURCE_PARTIAL** | Real host process isolation not proven |

Prerequisite: `scripts/isolation-canary.sh` (dry-run by default, `--execute` requires passwordless sudo,
uses only a synthetic canary, does not use the real Keychain or provider tokens). Current execution result:

```
status=NOT_VERIFIED reason=no-passwordless-sudo-for-peer
```

## H5 — Documentation

| Document | Update |
|---|---|
| `docs/contracts/hostbridge-v1.md` (keycli) | isolation matrix reference, cursor seam see below |
| `docs/contracts/host-isolation-acceptance-v1.md` (infra) | 3-layer evidence matrix and closure procedure |
| `docs/contracts/keycli-host-admission-v1.md` (infra) | cross-host limits, nullable-budget 12 cases |
| `docs/reviews/2026-11-10-wi-kc-02-host-admission.md` | H0–H4 closure record |

## Final

```
PYTHON_TESTS              82 PASS (keycli suites) / 138 PASS (authority+preflight, py3.12)
GO_TESTS                  20 PASS
OCI_TESTS                 16 PASS
AUTHORITY_REGRESSION      PASS (12-case nullable budget, semantics unchanged)
BASELINE_RED              managed_delivery=env(py3.10), planning-docs=broken link(other writer, HOLD),
                          cursor=env(tests now deterministic via seam)
JOURNAL_CRASH_RECOVERY    PASS (H20/H21/H22 on the real journal)
SAME_UID_APPLICATION_GUARD PASS (application level)
CROSS_UID_SECRET_ISOLATION NOT_VERIFIED (no peer-UID privilege)
CROSS_HOST_WRITER         PARTIAL (local root pinning only)
TRUSTED_HOST              SOURCE_PARTIAL
```
