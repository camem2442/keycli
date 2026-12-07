---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# KeyCLI v0.9.x → v0.10.0 source landing, evidence cross-check, release preparation (2026-11-10)

This directory is the requested `keycli-landing/` artifact set. Under the repository documentation
policy, dated evidence is owned by `docs/reviews/`, so the same 10 documents were placed at this path.

## One-line conclusion

From the unique changes of the 14 owning PRs alone, I reconstructed in a local isolated worktree the
candidate Tree `ee73534082147438211d27d1adddbe25a9c97c5e` (commit `7bbc01d5`), which is **identical
to the PR #61 verification Tree at the code level and more accurate in exactly one documentation
file**. Remote publication, merge and release are outside my authority, so this is `MERGE_HOLD`.

## Final verdict

| Item | Verdict | Basis |
|---|---|---|
| `SOURCE_PARITY` | **PASS** (one documentation drift stated) | Candidate Tree vs #61 Tree: 277 of 278 paths have identical blobs, only `docs/guides/credential-rotation-lifecycle.md` differs |
| `INTEGRATION_CI` | **REUSED_VERIFIED** (code-equivalence scope) + local reinforcement | CI Run 42787409731 = Go 1.22.12 linux/amd64, `./verify.sh --suite all`, tree `ac5c3d4a` |
| `MAIN_LANDING` | **CANDIDATE_READY** / merge is `MERGE_HOLD` | Candidate commit and manifest ready, no publication authority |
| `TRUSTED_HOST` | **SOURCE_PARTIAL** | workspace-infra canonical sources confirmed read-only, no Host Admission implementation |
| `PROVIDER_LIVE` | **NOT_VERIFIED** | 0 real provider mutations (synthetic transport only) |
| `RELEASE` | **BLOCKED** | No merge, tag or release authority, mac-smoke not run |

## Document map

| Document | Contents owned |
|---|---|
| [pr-dependency-matrix.md](pr-dependency-matrix.md) | Per-PR base/head/tree, changed files, overlap and conflicts, missing fixes |
| [exact-source-manifest.json](exact-source-manifest.json) | Machine-readable candidate manifest (including per-file blob SHA) |
| [git-blob-parity-report.md](git-blob-parity-report.md) | Candidate vs #61 blob-level cross-check, cross-validation of two construction methods |
| [ci-evidence-reuse.md](ci-evidence-reuse.md) | Run 42787409731 measurement, verdict on 6 reuse axes, local run results |
| [candidate-tree-comparison.md](candidate-tree-comparison.md) | Hierarchical Tree comparison of #47/#54/#57/#61/candidate |
| [merge-strategy-decision.md](merge-strategy-decision.md) | Recommendation of Option A (sequential merge) vs Option B (Landing PR) |
| [provider-security-gates.md](provider-security-gates.md) | Mapping of the 15 mandatory fail-closed items ↔ code and tests |
| [release-v09-v010-plan.md](release-v09-v010-plan.md) | v0.9.x / v0.10.0 release order and gates |
| [next-agent-handoff.md](next-agent-handoff.md) | 30-second restore, blockers and approval targets for the next executor |
| [verify-source-parity.sh](verify-source-parity.sh) | Script to re-verify candidate blobs after landing on main |

## Reproduction

Local branches (no remote push):

| Branch | payload commit | payload Tree |
|---|---|---|
| `landing/keycli-v010-source-20261110` | `7bbc01d` (single synthesized commit) | `ee735340` |
| `landing/keycli-v010-source-history-20261110` | `80bdd82b` (22-commit replay) | `ee735340` |

Both branches carry one additional docs commit on top of the payload (not pinned here because the
hash changes when documents are edited). The payload Tree is always `ee735340`.

```bash
# Tree created by the candidate commit
git rev-parse 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace^{tree}
# expected: ee73534082147438211d27d1adddbe25a9c97c5e

# manifest cross-check (usable even after landing on main)
bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh
```

## Boundaries

- The verification-only PRs **#54 / #57 / #61 are not merge targets.**
- Remote publication, PR creation, merge, tag, release, Cloudflare Worker changes, OCI VM work and
  issuance/revocation of operational account API keys were all performed **0 times** in this work.
- The real Keychain, `~/.kc`, `KC_KEY` and the installed `kc` (`~/.local/bin/kc`, v0.8.0) were only
  read and not changed.
