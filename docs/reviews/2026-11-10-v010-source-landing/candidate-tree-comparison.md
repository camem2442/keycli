---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# Candidate Tree comparison

## Lineage

```
main 4c972d98 (tree 6568e233, 218 paths)
 └─ #47 e61beed4 (tree a8206468)
     ├─ #48 1edf3cc5 ── #50 378b59e6 ── #55 87bc3a34 ── #59 e6c9d0fb (ae9bbf7b)
     └─ #49 ffc83ea0 ── #51 8dce0c6d ── #52 82269ad4 ── #53 7e6da52f
            └─ #56 54b087e3 ── #58 d9255689 ──┬─ #62 dd77ef65
                                              └─ #60 010d4d37 ── #63 18ff271c

verification-only (must not be merged)
 #54 76fb6afd  tree 2077e2b7  (260 paths)  = #47 + #48/#50 + #49..#53
 #57 60dca535  tree 56bd06c9  (263 paths)  = #54 + #55 + #56
 #61 2ce3ccb0  tree ac5c3d4a  (278 paths)  = #57 + #59 + #60 (+ #62/#63 blob)

formal candidate (new)
 landing 7bbc01d5  tree ee735340  (278 paths) = union of the 14 owning PRs
```

## Measured containment

The criterion is "does the Tree contain the blob of the path for which each PR is the
**final owner**". (For example, `version_observe.go` was created by #50 and fixed by #55,
so its final owner is #55.)

| PR | Final-owned paths | candidate `ee735340` | #61 `ac5c3d4a` | #57 `56bd06c9` | #54 `2077e2b7` |
|---|---|---|---|---|---|
| #47 | 30 | 30/30 | 30/30 | 30/30 | 30/30 |
| #48 | 1 | 1/1 | 1/1 | 1/1 | 1/1 |
| #50 | 5 | 5/5 | 5/5 | 5/5 | 5/5 |
| #55 | 2 | 2/2 | 2/2 | 2/2 | 0/2 |
| #59 | 3 | 3/3 | 3/3 | 0/3 | 0/3 |
| #49 | 2 | 2/2 | 2/2 | 2/2 | 2/2 |
| #51 | 2 | 2/2 | 2/2 | 2/2 | 2/2 |
| #52 | 2 | 2/2 | 2/2 | 2/2 | 2/2 |
| #53 | 0 (all subsequently modified by #56) | — | — | — | — |
| #56 | 6 | **6/6** | **5/6** | 5/6 | 0/6 |
| #58 | 5 | 5/5 | 5/5 | 0/5 | 0/5 |
| #62 | 1 | 1/1 | 1/1 | 0/1 | 0/1 |
| #60 | 3 | 3/3 | 3/3 | 0/3 | 0/3 |
| #63 | 3 | 3/3 | 3/3 | 0/3 | 0/3 |

Interpretation:

- #54 contains only #48/#50/#49~#53. Since there are no changes after #55, it is **not current source.**
- #57 contains up to #55/#56. Since #59 onward (#58/#60/#62/#63) is missing, it is **not current source.**
- #61 contains all the code through #63, but **one of #56's documents has reverted to the #53 state.**
- The candidate contains **all** the final blobs of the 14 PRs.

## Tree-level summary

| Tree | Source | Path count | Difference from candidate | Status |
|---|---|---|---|---|
| `ee735340` | new candidate `7bbc01d5` | 278 | — | **LANDING_CANDIDATE** |
| `ac5c3d4a` | #61 head / CI checkout | 278 | 1 (docs) | verification-only, must not be merged |
| `56bd06c9` | #57 head | 263 | 16 | verification-only, must not be merged |
| `2077e2b7` | #54 head | 260 | 23 | verification-only, must not be merged |
| `6568e233` | main `4c972d98` | 218 | 65 (60 added / 5 modified) | baseline |

## Why the candidate was not aligned to the #61 Tree

Using the #61 Tree as the candidate as-is has the advantage of being "the very Tree CI
verified", but the price is **losing the K10-04R document section added by #56** (14 deleted
lines). Discarding an owning PR's output for verification convenience contradicts the source
parity requirement. Since code behavior is identical, the single-document difference is
explicitly recorded in [ci-evidence-reuse.md](ci-evidence-reuse.md) and the reuse scope was
limited to code equivalence.

If you want to use the #61 Tree as-is, the alternative is a single blob fix that restores only
`docs/guides/credential-rotation-lifecycle.md` to the `#56` blob (`449296d2`), and the
resulting Tree becomes identical to the candidate.
