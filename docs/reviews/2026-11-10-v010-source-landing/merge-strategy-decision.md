---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# Merge strategy decision

## Options

### Option A — sequential merge of owning PRs

Merge `#47 → #48 → #50 → #55 → #59 → #49 → #51 → #52 → #53 → #56 → #58 → #62 → #60 → #63`
into `main` in that order.

Practical constraints (observed):

- All 14 PRs are **Drafts** and form a stack where each head is the base of the next
  (e.g. #50 base = `feat/keycli-k09-04a-...`, #60 base = `feat/keycli-k10-05-...`).
- The base of `#48`/`#49` is the `codex/keycli-v09-k09-03` branch. Not `main`.
- Therefore either retarget each PR base to `main`, or GitHub follows the base branch and creates a
  merge commit each time the preceding PR merges. That produces **14 retarget + merge commits**,
  and CI re-runs at every step.
- In the segments where a follow-up PR modifies the same file (`version_observe.go`, `finalize.go`,
  `provideridentity_test.go`, `providerlifecycle/cloudflare.go`, 2 guides), step-by-step conflict
  resolution is needed.
- Un-drafting and base changes are **changes to owned branches/PRs** and therefore outside this
  authority scope.

### Option B — new Landing PR

Create a single candidate branch on `main` combining only the blobs of the original owning PRs, and
land it with one PR.

This was actually prepared in this work, and **the same Tree was reproduced in three ways**.

| Method | Artifact | Tree | Commit count |
|---|---|---|---|
| B1. single synthesized commit | `landing/keycli-v010-source-20261110` @ `7bbc01d5` | `ee735340` | 1 |
| B2. linear replay (recommended payload) | `landing/keycli-v010-source-history-20261110` @ `80bdd82b` | `ee735340` | 22 |
| B3. blob overlay (for cross-checking) | temporary index, no commit | `ee735340` | — |

B2 is the result of replaying each PR head's actual commits in dependency order with
`git cherry-pick -x` (preserving original author, original message and `(cherry picked from ...)`
trail). It **completed with 0 conflicts** and the final Tree is identical to B1. Both branches have
only a docs commit added on top of the payload (the payload Tree stays `ee735340`).

## Evaluation by criterion

| Criterion | Option A | Option B (B2 payload) |
|---|---|---|
| Preserve original HEADs | preserved (branches untouched) | preserved (original branches unchanged, commits preserved via replay) |
| Git Tree consistency | Tree keeps changing through per-step merge commits | fixable and verifiable as **a single point-in-time Tree `ee735340`** |
| Auditability of feature ownership | clear per PR | clear via manifest + commit original author and message |
| GitHub base/branch conflicts | 14 retargets, stack conflict risk | none (single branch, direct descendant of main) |
| Additional CI cost needed | 14 times or more | **once** (existing #61 evidence reused in code-equivalence scope) |
| User approval and rollback | easy per-step rollback, 14 approvals | single revert, 1 approval |
| Release history clarity | 14 merge commits, stack traces | linear 22 commits, per-feature messages preserved |

## Recommendation

Recommend **Option B + B2 payload** (linear replay branch `80bdd82b`, Tree `ee735340`).

Reasons:

1. **Consistency**: the verified Tree can be fixed at a single point, and the landing PR's test merge
   Tree needs to be compared with the candidate Tree only once.
2. **Cost**: one Hosted CI run. The existing #61 success evidence is reusable in code-equivalence scope.
3. **Auditability**: the 22 commits keep original authors and `cherry picked from` references, so much
   of Option A's traceability advantage is preserved.
4. **Safety**: it does not close Draft PRs or owned branches, nor change their bases.

Supplement (mandatory):

- State the `#47~#63` mapping and `#54/#57/#61 must not be merged` in the Landing PR body.
- Link `exact-source-manifest.json` in the PR body to pin feature ownership.
- After merging, **do not close** the original Draft PRs (separate approval required). If needed, only
  leave a "landed via #NN" comment.

## Minimum conditions if Option A is chosen

If the user must keep commit-level history per PR:

1. Merge only `#47` into `main` (the rest are still a stack).
2. Retarget the base of `#48`/`#49` to `main` → check conflicts → CI.
3. Repeat the order above, comparing the Tree at every step against the manifest.
4. Never merge `#54/#57/#61`, and decide separately whether to close them after merging.

This path requires at least 14 CI runs and 14 approval units, so within this work scope it is correct
to hold in `CANDIDATE_READY` state.
