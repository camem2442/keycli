---
status: PARTIAL
---
# Roadmap

> **Current roadmap (2026-11-16):** [full status after the v0.10 integration](keycli-current-roadmap-2026-11-16.md). The P0~P2/M1~M6 and v0.8 below are historical implementation records. Use the current document for PR, release and operational acceptance decisions.

Baseline: 2026-10-28 (v0.6.0 release, V07-A1 documentation alignment). Status words are limited to **COMPLETE / PARTIAL / BLOCKED / DEFERRED / NOT VERIFIED**.

Priority principles:

1. Consistency of **user data and transport paths** (key generation/recovery, locking, clipboard).
2. Do not leave **paths unverified on real macOS** marked COMPLETE.
3. Fix the **CLI contract** (output, exit codes) first, then layer features on top.
4. Security and concurrency come before feature additions. Documentation and CI are cleaned up last.

> Release **v0.6.0** shipped: PR [#7](https://github.com/camem2442/keycli/pull/7) merged, tag `v0.6.0` @ `881758e` on `main` (2026-10-25). Includes P0~P2 + `kc wire opencode-vertex`.

## P0 — Release blockers

| ID | Task | Evidence | Completion condition | Status |
|---|---|---|---|---|
| P0-1 | `init`/`keygen` print the recipient of an existing identity | `internal/cli/init.go:20-44` — creates a new key every time; when `receiver.key` exists it skips saving and prints a new recipient. Consecutive runs show different `age1…`. README and mac-smoke use the recipient as the identity | Resolve identity in the order `KC_KEY` → `receiver.key` → `kc.age` and print only that recipient. Identical consecutive runs + export/import round-trip test | COMPLETE |
| P0-2 | Real macOS keychain listing parser | `internal/backend/keychain/keychain.go:136`, `aicore.go:96` parse only `service:`. The real `security dump-keychain` uses the `"svce"<blob>=` form, which `cmd/fakesecurity` hid. Keychain entries are missing from `ls`/`exec`/`cp` listings on macOS | Parse the real dump format + update the fake to the real format + verify `ls --json` and `exec` inclusion on a real Mac | COMPLETE |
| P0-3 | Propagate a locked store as an error from `ls`/`exec` | `internal/resolve/resolve.go:212` ignores `ErrLocked`. When locked, `ls` returns exit 0 plus an empty list, and `exec` runs the child without secrets | Exit 4 (or an explicit warning) when locked/blocked + `exec` does not run the child. Unit and integration tests | COMPLETE |
| P0-4 | `export --format dotenv` auto-clear | The `CopyWithAutoClear` goroutine at `internal/cli/export.go:70` disappears when the process exits. Only `cp` uses a `_clip-wait-clear` child | Clear the clipboard after a delay once export exits (keep it if it changed in the meantime). Integration test | COMPLETE |
| P0-5 | Isolate external backend failures + block network on the read path | `internal/app/app.go:50`, `internal/backend/external/external.go:69` — one broken plugin makes `ls` and even `doctor` exit 1. `Deps.NetworkBlocked` is not wired, `networkSkip()` is always false | `doctor`/`plugin list`/other backends work even with a broken plugin. Skip network backends on the read path | COMPLETE |
| P0-6 | env backend list/get symmetry | `internal/backend/env/env.go:84` exposes `KC_*` as `key`/`agent`/`config`, but `get` cannot retrieve them. An arbitrary `MY_TOKEN` is readable but not listed | Every name in `ls` can be `get` (or internal variables excluded) + tests | COMPLETE |
| P0-7 | Exit code contract compliance | The exact-match comparison at `internal/cli/root.go:68` makes unknown commands/flags/missing arguments exit 1 (contract: 64). A first-run `set` (no key) exits 1 (contract: 4) | usage 64, locked/no key 4 + guidance message. Table-driven CLI tests | COMPLETE |

### P0 implementation record (2026-10-25)

- **P0-1:** Key resolution is shared through `ResolveIdentity`/`SaveIdentityFile` in `internal/backend/file/identity.go` (`KC_KEY` → `receiver.key` → `kc.age`). `kc init` prints only the existing identity's recipient and stores a new one only when none exists; `--print-identity` was added. README and mac-smoke were updated to be identity-based. Consecutive `init` identity, `--print-identity`, and export/import round-trip integration passed.
- **P0-2:** Added `ParseDumpEntries`, which parses the `"svce"<blob>="…"`/`"acct"` format and octal escapes of `security dump-keychain`. `cmd/fakesecurity` was updated to the real format (`class: "genp"`, `svce`, `acct`). Verified parsing of 172 non-NULL out of 184 `svce` entries in a real Mac dump (6 ai-core). Real Mac mac-smoke confirmed `kc.secret.kc.test.*` appears in `ls --json`. `exec` environment keychain exposure is B-2 (SJ Mac 2026-10-25) **COMPLETE**.
- **P0-3:** `Resolver.List` propagates non-blocking errors from `Available` (notably `ErrLocked`), and `exec` does not run the child when locked/blocked. Unit and integration tests passed.
- **P0-4:** `export --format dotenv` also schedules auto-clear via the same detached child (`_clip-wait-clear`) as `cp`. Integration confirms a changed clipboard is kept.
- **P0-5:** Plugin discovery and handshake failures in the external backend are deferred to `Available` so they no longer break `Build`. The resolver read path skips backends with `NeedsNetwork`. Integration confirms `ls`/`get`/`doctor`/`plugin list` work even with a broken plugin.
- **P0-6:** Internal `KC_*` variables are excluded from env `ls`, so every listed name is resolvable. Alias env test and integration passed.
- **P0-7:** cobra usage errors map to 64, and the first `set` (no identity) maps to 4. Table-driven integration passed.

Verification: on macOS `go test -tags=kc_testhooks ./...`, `verify.sh --suite unit|docs|policy`, real Mac `mac-smoke` and B-2 `exec` exposure tests passed. Linux `./verify.sh --suite all` and GitHub Actions on `main` **COMPLETE** (2026-10-25). `kc cp` clip auto-clear measured on device (KC-20) **COMPLETE**; the `export --format dotenv` clip path is not covered by integration or mac-smoke.

## P1 — Contract and security consistency

| ID | Task | Evidence | Completion condition | Status |
|---|---|---|---|---|
| P1-1 | Clean up the default git mapping and the "no response" contract | `internal/config/config.go:133` always injects `github.com`. Without a `github` secret, `git-credential get` exits 2. Docs say "no response when there is no mapping" | Force only explicit mappings; automatic defaults stay silent on not-found. `setup-git` records the mapping explicitly | COMPLETE |
| P1-2 | Clean up stale marking and audit context | `internal/cli/ls.go:24` → `internal/app/stale.go:17` calls Get for every secret. With N secrets that is N decryptions and N audit lines (`command=""`), and policy-denied names are also read | Batched stale (or a `--stale` option), audit command filled, denied names not read. Audit tests | COMPLETE |
| P1-3 | Reduce secret exposure to child processes | `internal/cli/exec.go:38,58` pass `KC_KEY`/`KC_AGENT` to the child. `internal/cli/cp.go:54` passes the secret SHA-256 as argv | Remove `KC_KEY`/`KC_AGENT` from exec (or make them opt-in); pass checksums via stdin/0600 temp file | COMPLETE |
| P1-4 | `set` input and clipboard safety | Trailing newline from stdin is not stripped (`echo secret` then `kc set` → double newline). `set --clip` calls `Clear` even when saving fails | Strip a single trailing newline; clear the clipboard only after a successful save. CLI tests | COMPLETE |
| P1-5 | Keychain naming rules and `security -i` safety | `internal/backend/keychain/keychain.go:78` uses names containing dots as the service name (missing from `ls`), `kc.age` can be overwritten or deleted, whitespace/newlines are not validated | Force `kc.secret.` for bare names, reserve `kc.age`, name regex, special-character tests | COMPLETE |
| P1-6 | Cross-process locking for the file store and ledger | `internal/backend/file/file.go:172,217` lock only the read inode and temp file. Read-modify-write races, and `LedgerHMACKey` races too | Serialize RMW with a dedicated lock file. Concurrent `set` tests | COMPLETE |
| P1-7 | Policy display matches enforcement | `internal/resolve/resolve.go:253` shows `(policy)` whenever rules exist, while `internal/middleware/build.go:12` does not enforce when absent from `middleware` | `ls` display and `get` enforcement use the same criterion. Document it | COMPLETE |
| P1-8 | doctor/Reload consistency | `doctor` ignores `receiver.key` and misreports `kc_age: missing`. `App.Reload` uses the stale `Deps.Config` | doctor shows all three key sources; test that Reload applies new links | COMPLETE |
| P1-9 | CLI contract detail consistency | `ls --json` `omitempty` drops false fields, `get --source` link prefix, `status` typo and silent skip, `audit --json` null | Match the contract examples + regression tests | COMPLETE |

### P1 implementation record (2026-10-25)

- **P1-1:** The automatic `github.com` default is not written to config and exists only as `GitHost`'s implicit fallback (`Implicit`). If the implicit default's secret is absent, `git-credential get` stays silent; explicit mappings exit 2. `setup-git` explicitly records `[git."HOST"]` for the target host. config and integration tests passed.
- **P1-2:** `ls --stale` is opt-in. Only names present in the ledger are read, policy-denied names are not read, and the ledger is loaded once. The audit `command` is `ls`. Audit log tests passed.
- **P1-3:** `KC_KEY`/`KC_AGENT` are removed from the `exec` child environment. The `_clip-wait-clear` checksum is passed over a stdin pipe instead of argv. Integration passed.
- **P1-4:** Only a single trailing newline (LF/CRLF) is stripped from piped input. `set --clip` clears the clipboard only after a successful save. Integration passed.
- **P1-5:** Keychain writes always use `kc.secret.<name>`. Name regex `[A-Za-z0-9][A-Za-z0-9._:#-]*`, `kc.age` reserved, `ls` shows only valid names. Special-character and reserved-name tests passed. Real Mac mac-smoke found a defect where the sandbox exit-3 check leaked as exit 2: `security` inside the sandbox emits exit 44 plus `SecKeychainSearchCreateFromAttributes: ... not valid`, so that stderr is mapped to `ErrBlocked` (exit 3) and an `errors_test.go` regression test was added.
- **P1-6:** Store and ledger read-modify-write are serialized with a dedicated `.lock` file flock. Concurrent `set` and concurrent ledger `Record` tests passed.
- **P1-7:** `middleware.PolicyEnabled` is the single criterion aligning `ls` display, `get` enforcement and `policy check`. Rules without middleware are not enforced. Integration passed.
- **P1-8:** `doctor` shows the `KC_KEY`/`receiver.key`/`kc.age` source as `kc_age` and `identity_path`. `App.Reload` refreshes `Deps.Config` so new links take effect. Unit and integration tests passed.
- **P1-9:** `ls --json` always emits `stale_export`/`policy_denied` false. `audit --json` returns `[]` for empty results. Fixed the `status` typo and reports unreadable names to stderr without values. Kept the `get --source` `link:` prefix regression. Passed.

Verification: on macOS `go test -tags=kc_testhooks ./...`, `verify.sh --suite unit|docs|policy`, `GOOS=linux/darwin go vet ./...`, and real Mac `mac-smoke` (keychain write/read, rebuild read, `kc.secret.*` in `ls --json`, ai-core keychain read, `kc.age` round-trip, link read, setup-git, sandbox exit 3) passed. Linux `./verify.sh --suite all` and GitHub Actions on `main` **COMPLETE** (2026-10-25).

## P2 — Operations and documentation

| ID | Task | Completion condition | Status |
|---|---|---|---|
| P2-1 | Test CI | `go test -tags=kc_testhooks ./...` + `go vet` run automatically on Linux. Darwin is manual/mac-smoke | COMPLETE |
| P2-2 | Install integrity | `scripts/install.sh` verifies the release `SHA256SUMS` | COMPLETE |
| P2-3 | Documentation sync | README (`v0.6.0`), HANDOFF, roadmap and mac-smoke identity usage agree | COMPLETE |
| P2-4 | Test hygiene | Gate clip tests so untagged `go test` does not touch the real clipboard | COMPLETE |
| P2-5 | push/ledger performance | Record `ledger.Record` as a single batch instead of per entry | COMPLETE |
| P2-6 | Clean up uncommitted changes | Commit the git host mapping change + rebuild the installed binary | COMPLETE |

### P2 implementation record (2026-10-25)

- **P2-1:** Added `.github/workflows/test.yml`. It runs Linux `./verify.sh --suite all` (gofmt, vet, vet_darwin, unit, release, mac-smoke skip) on `main` pushes, PRs and manual runs. The `main` workflow is green after PR #7 merged — **COMPLETE** (2026-10-25).
- **P2-2:** The release path of `scripts/install.sh` (curl, `gh release download`) downloads `SHA256SUMS` and compares it with `sha256sum`/`shasum -a 256` before installing. A missing or mismatched checksum file fails (fallback to go install). `scripts/lifecycle.sh release` was also fixed to build `SHA256SUMS` with `shasum` on macOS. Locally, the three cases (normal, mismatch, missing entry) and `--suite release` passed.
- **P2-3:** README status updated to `v0.6.0`, SHA256 verification added to the install section, clip gate reflected in the test section. HANDOFF and roadmap synced with the v0.6.0 release and verification status. mac-smoke was changed to actually confirm the `kc.secret.<name>` service and its appearance in `ls --json`.
- **P2-4:** Added `//go:build kc_testhooks` to `internal/clip/autoclear_test.go` so untagged `go test ./...` does not touch the real clipboard. Replaced fixed sleeps with polling to remove flakiness.
- **P2-5:** Added `ledger.RecordAll`. `push` writes N secrets with a single load/save. The single `Record` delegates to `RecordAll`. Added batch upsert and empty-input tests.
- **P2-6:** Committed the uncommitted changes (git host mapping + P0/P1/P2) as `c4b09ea` and rebuilt the installed binary with `scripts/lifecycle.sh build-dev --install`. Re-ran the real Mac mac-smoke with the installed `~/.local/bin/kc` (`v0.5.0-1-gc4b09ea`) and passed.

Verification: `go test -tags=kc_testhooks ./internal/ledger ./internal/clip ./internal/integration`, untagged `go test ./internal/clip ./internal/ledger`, `bash -n scripts/install.sh scripts/mac-smoke.sh`, the three install checksum cases, `verify.sh --suite unit|docs|policy|release`, and real Mac `mac-smoke` passed. Linux VM and GitHub Actions on `main` `./verify.sh --suite all` **COMPLETE** (2026-10-25, `881758e`).

## Release gate (v0.6.0)

- P0~P2 implementation — Linux VM `verify.sh --suite all` + real Mac mac-smoke **COMPLETE**
- `kc wire opencode-vertex` — **COMPLETE** (PR [#7](https://github.com/camem2442/keycli/pull/7), `881758e`)
- `main` merge + `.github/workflows/test.yml` green — **COMPLETE** (2026-10-25)
- git tag `v0.6.0` @ `881758e` — **COMPLETE** (release workflow green)
- Real Mac `./verify.sh --suite mac-smoke` — **COMPLETE** (2026-10-25)
- `exec` keychain exposure — **COMPLETE** (B-2, SJ Mac 2026-10-25)
- One real push each from Cursor/gh — **COMPLETE** (B-1, SJ Mac 2026-10-25, `kc git-credential`)
- Real agent use + policy operation — **NOT VERIFIED**
- OpenCode CLI turn (real `opencode` after `wire`) — **PARTIAL** (KC-18: `kc exec` + `--standalone` OK; background service non-standalone NOT VERIFIED)
- clip auto-clear measured on device — **COMPLETE** (KC-20, SJ Mac `kc cp` + delay)

Release: **COMPLETE** — [v0.6.0](https://github.com/camem2442/keycli/releases/tag/v0.6.0) @ `881758e` (2026-10-25). v0.7.0: **COMPLETE** — release + operational close ([v07-release-gate.md](v07-release-gate.md) scope, evidence in [v07-operational-evidence.md](v07-operational-evidence.md)). Remaining acceptance: agents + policy operation, one Codex/Claude turn, real PUT through an alias, other `--app` scopes for gh **NOT VERIFIED**; the OpenCode service path is excluded as opt-in per ADR 0006.

## Milestone record

| Stage | Content | Original exit condition |
|---|---|---|
| M1 | cobra skeleton, config, resolver, env and file backends, `ls/get/exec/set/rm`, exit codes | Linux `verify.sh --suite unit` |
| M2 | keychain backend (`security`), `link`, ai-core read adapter | macOS manual checklist + fake-implementation tests |
| M3 | clipboard `cp`/`set --clip`, OSC 52, auto-clear | manual check on Mac and SSH |
| M4 | `setup-git`, `rules`, `doctor`, per-agent setup guides | one real use each of Cursor/Claude Code/Codex/Antigravity |
| M4.5 | `push cursor`, `push gh`, `export --format dotenv`, age `export/import`, ledger and `status` | Linux `verify.sh --suite all`; real `git-credential` push (B-1) **COMPLETE**; Mac real PUT via `kc push cursor` and `kc push gh --app actions` **COMPLETE** (KC-55); other push scopes NOT VERIFIED |
| M5 | external subcommands and backend protocol | `kc plugin list`, example backend, Linux `verify.sh --suite all` |
| M6 | audit and policy middleware, `kc audit`, `kc policy check` | Linux `verify.sh --suite all` |
| Later | TTL cache, rate limit, output masking, 1Password backend | DEFERRED |

## Current assessment (2026-10-28)

| Milestone | Implementation | Operational maturity |
|---|---|---|
| M1 CLI core | **COMPLETE** | P0-6, P0-7, P1-3, P1-4, P1-6, Linux CI; usable |
| M2 keychain and link | **COMPLETE** | P0-2, P1-5, mac-smoke; Mac GUI real use |
| M3 clip/cp | **COMPLETE** | P0-4, P1-4, KC-20 `cp` measured; export dotenv clip is integration only |
| M4 setup-git, rules, doctor | **COMPLETE** | P1-1, P1-8, B-1 git push; acceptance differs per consumer |
| M4.5 push/export/import/status | **PARTIAL** | P1-9, P2-5; Mac `push cursor` and `push gh --app actions` real transfer **COMPLETE** (KC-55); remaining scope **NOT VERIFIED** |
| M5 external | **COMPLETE** | P0-5, Linux CI; third-party plugin integration is separate |
| M6 audit and policy | **COMPLETE** | P1-2, P1-7; drills and CI, not strong OS isolation |
| `kc wire opencode-vertex` | **COMPLETE** | PR #7, `881758e`, Linux unit + Mac `--dry-run` |
| git credential host mapping | **COMPLETE** | P1-1, `c4b09ea`, mac-smoke |
| P2 operations and documentation | **COMPLETE** | CI green on `main`, install verification, clip gate, ledger batch, v0.6.0 docs |
| mac-smoke (Darwin) | **COMPLETE** | `KC="$PWD/dist/kc" bash scripts/mac-smoke.sh` passed on a real Mac (GUI login, keychain unlocked) on 2026-10-25 |

## Awaiting verification (NOT VERIFIED)

| Item | Note |
|---|---|
| Remaining `kc push` scope | M4.5; gh `--user`, `codespaces`, `agents`, Cursor team endpoints, real PUT through the `cursor_api_key` alias (KC-59 is dry-run only) |
| `export --format dotenv` clip auto-clear measured on device | integration only; not covered by mac-smoke |
| Real agent use + policy operation | one run each of Cursor/Claude Code/Codex |
| OpenCode `kc exec` path | inject `PROXY_API_KEY` into the kc store and via `kc exec`, then `opencode run` (non-standalone) |
| Third-party `kc-backend-*` integration | beyond the demo |

## DEFERRED

TTL cache, rate limit, output masking, 1Password backend, external `kc-target-*`.


## v0.8 — Multi-agent auth and verification integration (2026-11-07 historical record)

At the time of this record the public release was v0.7.1; the **current public release is v0.8.0** (released 2026-11-08). The v0.7.0 operational close was previously COMPLETE. New MCP/TUI/Cloudflare/Cursor Vertex implementations are not to be reinterpreted as completed operational acceptance.

The canonical document for the next Goal is [v08-multi-agent-auth-infrastructure.md](v08-multi-agent-auth-infrastructure.md).

| Stage | Requirement | Current |
|---|---|---|
| A | MCP metadata-only by default, value lookup only with explicit opt-in | COMPLETE — PR #16 source, v0.7.2 published and Linux distribution binaries verified. Real MCP client acceptance is NOT VERIFIED |
| B | TUI auto-clear protection, Cursor live DB change protection, Mac native matrix | PARTIAL — PR #17 source and Linux CI COMPLETE, Mac native NOT VERIFIED |
| C | kc exec + policy + audit acceptance in individual Cursor, Claude and Codex environments | NOT VERIFIED |
| D | Real Cursor alias PUT, Cloudflare test Worker push/cleanup and secret lifetime | NOT VERIFIED |
| E | Consume workspace-infra shared verification and Delivery evidence, limited pilot adoption | NOT VERIFIED |

**Current correction:** the v0.8.0 tag and the Mac default install pin are COMPLETE; per-agent and real Keychain/provider operational acceptance is PARTIAL/NOT VERIFIED. See the [current roadmap](keycli-current-roadmap-2026-11-16.md).
