---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# CI evidence reuse decision

## Measurement: Run 42787409731

| Item | Observed value |
|---|---|
| Repository / Workflow | `camem2442/keycli` · `test` (`.github/workflows/test.yml`) |
| Run / Job | `42787409731` · `linux` (the only job) |
| Event / PR | `pull_request` · #61 |
| Conclusion | `success` (2026-11-10T09:02:51Z → 09:04:10Z) |
| Checkout | `HEAD is now at f8ab4d3 Merge 2ce3ccb0 into 60dca535` |
| Actual checkout Tree | `ac5c3d4a582d800ebb0996545df4a5ddacb3847b` |
| Go | `go1.22.12 linux/amd64` (`setup-go@v5`, `go-version-file: go.mod`, spec `1.22`) |
| Runner | `ubuntu-latest` (setup-go cache key `ubuntu26`) |
| Command | `./verify.sh --suite all` (`CGO_ENABLED=0`) |
| Result counters | **37** `ok` packages, 0 failures |
| mac-smoke | `NOT VERIFIED on Linux — skipped` |
| Log ending | `verify.sh: suite=all ok` |

`f8ab4d3` is the GitHub test merge commit that merged `2ce3ccb0` into `60dca535`, and its Tree equals
the head Tree (`ac5c3d4a`). Therefore "the source CI verified" is the #61 head itself.

## Independent verdict on 6 axes

| Axis | Verdict | Basis |
|---|---|---|
| `EXACT_SOURCE_MATCH` | **false** | candidate `ee735340` vs `ac5c3d4a`: 1 of 278 paths has a different blob (`docs/guides/credential-rotation-lifecycle.md`) |
| `SUITE_MATCH` | **true** | same `verify.sh` blob, same `--suite all`, same `CGO_ENABLED=0` |
| `TOOLCHAIN_MATCH` | **true** | Go 1.22.12 (CI linux/amd64, local darwin/arm64) |
| `ENVIRONMENT_MATCH` | **false** | CI `linux/amd64 ubuntu`, local `darwin/arm64` |
| `BASE_AND_MERGE_TREE_MATCH` | **true (structurally)** | the candidate is a direct descendant of `main 4c972d98` → the landing PR's test merge Tree = candidate Tree. Since the PR has not been created yet, **re-check required after PR creation** |
| `REQUIRED_CHECKS_SATISFIED` | **true (policy level)** | no `main` branch protection or ruleset (`404 Branch not protected`, `rulesets: []`). That is, "Actions green" is a repository convention, not GitHub enforcement |

## Reuse decision

Because `EXACT_SOURCE_MATCH=false`, **reuse is not unconditional**. Instead, reuse is scoped
explicitly.

- Basis for reuse: 0 code-path differences. 0 mismatches outside `docs/`, and `go.mod`/`go.sum`/
  `verify.sh`/workflow/test fixtures are all identical blobs. The difference is one documentation file
  with 14 deleted lines, and the candidate is the more accurate one.
- Limit of reuse: the K10-04R section of `docs/guides/credential-rotation-lifecycle.md` is
  **not a blob CI verified**. Documentation content verification (links, accuracy) is a separate scope.
- Conclusion: `INTEGRATION_CI = REUSED_VERIFIED (code-equivalence scope)`. Re-running new Hosted CI is
  **not recommended** (duplicate cost for identical code). When the landing PR is actually opened,
  GitHub creates a test merge commit — just compare that Tree against the candidate Tree.

`workspace-infra#239` (pre-dispatch duplicate classifier) is Draft/advisory, so it does not promote
this decision into an approval or a mandatory-check PASS.

## Local reinforcement verification (isolated worktree `landing/keycli-v010-source-20261110`)

Environment: macOS `darwin/arm64`, Go **1.22.12** (`GOTOOLCHAIN=go1.22.12`, module cache toolchain),
`CGO_ENABLED=0`, `TMPDIR` set to `.tmp` inside the worktree (0700, non-symlink).

| Step | Command | Result |
|---|---|---|
| docs | `bash verify.sh --suite docs` | **ok** |
| policy | `bash verify.sh --suite policy` | **ok** (0 secret patterns) |
| gofmt | `gofmt -l .` (1.22.12) | **ok** (no output) |
| vet darwin | `GOOS=darwin GOARCH={arm64,amd64} go vet ./...` | **ok** |
| vet linux | `GOOS=linux GOARCH=amd64 go vet ./...` | **ok** |
| unit | `go test -tags=kc_testhooks ./...` | 36 pkg ok, 1 pkg environment-condition failure (below) |
| release | `bash verify.sh --suite release` | artifact generation ok / MCP execution step **NOT_VERIFIED** (cannot run Linux binaries on macOS, exit 126) |
| race (auxiliary) | `go test -race ./internal/delivery/... ./internal/rotation/... ./internal/identity/githubwif/... ./internal/target/{gh,cloudflare}/... ./internal/cli/...` | **ok** (Go 1.27.3, see below) |
| mac-smoke | — | **NOT VERIFIED (intentionally not run)** |

### Two environment-condition failures (not source regressions)

1. 7 tests in `internal/rotation` — under the default `$TMPDIR` (`/var/folders/...`),
   `open delivery journal parent: not a directory`.
   Cause: the journal store traverses paths with `O_NOFOLLOW|O_DIRECTORY`, and on the macOS
   `/var` → `/private/var` symlink this yields `ENOTDIR`. Changing `TMPDIR` to a non-symlink path
   makes them all pass. Linux CI has no such symlink, so it is not reproduced there.
2. `internal/cursor.TestWireCursorVertex` — `Cursor is running: refusing to modify its
   state database while active`. A real Cursor process was running, so the guard worked correctly.
   Running the same test on `main 4c972d98` reproduced **the same failure**, so it is not a candidate
   regression.

Both items were recorded in [next-agent-handoff.md](next-agent-handoff.md) as follow-up cleanup targets.

### race toolchain caveat

`go1.22.12` + `-race` compiles on this macOS but aborts at run time with
`dyld: missing LC_UUID load command` / `signal: abort trap` (tool/OS incompatibility).
Running the same source with `go1.27.3` under `-race` passes all changed packages. This is an
**auxiliary signal** and does not replace the Go 1.22.12 gate. CI does not run `-race` either.

## Safety check

- **0** real provider mutations: every provider test uses an injected `http.RoundTripper` / synthetic
  transport (0 `httptest` servers, 0 real-domain calls).
- Real Keychain unchanged: 0 mtime change in `~/Library/Keychains/login.keychain-db` before and after
  running `internal/backend/...` (including keychain).
- `~/.kc` unchanged (mtime stays 2026-11-08), `KC_KEY` unset, installed `kc` (v0.8.0) unchanged.
