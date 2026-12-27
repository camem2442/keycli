---
status: PARTIAL
owner: keycli
date: 2026-11-16
keycli_main: 2897465f7abd9ca205d774c42c26cd95d5b9899a
infra_main: 4e9e103b6c53b653a830ee5f7c17c3a79b7ee4d8
scope: source and PR reconciliation; no operating grant
---

# KeyCLI Current Canonical Document — v0.10 Source and Operational Acceptance Roadmap

**Based on a GitHub query on 2026-11-16.** P0~P2 and M1~M6 in the [previous roadmap](roadmap.md) are historical implementation records. If PR HEADs and main change, every verification and integration judgment must be rechecked. Status is expressed only as COMPLETE / PARTIAL / BLOCKED / DEFERRED / NOT VERIFIED.

## Product goal and current version

Resolve and inject credentials for humans and coding agents by name and target scope, and execute only one effect for remote provider changes after confirming the Goal/Grant/Writer Claim of an independent host. KeyCLI = Secret resolver, injection, scoped transport, effect gateway, journal. workspace-infra = Goal, Claim, Grant, PR/verification authority, host admission, shared CI queue. standard-vm = VM and runner host lifecycle. **Do not build a second Vault/Authority/Scheduler inside KeyCLI.**

| Layer | Evidence | Actual judgment |
|---|---|---|
| Official release/install | [v0.8.0](https://github.com/camem2442/keycli/releases/tag/v0.8.0) (2026-11-08) | COMPLETE, Mac local pin v0.8.0 / Cursor Cloud default pin v0.7.2 |
| KeyCLI development source | [main 2897465f](https://github.com/camem2442/keycli/commit/2897465f7abd9ca205d774c42c26cd95d5b9899a), [integration #69](https://github.com/camem2442/keycli/pull/69) | v0.9/0.10 source merge COMPLETE, v0.10 tag/release/operation NOT VERIFIED |
| Linux post-merge | [Actions #43695782808](https://github.com/camem2442/keycli/actions/runs/43695782808) | both linux and linux-arm64-release jobs succeeded; not Mac Keychain or a real provider |
| Infra main | [4e9e103b](https://github.com/camem2442/workspace-infra/commit/4e9e103b6c53b653a830ee5f7c17c3a79b7ee4d8) | Gateway Authority source and synthetic contention, real operating authority is separate |
| Infra M4.6 | [#466](https://github.com/camem2442/workspace-infra/pull/466) merged | non-executing disposable byte lifecycle source COMPLETE; real operating install NOT VERIFIED |
| Linux admission | [Infra #487](https://github.com/camem2442/workspace-infra/pull/487) merged | bounded Linux R1 source/one-shot proof; continuous trusted profile enrolment NOT VERIFIED |

### Implementation by layer

1. **A — Local auth M1~M6:** env/file/Keychain, age, clipboard, Git helper, MCP metadata-only, Policy/Audit. v0.8 distribution COMPLETE; per-consumer E2E PARTIAL.
2. **B — K09 Delivery:** `internal/delivery`, `internal/identity/githubwif`, `internal/identity/ociwif`, `kc delivery plan/status`, `kc auth probe`. Source COMPLETE, WIF/provider live NOT VERIFIED.
3. **C — K09 Cloudflare:** `internal/delivery/cloudflaredelivery`, inactive-version stage, Free-only preflight. Source COMPLETE, live Worker/env, budget and traffic binding NOT VERIFIED.
4. **D — K10 Rotation:** `internal/rotation`, `kc rotation plan/status/submit/reconcile`, issuer/revoker/provider identity interfaces. Source COMPLETE, real key retire NOT VERIFIED.
5. **E — HostBridge/Gateway:** `internal/hostbridge`, `internal/effectgateway`, `cmd/kc-gateway`, `cmd/kc-gateway-r0`. Signed intent, Writer generation, journal, lost reply and synthetic cross-host tests COMPLETE, operating admission PARTIAL.
6. **F — Dev/Operating:** `.github/workflows/release.yml`, `scripts/verify-dev-release.sh` and M4.6. Dev source/isolated artifact PARTIAL; real release/install/operation BLOCKED.

**Correction:** main already contains the Cloudflare/GitHub/Oracle provider adapter code under `internal/effectgateway/providers`. `-provider live` requires the operational build channel plus `KC_PROVIDER_EFFECTS=enabled` and the protected Authority/Product/Read configuration. Source presence or a green Linux CI is not proof of real tokens, original provider effects or same-UID isolation.

## Q1 — 13 open PRs vs main Git blob comparison

The Blob SHA of each path in `pulls/N/files` was compared against the **531 paths** in the main Git tree. Numbers are in the order **identical / different / path missing from main**. A difference is not evidence of a missing feature, nor does it mean an older branch is safer. Whole-stack equivalence in the past is not claimed here.

| PR | Blob classification | Integration judgment |
|---|---|---|
| [#52](https://github.com/camem2442/keycli/pull/52) K10-03 | 2/0/0 | 2 files exact duplicate → re-query HEAD, then close as duplicate |
| [#59](https://github.com/camem2442/keycli/pull/59) CF Free | 0/3/0 | part of the #64→#69 absorption lineage but main bytes differ; direct merge of the old stack HOLD |
| [#61](https://github.com/camem2442/keycli/pull/61) Integration | 3/12/0 | DO NOT MERGE verification-only, no automatic promotion from current main verification |
| [#62](https://github.com/camem2442/keycli/pull/62) Journal | 0/1/0 | integration lineage, latest main tests differ; separate merge HOLD |
| [#63](https://github.com/camem2442/keycli/pull/63) CF expiry | 1/2/0 | integration lineage, latest main provider content differs; HOLD before semantic comparison |
| [#70](https://github.com/camem2442/keycli/pull/70) Flip3 CI | 0/2/2 | unregistered dedicated runner, conflicts with latest main; do not merge as-is |
| [#71](https://github.com/camem2442/keycli/pull/71) Draft no-queue | 0/1/0 | skip/coalescing is useful, hosted ubuntu-latest path remains; integration candidate HOLD |
| [#46](https://github.com/camem2442/keycli/pull/46) v0.9 docs | 0/1/16 | early plan, duplicates the current canonical document; selectively migrate as a historical record |
| [#45](https://github.com/camem2442/keycli/pull/45) CI guard | 0/1/4 | check duplicate ownership with the infra shared classifier; DEFERRED |
| [#42](https://github.com/camem2442/keycli/pull/42) policy lock | 0/2/0 | decide after requalifying the original infra policy pin/digest; HOLD |
| [#40](https://github.com/camem2442/keycli/pull/40) closeout docs | 0/1/1 | stale HANDOFF and historical documents, Draft HOLD rather than keeping it Ready |
| [#29](https://github.com/camem2442/keycli/pull/29) attestation | 0/5/8 | unintegrated security path, adopt when the trust issuer is verified under a separate Goal |
| [#25](https://github.com/camem2442/keycli/pull/25) Integration | 8/4/0 | DO NOT MERGE verification-only; preserve the differences from the current verify contract |

The original PRs #64/#65/#66/#68 are closed/unmerged, but their change lineage entered main through the #69 integration. This does not mean the individual PRs were merged. Close only exact duplicates after re-querying HEAD and leaving an evidence comment; older PRs with other code differences stay Draft or HOLD until independently reconstructed and verified on the new main.

### PR state changes on the same day (transitions after the audit)

- [#52](https://github.com/camem2442/keycli/pull/52) re-confirmed main blob identity for its 2 files from the original source, left an explanatory comment and is now **CLOSED / NOT MERGED**. The existing branch and historical record are preserved.
- [#40](https://github.com/camem2442/keycli/pull/40) recorded the stale HANDOFF diff and the absence of current-HEAD eligibility verification, then moved to **DRAFT / HOLD**. A past Linux job success is not completion evidence for the current main.
- [#72](https://github.com/camem2442/keycli/pull/72) is the document-only new **DRAFT** PR for this roadmap. The 13 rows above are the audit target **before** #72 was created, and are not deleted from the table in order to preserve #52's history.
- GitHub re-query after the transitions: **13** open PRs (**13** Draft, **0** regular). Later changes do not automatically update this record and require a new audit.

## Q2 — Implementation differences between KeyCLI and workspace-infra, and incomplete gates

| Boundary | Current KeyCLI capability | Infra-owned | Unverified condition |
|---|---|---|---|
| Plan/Policy | profile, alias/Policy, canonical target digest | original Goal Registry/Grant/known effects | independent verification of the original Grant/Plan/HEAD/resource identity on a trusted host; the allowlist itself is not work approval |
| HostBridge | operation whitelist, GatewayBinding, HostAuthorize, host-owned identity | `tooling/keycli_host_admission.py`, `tooling/keycli_gateway_authority.py` | real peer/host Grant/Writer snapshot, rejection of arbitrary callbacks, authority check immediately before the effect |
| Effect Gateway | HMAC session, durable journal, stale Writer, unknown latch, reconcile | `tooling/keycli_guarded_execution.py`, SQLite claim/reservation, settlement | real host receipts for Unix peer, borrowed lock FD, journal/claim race and lost reply |
| Provider | `internal/effectgateway/providers` real call code + build/runtime lock | Goal/Grant/authority and original host custody | separate credential authority, disposable exact target, real GET, issuer/revoker, unknown reconcile |
| Isolation | Mac and Flip3↔Lima synthetic fencing | separate host isolation/OS identity | Lima guest UID isolation PASS, but same-UID sudo/VM disk bypass is possible on Mac. PRODUCT_CREDENTIAL_ISOLATION NOT VERIFIED |
| Profiles | product original Go test, receipt | Linux [#487](https://github.com/camem2442/workspace-infra/pull/487), D1 [#508](https://github.com/camem2442/workspace-infra/pull/508), D2 [#519](https://github.com/camem2442/workspace-infra/pull/519), Mac [#518](https://github.com/camem2442/workspace-infra/pull/518) | independent trusted revision custody D2~D5, native Seatbelt/libproc M0~M3, re-verification against the latest namespace source |
| Install | v0.8 release/pin, v0.10 dev candidates | Infra M4.6 isolated artifact CAS + rollback | signed/pinned original bytes, native owner of the real installed service, operating eligibility unverified |
| Consumers | `kc exec --require --only`, MCP policy/audit, Git helper | Harness Task/PR/merge grant | original 1-turn allowed/denied/missing/audit for each of Cursor/Claude/Codex, token lookup ≠ PR merge authority |

Sources: [Effect Gateway](../contracts/effect-gateway-v1.md) · [HostBridge](../contracts/hostbridge-v1.md) · [Infra Authority](https://github.com/camem2442/workspace-infra/blob/main/docs/contracts/keycli-gateway-authority-v1.md) · [Infra Host Admission](https://github.com/camem2442/workspace-infra/blob/main/docs/contracts/keycli-host-admission-v1.md) · [S4 isolation](../reviews/2026-11-11-s4-gateway-host.md).

## Q3 — G1~G6 parallel tracks and merge dependencies

```text
G1  KEYCLI-ROADMAP-MAIN-RECONCILE-R1 (current docs/PR audit)
├─ G2 KEYCLI-CI-NOQUEUE-R1            latest main CI / no paid fallback
├─ G3 KEYCLI-TRUSTED-ADMISSION-R2
│  ├─ G3-L Linux profile revision custody D0-D5
│  ├─ G3-M Mac Seatbelt/libproc native M0-M3
│  └─ G3-X original Grant/Claim/peer/journal E2E (after L + M)
├─ G4 KEYCLI-V010-DEV-RELEASE-R1      locked, disposable binary rollback
├─ G6-S KEYCLI-AGENT-ADOPTION-R1      synthetic-only agent acceptance
└─ G5 KEYCLI-PROVIDER-PILOT-R1        after G3-X + G4 + separate owner grant
    └─ G6-L actual consumer one-turn + operating release decision
```

**Independent source in parallel:** G2, G3-L, G3-M, G4, G6-S. **Sequential:** G3-X after L/M, G5 after G3-X/G4, real G6 after G5. Separate worktrees are allowed, but the **Flip3 physical single slot**, original Claim/Journal, runtime profile and Mac install pin changes are serialized through the existing Infra resource ownership. Flip3 = bounded portable/source; Linux VM = required isolation and Go regression; Mac = native final acceptance. No automatic paid GitHub-hosted fallback.

| Goal | Minimum PASS condition / HOLD reason |
|---|---|
| G1 | Original/blob audit of the 13 PRs, docs links and current snapshot review; document edits alone cannot create operating authority |
| G2 | single owning verifier based on current main, Draft no-job, latest Ready HEAD, Go original executed on an actually registered runner. Skip/queued/cancelled ≠ PASS |
| G3 | independent trusted profile pin custody, original Grant/Claim/Writer, Mac native process peer/Seatbelt and contention negative tests. Do not declare Mac PASS by reusing Linux R1 |
| G4 | exact source/tag, hash, dev provider lock, disposable prepare/verify/select/status/rollback, v0.8 install unchanged. Fixture ≠ operational activation |
| G5 | exactly one disposable provider, bounded authority/budget, before/after GET, UNKNOWN_EFFECT read-only reconcile, separate issuer/revoker grant |
| G6 | pinned binary per consumer, allow/deny/missing, no child on reject, audit no-values, real single turn and host receipts |

G4's [Host Provision CLI manifest candidate](../contracts/release-workflow-v1.md#host-provision-cli-manifest-candidate)
uses the existing KeyCLI release build to describe the four `kc` executables. Carrying
the manifest through G4 publication and retrieving it from a real release remain
**NOT VERIFIED**.

### Rules prohibiting the next acceptance step

1. This document/PR does not change product code, authority or CI/runtime configuration. A docs static check alone does not invalidate required owning CI/review.
2. Do not force-map #70's dedicated unregistered runner to another repository's `flip3-a14-wi` label. Do not claim paid hosted minutes disappeared merely because of #71's draft skip.
3. KeyCLI reuses infra's Goal/Claim/Authority and does not create its own central approval or distributed Queue.
4. Do not unlock real providers for the G4 dev binary or replace the existing Mac v0.8.0/Cloud v0.7.2 pins.
5. The existing `kc push cloudflare` deploys immediately, and the new inactive-version stage is a different contract. Do not test against an operating Worker.
6. Secret read authority does not imply push/deploy/revoke/PR approve/merge authority. No automatic vault sync, bulk revocation or hidden provider retry.

Completion of this document is limited to **source and plan reconciliation**. Real Keychain/provider effects, remote CI dispatch, tag/release/install and operating authority were not executed.
