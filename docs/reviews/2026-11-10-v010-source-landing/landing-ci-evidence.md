---
status: historical
owner: keycli-delivery
last_verified_commit: 6a44a1344462ef4c80cd62ab4226a347c8b15d83
---

# Landing CI evidence (Phase 1)

## Current value

```
LANDING_EXACT_CI=NOT_VERIFIED
```

Reason: there is no publication authority, so **no landing PR exists** (the authority verdict
is in [landing-pr-handoff.md](landing-pr-handoff.md)). There is no target on which to observe an
automatic workflow.

## Existing evidence being reused (unchanged)

| Item | Value |
|---|---|
| Run | `42787409731` (PR #61, `pull_request`) |
| Conclusion | `success` |
| checkout | `f8ab4d3` = `2ce3ccb0` into `60dca535` |
| Tree | `ac5c3d4a582d800ebb0996545df4a5ddacb3847b` |
| Go | `go1.22.12 linux/amd64` |
| Command | `./verify.sh --suite all` (`CGO_ENABLED=0`) |
| Result | 37 packages `ok`, mac-smoke `NOT VERIFIED (Linux)` |

Judgment axes ([ci-evidence-reuse.md](ci-evidence-reuse.md)):

| Axis | Value |
|---|---|
| `EXACT_SOURCE_MATCH` | false (1 doc) |
| `SUITE_MATCH` | true |
| `TOOLCHAIN_MATCH` | true |
| `ENVIRONMENT_MATCH` | false (linux vs darwin) |
| `BASE_AND_MERGE_TREE_MATCH` | unconfirmed (no PR) |
| `REQUIRED_CHECKS_SATISFIED` | policy level (no main protection) |

## Checklist to record at publication time

| Check item | How to record | Current |
|---|---|---|
| exact PR HEAD | `gh pr view --json headRefOid` | none |
| test merge commit | `gh pr view --json potentialMergeCommit` or `refs/pull/N/merge` | none |
| test merge Tree | `git rev-parse <merge>^{tree}` == `ee735340` | none |
| Go version | job log `go version` | none |
| runner OS/arch | job log / cache key | none |
| `verify.sh --suite all` | last line of the job log | none |
| job conclusion | `gh pr checks` | none |
| required checks | repository policy (no protection) | not applicable |

## Local evidence reproduced (independent of publication, still valid)

| Step | Result |
|---|---|
| `verify.sh --suite docs` | ok |
| `verify.sh --suite policy` | ok |
| `verify-source-parity.sh` | 65 paths, 0 mismatches |
| Go 1.22.12 unit | 36 packages ok, 1 item in `internal/cursor` is a guard while local Cursor is running (reproduced identically on base `main`) |
| Go 1.22.12 release | kc 4 targets + keycli-linux-amd64 + SHA256SUMS generated ok |

## No additional manual CI

Once publication happens, use only **one** automatically created `test / linux` run. Do not
create duplicate cost. On failure, fix only the cause file in an isolated worktree and rebind
the evidence to the new HEAD.
