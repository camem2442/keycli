---
status: current
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# Handoff to the next executor (2026-11-10)

## 30-second restore

- Baseline `origin/main = 4c972d98` (tree `6568e233`). Latest release and install pin are **v0.8.0**.
- Candidate source: `landing/keycli-v010-source-20261110` @ `7bbc01d5` (Tree `ee735340`, 278 paths).
  Linear replay of the same Tree: `landing/keycli-v010-source-history-20261110` @ `80bdd82b` (22 commits).
- Evidence documents: `docs/reviews/2026-11-10-v010-source-landing/` (full map in the README).
- State: `MAIN_LANDING = CANDIDATE_READY`, `MERGE_HOLD`, `RELEASE = BLOCKED`.

## What is done

1. Confirmed `origin/main` is identical to the pinned baseline `4c972d98`.
2. Collected #46~#63 state, base/head/tree/blob (`exact-source-manifest.json`, 75 paths).
3. Reconstructed the candidate Tree from the 14 owning PRs alone — **all three methods produced
   `ee735340`**: patch application, blob overlay, 22-commit cherry-pick replay.
4. Measured #61 CI Run `42787409731`: Go 1.22.12 linux/amd64, `verify.sh --suite all`,
   checkout `f8ab4d3`, Tree `ac5c3d4a`, 37 pkg ok, mac-smoke skipped.
5. Candidate vs #61 blob cross-check: 277/278 identical, one documentation difference (the candidate
   is correct).
6. Local verification (isolated worktree, Go 1.22.12): docs, policy, gofmt, vet (darwin/linux) and
   release ok, unit 36 pkg ok + 1 environment-condition failure, changed-package `-race` auxiliary pass.
7. Merge strategy A/B comparison and recommendation (Option B + replay payload).

## Blockers (separated by effect)

| Blocker | Kind | Resolution condition |
|---|---|---|
| landing PR creation and merge | **user decision required** (no publication authority) | branch push + PR creation + merge approval |
| Handling Draft PRs #47~#63 | **user decision required** | recommend not closing even after merge. Closing requires separate approval |
| Release tag and GitHub Release | **user decision required** | confirm v0.9.0 scope + tag authority |
| mac-smoke | **no evidence** | one run on a real Mac (throwaway `kc.test.*`) |
| `TRUSTED_HOST` | **canonical tool not implemented** | WI-KC-02 implementation (workspace-infra) |
| Real provider acceptance | **external authority and budget** | explicit approval of account, scope and budget |

## Next approval targets (decide in one pass)

1. Push landing branch + create PR → CI once → merge (Option B2 payload `80bdd82b` recommended).
2. Whether to tag v0.9.0 after merge, approving the release-note draft.
3. Whether to leave the Draft PRs open / only leave a "landed via #NN" comment.

## Do not

- Merge `#54`, `#57`, `#61`. All their content is already in the candidate, and they are
  verification-only.
- Use the #61 Tree (`ac5c3d4a`) as-is for the candidate — one #56 document is missing.
- reset/clean/checkout in the shared worktree where `#40` is checked out (the existing checkout at the
  repository root). That branch is the active state of another task.

## Remaining cleanup items (follow-up, out of this scope)

| Item | Basis | Proposal |
|---|---|---|
| journal path traversal fails on the macOS `$TMPDIR` symlink | 7 tests in `internal/rotation` get `ENOTDIR` on `/var → /private/var` | have tests use a non-symlink path instead of `t.TempDir()`, or normalize `os.TempDir()` |
| `TestWireCursorVertex` fails if a local Cursor is running | same reproduction on `main 4c972d98` | make the run detection injectable in the test |
| `go1.22.12 -race` aborts on this macOS | `dyld: missing LC_UUID` | add a `-race` job to CI or run auxiliarily with a newer Go |
| the #61 overlay reverts the #56 documentation blob | `git-blob-parity-report.md` | check the documentation blob manually when reusing |

## workspace-infra connection (implementation follow-up separated)

No new Goal approval engine is created inside KeyCLI. The canonical sources are
`tooling/goal_authority_core.py`, `goal_mutation.py`, `goal_verification.py`,
`goal_delivery_loop.py`, and this work only **read** them
(`agent-harness/INTEGRATION.md` is not currently on `main` → path needs checking).

| ID | Scope | Input | Output |
|---|---|---|---|
| WI-KC-01 | Read-only receipt projection | KeyCLI journal/receipt → Goal state | read-only projection, no approval creation |
| WI-KC-02 | Trusted Host Admission + Writer/Grant validation | HostAuthorize trust anchor, claim generation | fail-closed before provider effect execution |
| WI-KC-03 | Issuer/Revoker separation + durable reconciliation | #60 lifecycle, journal `UNKNOWN_EFFECT` | issuance/revocation separation and durable cross-check |

Operational effect authority and source verification results are kept independent. #230 (Cloudflare
Auth Cutover),
#239 (CI duplicate classifier), #241 (Hook H1 replay) and #251 (KeyCLI delivery consumer design) are
all **Draft/OPEN** and were not changed in this work. The standard-vm work was not encroached on either.

## Verification reproduction commands

```bash
# candidate Tree
git rev-parse 7bbc01d53^{tree}         # ee735340...
git rev-parse 80bdd82b5^{tree}         # ee735340...

# blob re-verification (also after landing on main)
bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh

# local gates (Go 1.22.12, isolated worktree, non-symlink TMPDIR)
GR=$(GOTOOLCHAIN=go1.22.12 go env GOROOT)
PATH="$GR/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 TMPDIR="$PWD/.tmp" \
  bash verify.sh --suite docs && \
PATH="$GR/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 TMPDIR="$PWD/.tmp" \
  bash verify.sh --suite policy && \
PATH="$GR/bin:$PATH" GOTOOLCHAIN=local CGO_ENABLED=0 TMPDIR="$PWD/.tmp" \
  bash verify.sh --suite unit   # re-check the 1 internal/cursor case after quitting local Cursor
```

Running `--suite all` as-is on a Mac makes `mac-smoke` use the **real keychain**.
In isolated work, use the 3 suites above plus `release` instead of `all`.

## 2026-11-10 follow-up serial run results (Phase 1–3)

| Phase | Result | Location |
|---|---|---|
| Phase 0 baseline | PASS — `origin/main` `4c972d98`, candidate Tree `ee735340`, 65/65 blob, PR head drift 0 | this directory |
| Phase 1 publication | **HOLD** — no registered Goal/Grant (`git_push`/`open_pr` 0). 4 artifact types recorded | [landing-pr-handoff.md](landing-pr-handoff.md) |
| Phase 2 WI-KC-01 | **implementation and tests complete (source-only)** — `tooling/keycli_delivery_receipt.py`, 22 tests | workspace-infra `opencode/keycli-delivery-receipt-20261110` @ `e82f98d` |
| Phase 3 WI-KC-02 | **implementation and tests complete (source-only)** — `tooling/keycli_host_admission.py` (19), `internal/hostbridge` (15) | same workspace-infra branch + keycli `opencode/kc-hostbridge-20261110` @ `5edac37` |

The follow-up executor checks the following first.

- workspace-infra `e82f98d` was not merged to `main` (local only).
- keycli `5edac37` sits on top of landing payload `80bdd82b` (`depends_on`).
- Real provider mutation, Keychain, `~/.kc` and installed-binary changes are still 0.
- `TRUSTED_HOST` remains `SOURCE_PARTIAL`: operational acceptance only holds once the host process
  actually isolates credentials.

## 2026-11-10 serial run S0–S6 follow-up results

| Phase | Result | Basis |
|---|---|---|
| S0 | PASS — `origin/main` `4c972d98`, candidate Tree `ee735340`, PR/branch not published, Claim/Grant unchanged | this directory |
| S0 (correction) | `tooling/keycli_policy_receipt.py` **exists** at `e079647c` | the earlier "absent" was a misjudgement of a diverged shared worktree (`99657d1`) |
| S1 | **HOLD** — 0 `KEYCLI-V010-LANDING-PUBLISH-20261110` Grants | [landing-pr-handoff.md](landing-pr-handoff.md) |
| S2 | WI-KC-01 22 + WI-KC-02 52(48+4) tests, H17–H30, nullable budget fix | infra `b99824a` |
| S2 (Go) | hostbridge 20 tests (real journal H20/H21/H22/H23/H28) | keycli `e401112` |
| S3 | OCI WIF 16 tests (source-only) | keycli `7f19eb8` |
| S4 | read-only audit **NOT_VERIFIED** (no approved account access, 0 GETs) | [cloudflare-free-pilot-prescreen.md](cloudflare-free-pilot-prescreen.md) |
| S5 | all 5 provider effects **NOT_AUTHORIZED** | [provider-operating-gate-s5.md](provider-operating-gate-s5.md) |
| S6 | RC evidence and release matrix, release suite correction | [rc-evidence-2026-11-10.md](rc-evidence-2026-11-10.md) |
