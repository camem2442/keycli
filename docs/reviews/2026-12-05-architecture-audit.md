# keycli architecture audit — 2026-12-05

- **Target**: `main` `7e6357e` (after merging PR #119~#121), 70 packages, ~30,900 non-test LOC
- **Method**: static dependency graph (`go list`), per-package LOC, contract and security docs, local tests and Linux build
- **Scope**: read-only audit. The "follow-up" items below are changes actually merged on 2026-12-05.

## Summary

The dependency direction of the core (`config → resolve → backend`) is clean with no cycles. The risk was
concentrated in the **boundaries** and **verification gates** of the execution surface (browser, passkey, rotation, gateway)
that grew outside the core. The most real damage was binary secret corruption in the file store, and
the most structural issue was that PR verification was effectively disabled.

## Findings and follow-ups

| # | Severity | Finding | Evidence | Follow-up |
|---|---|---|---|---|
| F1 | High | The PR verification gate is effectively disabled. The only job is skipped with `&& false` and `main` is unprotected. The skip shows as success on GitHub. | `.github/workflows/test.yml:43-44`; branch protection 404 | **Fixed** #130: GitHub-hosted `verify` job + required check. `isolated-source` remains skipped |
| F2 | High | The default file store saved values as JSON strings, corrupting non-UTF-8 bytes into U+FFFD. Passkey keys worked around it with base64. | `backend/file/file.go` `secretRecord.Value string` | **Fixed** #122: `value_b64` + legacy compatibility, ADR 0007 |
| F3 | High | Policy is based on the read name, but derived names (`<name>.otp`, `passkey-*`) and write/delete were not in the contract. Under a narrow allowlist, login and passkey are silently denied. | `resolve.go` lookup wrapper, `login`·`passkey` name derivation | **Decision, docs and tests**: ADR 0009. Implicit inheritance not adopted |
| F4 | Medium | `internal/cli` imported 44 internal packages, 4,701 LOC/37 files. No command group separation. | `internal/cli` | **Fixed** #131·#140·#141: extracted delivery/auth, rotation, plugin/MCP and secret commands into groups. The root holds only assembly and feature commands such as login/passkey. external handshake now actually defers until `Available` |
| F5 | Medium | config is a trust input but was overwritten directly with `os.WriteFile`, so it could be truncated on a crash. | `config/config.go` `Save` | **Fixed** #123·#134: `statefile` atomic write + flock, read-modify-write merge under lock via `config.Update` |
| F6 | Medium | signCount updates were last-writer-wins, so the counter could go backwards on concurrent logins. | `passkey/runner.go` | **Fixed** #124: keep the maximum + out-of-order test |
| F7 | Medium | The Resolver switches on concrete backend types (`env`/`link`/`keychain`), eroding the registry extension point. | `resolve.go` `getFromBackend` | **Fixed** #127·#135: `SourceProvider`/`SourceNamer` interfaces, `Link.GetWithSource`, removing the concrete type from `FileStore()` via `backend.TransferStore` |
| F8 | Medium-Low | Whole `passkey → login` dependency, `secretmeta → app` inversion, `canonicalForPolicy` reimplementing `config.CanonicalName`. | `passkey/approval.go`, `secretmeta/secretmeta.go`, `middleware/policy.go` | **Fixed** #125·#135: extracted `internal/site`, `secretmeta` takes only `resolve.Resolver`, `middleware` reuses `config.CanonicalName` |
| F9 | Medium | The architecture document did not match reality. Zero mentions of login/passkey/otp/rotation/effect, and the README's "network is target only" is also inaccurate. | `architecture.md` 70 lines, README | **Fixed**: rewrote architecture.md, corrected the README network sentence |
| F10 | Low | temp+rename/flock implementations were duplicated per state file, and there was no log rotation. | `passkey`, `otpstate`, `ledger`, `config` | **Fixed** #123·#132: shared `statefile`, `logfile` size rotation |
| F11 | Low | `middleware.Item` unused, `networkSkip()` always true, `Capabilities.Interactive` only set and never read. | each package | **Fixed** #128·#132: removed `middleware.Item`, inlined `networkSkip`, `plugin list` displays `Interactive` |
| F12 | Low | `interactive` 984 LOC/1 test file, `cdp`·`secretmeta`·`doctor` 0 unit tests, node tests skip when node is absent. | per-package LOC | **Complete (based on 4 manual Terminal.app cases)** #128·#132·#144·#146·#147·#148·#149: `cdp`·`secretmeta`·`doctor`·`interactive` tests. #144 moved interactive 12→34.9%, login 74.2→78.9%, site 0→86.5%. #146 key state machine 51.0%, #147 wizard prompts 64.1%, #148 console injection loop 80.3%, #149 detail render·password injection 83.1%. Verified the admin, detail, selection, wizard and delete paths with a `script` pty smoke on a synthetic HOME (author 1 run, macOS). Non-exposure observation is limited to detail default masking and password echo, and `kc get` value output is an intended success condition. Closed the manual confirmation items with real Terminal.app acceptance 4/4 PASS (receipt VALID, `production_config=false`) |

## Boundaries that hold

- **No secrets in argv**: keychain writes use `security -i` stdin + hex, `kc set` uses stdin.
- **fail-closed**: deny-all on a policy glob error, passkey `Authorize`/origin nil fails, origin re-checked immediately before key read/write, COSE public key binding, monotonic signCount.
- **Audit**: login/passkey/audit logs contain no values, codes or page text.
- **Contract**: CLI JSON v1, exit codes 0/1/2/3/4/5/64, subsystem contract documents.
- **Trust boundary**: the security model states that `config.toml` is a trust input and same-UID processes cannot be stopped.

## Remaining work

1. **Resolve P2**: there is no `config.Save` caller in production. Group commands all use `Update`, and `Save` remains only for tests seeding an initial config.
2. **No P3 remainder (based on 4 manual Terminal.app cases)**: recorded real Terminal.app acceptance as 4/4 PASS. The receipt VALID and 4/4 are the author's execution report, not independent acceptance. With an isolated HOME and `allow_test_hooks`, `production_config=false`. The clipboard path, independent re-run and other terminals remain `not_proven`. Prompt parsing, viewport and render, copy and list, login two-step/result/origin rules were covered by #144, key state transitions by #146, the wizard prompt session by #147, the console injection loop by #148, detail render and password injection by #149, and the synthetic pty smoke by #151.

## Audit limits

- Performed static analysis and local execution only. No profiling, multi-process contention experiments or real provider acceptance.
- Did not run `staticcheck`/`gosec`; only `go vet` passed.
- Because CI is disabled, there is no "verification run on a PR". The cited PASS values are local executions of the working tree.
