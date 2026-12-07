---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# Git blob parity report

This is the result of comparing the candidate Tree and the verification-only Trees at
blob level. All values were produced directly by `git rev-parse <tree>:<path>`,
`git diff-tree -r`, and `git ls-tree -r`. The full per-file blob list is owned by
[exact-source-manifest.json](exact-source-manifest.json).

## Summary

| Comparison target | Path count (target) | blob differences | Nature |
|---|---|---|---|
| candidate `ee735340` vs #61 `ac5c3d4a` | 278 | **1** | one doc, candidate is more accurate |
| candidate `ee735340` vs #57 `56bd06c9` | 263 | 16 | #59/#60/#62/#63 not included (by design) |
| candidate `ee735340` vs #54 `2077e2b7` | 260 | 23 | #55/#59/#58/#60/#62/#63 not included |
| candidate `ee735340` vs main `6568e233` | 218 | 65 | 60 added / 5 modified, 0 deleted |

`candidate vs main`: `65 files changed, 7437 insertions(+), 35 deletions(-)`.

## Cross-check of the composition methods

Two independent compositions produced the **same Tree**.

| Method | Procedure | Resulting Tree |
|---|---|---|
| A. patch application | `git diff --binary <base> <head>` × 14 → `git apply --check` → `git apply` | `ee73534082147438211d27d1adddbe25a9c97c5e` |
| B. blob overlay | `git read-tree main` into a separate index, then each PR's changed paths set to the head blob with `git update-index --index-info` | `ee73534082147438211d27d1adddbe25a9c97c5e` |

Method A catches order-dependent (stack order) errors and method B catches missing files,
each in a different way. The two results being equal means the "union of the unique changes
of the 14 PRs" was reconstructed exactly.

Application order (method A, all 14 passed `git apply --check`):

```
47 → 48 → 50 → 55 → 59 → 49 → 51 → 52 → 53 → 56 → 58 → 62 → 60 → 63
```

## The only difference: `docs/guides/credential-rotation-lifecycle.md`

```
candidate 449296d245d816639aa0fb3c62212d06c03a510f  (= #56 head blob, includes the K10-04R section)
#61 tree  13993e9eddc91aea8be70c6d713d2f84778d05d1  (= #53 head blob, without the K10-04R section)
```

- `#56/head:docs/guides/credential-rotation-lifecycle.md` = `449296d2`
- `#53/head:...` = `13993e9e`
- `#57/head:...` = `13993e9e` ← **already reverted in the #57 overlay**
- `#61/head:...` = `13993e9e`

In other words, when #57 (verification-only) built the blob overlay list, it used the #53-era
blob instead of #56's document change, and that state carried through to #61. The difference
is **14 deleted lines, 0 added lines, 0 lines of code**.

```diff
-## K10-04R: 공급자별 이전 세대 Identity 재검증 (후속 Draft)
-... (Provider별 대상/금지 혼동 표, 회귀 범위, NOT VERIFIED 문구)
```

Verdict: the candidate is **more accurate against the owning PRs**, and the #61 Tree contains
a documentation regression. Code, tests, `go.mod`, `go.sum`, policy/lock files and release
metadata are **completely identical**.

## Code equivalence check (basis for evidence reuse)

- Among the difference paths between the candidate and #61, paths outside `docs/`: **0**
  (`git diff-tree -r --no-commit-id --name-only <A> <B> | grep -v '^docs/' | wc -l` → `0`)
- `go.mod`, `go.sum`: identical blobs on both sides
- `verify.sh`, `.github/workflows/*`: identical blobs on both sides
- test fixture paths: identical blobs on both sides (#62 already applied)

Therefore **compile and test behavior are identical**, and the difference does not affect the
"file existence/script syntax" scope that `verify.sh --suite docs` checks either. Nevertheless,
as instructed, `EXACT_SOURCE_MATCH` is recorded as **false**, and CI reuse is limited to the
"code-equivalent scope" ([ci-evidence-reuse.md](ci-evidence-reuse.md)).

## Re-verification after integration into main

So that candidate blob identity can be confirmed even if main advances, the manifest pins a
blob SHA for each path. After integration:

```bash
bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh
```

The script compares the 75 paths in `exact-source-manifest.json` against the current HEAD and
prints mismatching paths in the `path expected actual` format.
