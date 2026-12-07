---
status: historical
owner: keycli-delivery
last_verified_commit: 6a44a1344462ef4c80cd62ab4226a347c8b15d83
---

# Merge readiness (Phase 1)

## Status by condition

| Condition | Required | Current | Basis |
|---|---|---|---|
| `SOURCE_PARITY` | PASS | **PASS** | 65/65 paths match, all final blobs of the 14 owning PRs included |
| `EXACT_HEAD_CI` | PASS | **NOT_VERIFIED** | no landing PR (no publication authority) |
| `REQUIRED_CHECKS` | PASS | **NOT_APPLICABLE** | no `main` branch protection or ruleset (`404 Branch not protected`, `rulesets: []`) |
| `BASE_CURRENT` | PASS | **PASS** | `origin/main` = `4c972d98` = baseline, unchanged at re-query time |
| `WRITER_AUTHORITY` | PASS | **BLOCKED** | no registered Goal or Claim |
| `MERGE_AUTHORITY` | PASS | **BLOCKED** | no Grant carrying the `merge` effect |

```
MERGE_HOLD
```

There is one reason: **no Goal/Grant is registered for this work.** The source and evidence are
ready so that it can be executed immediately once merge authority exists.

## Execution order at merge time (after approval)

1. Re-check the latest `origin/main` → if the base has changed, do not rebase the candidate; create a new isolated candidate.
2. Confirm landing PR HEAD == `80bdd82b` (or later additional commits), and confirm test merge Tree == `ee735340`.
3. Confirm `gh pr checks` shows `test / linux` success.
4. Choose `git merge --no-ff` or `--squash`:
   - Recommended: **since fast-forward is possible without a merge commit, follow the repository convention
     among rebase-merge or merge commit**. A merge commit is recommended to preserve the 22 commits.
5. After merging, check the `main` Tree:
   ```bash
   git fetch origin main
   git rev-parse origin/main^{tree}   # expected: ee73534082147438211d27d1adddbe25a9c97c5e
   bash docs/reviews/2026-11-10-v010-source-landing/verify-source-parity.sh origin/main
   ```
6. Do **not close** the feature PRs `#47~#63`. Leave only a `landed via #NN` comment (separate approval).

## What to check immediately after merging

| Item | Expected |
|---|---|
| `main` Tree | `ee735340` (if the docs commit is merged along with it, a parent Tree with only the landing directory added) |
| `verify.sh --suite docs` | ok |
| `kc delivery plan`, `kc delivery status`, `kc auth probe` | new commands exposed |
| `internal/rotation` | remains unexposed in the CLI (before v0.10 CLI wiring) |

## Rollback

Roll back with a single revert. Because a linear replay history was used as the payload, one
revert commit returns the source state to `4c972d98`. There is no tag or release yet, so there
is nothing else to roll back.
