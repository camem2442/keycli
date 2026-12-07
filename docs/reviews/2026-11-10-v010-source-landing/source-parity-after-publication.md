---
status: historical
owner: keycli-delivery
last_verified_commit: 6a44a1344462ef4c80cd62ab4226a347c8b15d83
---

# Source parity before and after publication

## Re-verification this session (before publication, 2026-11-10)

| Check | Command | Result |
|---|---|---|
| baseline | `git rev-parse origin/main` | `4c972d98…` (same as the pinned value) |
| candidate payload | `git rev-parse 80bdd82b^{tree}` / `7bbc01d^{tree}` | both `ee735340…` |
| branch tip | 2 `landing/*` branches | tip including the docs commit, payload Tree identical |
| 65-path blobs | `verify-source-parity.sh` | `paths_checked=65 mismatches=0` |
| PR head drift | head SHAs #47~#63 vs manifest | 0 cases |
| verification-only heads | #54 `76fb6afd`, #57 `60dca535`, #61 `2ce3ccb0` | unchanged |
| source conflicts | `git apply --check` × 14 | 0 cases |
| existing worktrees | original checkout, other session slots | unchanged |

## Re-verification procedure after publication

Once publication is approved, perform the following again with **the observations at that time**
(do not copy the values in this document).

```bash
git fetch origin main
git rev-parse origin/main                 # first check whether the base has changed
git rev-parse <pr-merge-ref>^{tree}       # expected: ee73534082147438211d27d1adddbe25a9c97c5e
bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh <pr-merge-ref>
```

After merging:

```bash
git rev-parse origin/main^{tree}
bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh origin/main
```

Expected: 0 mismatches across 65 paths. If the docs commit is merged along with it, the `main`
Tree becomes a parent Tree of `ee735340` because of the files in the landing directory, but the
**65 source paths must remain unchanged**.

## When the base has advanced

If `origin/main` has moved from `4c972d98`:

1. Check the changed paths of the moving commits (`git diff --name-only 4c972d98..origin/main`).
2. If any path overlaps the candidate's 65 paths, **no automatic rebase**. In an isolated worktree,
   record the conflicting files, original blobs and candidate blobs, and leave a separate judgment.
3. If there is no overlap, rebuild the replay on the new base and confirm the Tree equals
   `ee735340` (the same blob set means the same Tree).
4. In no case force push the existing `landing/*` branches.

## Current state

```
SOURCE_PARITY (before publication)  = PASS
SOURCE_PARITY (after publication)   = NOT_APPLICABLE (no publication event)
```
