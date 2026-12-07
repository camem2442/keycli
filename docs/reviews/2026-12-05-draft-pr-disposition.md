---
status: accepted
owner: delivery
date: 2026-12-05
scope: open Draft PR disposition; no product code change
keycli_main: 7345460
---

# Draft PR disposition record (2026-12-05)

All **25 open PRs** against `main` `7345460`, every one a Draft, were dispositioned. This document
records the reasons the 20 retained PRs were kept and their resumption conditions.

## Method

- Fetched each PR branch locally and compared its relationship with `origin/main` `7345460` using Git objects only.
  - **Is the PR head an ancestor of `main`**: evidence that it was included via fast-forward or merge commit.
    A squash merge creates a different SHA, so this check alone does not decide merge status.
    (A merge-base being an ancestor of `main` is true for every PR, so it is not a basis for a verdict.)
  - Whether the blob of each path the PR changed is identical to / different from / absent in `main`: **content equivalence** verdict.
    "Identical" is not evidence of merge, and "different" is not evidence of omission.
  - Whether it merges into current `main` without conflict via `git merge-tree`: only looks at rebase difficulty.
- The GitHub API was used only once for the PR list and for 5 closures. The full per-file lookup for all 25 was not repeated.
- **There were 0 exact duplicates.** No PR passed all of the above signals and could be called "already identical to `main`",
  and the 5 below were closed on **design supersession** grounds.

Verification limits: this record rests on the local `verify.sh --suite docs` and Git object comparison.
The remote `isolated-source` check was `SKIPPED` on this PR, and it is not a remote CI PASS or a product behavior verification.

## 5 closures (superseded)

| PR | Reason |
|---|---|
| [#81](https://github.com/camem2442/keycli/pull/81) Apple Passwords bounded import | `main`'s `internal/applecsv` + `kc import` already provide a more complete path. The single-record, Mac-only guarded command was not adopted |
| [#85](https://github.com/camem2442/keycli/pull/85) Apple/1Password boundary document | The [2026-12-05 research](2026-12-05-agent-login-research.md) records the same boundary and decision |
| [#82](https://github.com/camem2442/keycli/pull/82) browser/passkey intent gate | The 2026-12-05 decision is based on `kc login approve` and does not automate passkeys ([contract](../contracts/agent-login-v1.md)) |
| [#84](https://github.com/camem2442/keycli/pull/84) owner Chrome session + 2FA adapter | The same decision is replaced by Chrome CDP `kc login` + `needs_user` hand-off |
| [#87](https://github.com/camem2442/keycli/pull/87) Chrome owner service-worker guard | A guard belonging to #84's abandoned bridge |

The branches were not deleted. If resumption is needed, rebase onto a new `main` and open a new PR.

## 20 retained

| PR | Nature | Current verdict | Resumption condition |
|---|---|---|---|
| [#106](https://github.com/camem2442/keycli/pull/106) D1 Preview runtime release | feature | **HOLD** · 2026-12-05 rebase and tests PASS | workspace-infra #1134 merge + add `cloudflare-d1` resource/operation to `keycli_gateway_authority` |
| [#101](https://github.com/camem2442/keycli/pull/101) MockTimer version binding review | review | HOLD | #1134 convergence |
| [#86](https://github.com/camem2442/keycli/pull/86) MockTimer custody | feature | HOLD | #1134 convergence, separate approval for operational registration |
| [#83](https://github.com/camem2442/keycli/pull/83) owner-only TOTP / no-extra-Mac-user 2FA | feature | HOLD · closure candidate | independent stack from #82/#84/#87 (9 commits). Its purpose overlaps the adopted path (`kc login` fills TOTP directly), so decide on closure at the next audit |
| [#91](https://github.com/camem2442/keycli/pull/91) G4 C1 builder decision document | document | candidate | review then Ready when G4 resumes |
| [#95](https://github.com/camem2442/keycli/pull/95) OAuth nested module | module | candidate | review module boundary and version policy |
| [#90](https://github.com/camem2442/keycli/pull/90) native release smoke | fix | **revive candidate** · no conflicts | run `verify.sh --suite release` after rebase |
| [#89](https://github.com/camem2442/keycli/pull/89) import atomicity | fix | conflict | reconstruct on `import.go` after `--report` |
| [#88](https://github.com/camem2442/keycli/pull/88) default Worker stage | feature | HOLD | align with DEV Gateway authority |
| [#71](https://github.com/camem2442/keycli/pull/71) Draft zero-queue | CI | conflict · HOLD | confirm ownership boundary of the shared classifier |
| [#70](https://github.com/camem2442/keycli/pull/70) Flip3 runner | CI | conflict · HOLD | prohibited without registering a dedicated, currently unregistered runner |
| [#63](https://github.com/camem2442/keycli/pull/63) K10-06 token expiry | feature | conflict · HOLD | reconstruct on latest main, compare provider semantics |
| [#62](https://github.com/camem2442/keycli/pull/62) K10-05 journal fixture | test | conflict · HOLD | same as above |
| [#61](https://github.com/camem2442/keycli/pull/61) K09/K10 integration | verification only | conflict · DO NOT MERGE | not for reuse, historical record |
| [#59](https://github.com/camem2442/keycli/pull/59) CF Free-only gate | feature | conflict · HOLD | compare semantics with the latest provider contract |
| [#46](https://github.com/camem2442/keycli/pull/46) v0.9 plan | document | conflict · historical | migrate only the needed parts to the current canonical documents |
| [#45](https://github.com/camem2442/keycli/pull/45) CI pre-dispatch guard | feature | candidate | verify ownership overlap with the infra shared guard |
| [#42](https://github.com/camem2442/keycli/pull/42) Solo Maintainer policy pin | policy | candidate | decide after re-qualifying the policy lock |
| [#29](https://github.com/camem2442/keycli/pull/29) recipient attestation | security path | conflict · HOLD | separate trust issuer Goal |
| [#25](https://github.com/camem2442/keycli/pull/25) set-verify rehearsal | verification only | conflict · DO NOT MERGE | historical record |

## Rules for the next audit

1. This table is the verdict as of 2026-12-05 and does not automatically reflect later `main` changes.
2. "blob identical" is not a basis for merge. On resumption, always rebase onto a new `main` and
   re-run the tests for the changed scope.
3. When reviving a closed PR, open it with a new branch and new PR. A past CI success is not
   evidence for the current HEAD.
