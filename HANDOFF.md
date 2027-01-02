# HANDOFF — keycli (`kc`)

## 2027-01-02 — Cloud agent platform boundaries (docs only)

- Updated the cloud-agent section of [agents.md](docs/guides/agents.md) to record the current
  platform-managed paths alongside `kc push` (`cursor`/`gh`/`cloudflare`): Codex Cloud direct
  Environment variables vs HTTP secret placeholders (HTTPS 443 proxy substitution only, not for
  local signing; setup-phase Secrets removed before agent phase), Antigravity Remote proxy-injected
  Network secrets vs direct Environment variables and interactive `/credentials`, and Colab CLI
  OS keyring/ADC (logout does not revoke ADC), local Colab MCP random-token loopback bridge,
  and the separately authenticated hosted Colab API MCP endpoint (NOT VERIFIED).
- Clarified that `kc delivery plan` is local static validation only (`remote_verification=NOT VERIFIED`,
  `authorizes_execution=false`) while approved-host delivery executors perform real writes under the
  journaled effect contract; `Expires` is not enforced by `kc exec`/`kc get`, `kc status`/`--stale`
  track value changes only, and `kc export` is not recorded in the push ledger. A successful
  `kc push` can also skip ledger recording when the file store is locked.
- No Go code, command, target, provider or credential store changed. Public registration API/CLI
  for Codex Cloud and noninteractive Antigravity credential registration remain undocumented;
  Colab and other unsupported targets are not added to `kc push`. Portable native OAuth R0
  discovery/token exchange/refresh/revoke and cloud use of the derive broker remain NOT VERIFIED.
- Verification: docs-only; no cloud account, browser or host was modified.

## 2026-12-17 — HostLink SSH private-key file delivery contract

- [Secret file delivery v1](docs/contracts/secret-file-delivery-v1.md) records the
  existing integration: `kc exec --only NAME --require` injects the value into
  the launcher environment; the operation-owned launcher creates the 0600 file
  (umask 077, no symlink/overwrite, `printf '%s\n'` for OpenSSH's final newline)
  and removes it after the child exits; HostLink only pins the SHA-256 of the
  bytes written. `kc set` strips one trailing newline.
- No new `kc` command, secret store, auth manager, or file-write guarantee was
  added. KeyCLI does not write HostLink key files or configure sshd/keys/scopes.
- Verification: `bash verify.sh --suite docs` **PASS**. Source/docs only; no
  real-device HostLink acceptance.

## 2026-12-10 — Remote derivation broker (`kc serve` / `kc derive`)

- New surface for "use a local secret from another host without moving it":
  `kc serve` answers one question — the HMAC-SHA256 of an owner-declared purpose —
  and has no value-read route. Contract: [derive-broker-v1](docs/contracts/derive-broker-v1.md),
  guide: [remote-derive](docs/guides/remote-derive.md).
- Purposes live in `~/.config/kc/config.toml` (`[derive."name"] key/material`), so the
  caller never chooses the key name or the message and cannot use the broker as a
  chosen-message HMAC oracle. `material` holds fixed bytes (TOML `\u0000` is fine).
- Boundaries: loopback bind by default, non-loopback refused without `--tls-cert`/`--tls-key`,
  per-run bearer token in a `0600` file (never printed, removed on exit, leftover file
  fails startup), `--purpose` allowlist (max 16), `--ttl` capped at 1h, 2 KiB body,
  `Origin` must be loopback, unknown routes 404, every refusal final. Audit keeps
  `command/name/outcome/reason` only.
- Client: `kc derive --purpose ... --url ...` (or `KC_SERVE_URL`); the token file must be
  `0600`. Refusals map to the existing exit contract (5 denied, 2 not found, 3 blocked).
- Verification: `go test -tags=kc_testhooks ./...` **PASS**, `verify.sh --suite policy`
  **PASS**, `check-docs.py` 0 issues. Cross-process smoke with an isolated `HOME`
  (env backend, temporary key, real `kc serve` + `kc derive`): derived value matched an
  independent HMAC, 401/403/404 as designed, token file `0600` and removed on SIGTERM,
  audit lines carry no values. Prior-art note:
  [2026-12-10 remote derive prior art](docs/reviews/2026-12-10-remote-derive-broker-prior-art.md).
- **NOT VERIFIED**: use from a cloud agent session or across hosts, and any proxy/tunnel
  path. The owner's real Keychain and the MockTimer HMAC key were not used.

## 2026-12-06 — Multi-account login broker + real provider acceptance

- **#160**: Approval keys `HOST`/`HOST#ACCOUNT`, `--account` (login · status · revoke · approve),
  `account` in `sites --json`. Labels are keycli-internal values and are not sent to the site.
  Re-approving the same credential · origin can add only `otp_path` without `--force`.
- **#161**: Split OTP input (Cloudflare) drops `Input.insertText`. OTP is entered as
  per-character key events. 6/6 filled confirmed on the real Cloudflare 2FA step.
- **#162**: Naver `name=id` · Korean label detection, recognizes Google `/challenge/pk`
  as a passkey step, extended `otp_path` so it can also reveal password fields, Turnstile
  re-check immediately after a failed submit (0.5s). Added the Google path to the guide catalog.
- **Real verification scope (author's record)**: For Cloudflare there is a case completed with TOTP
  and a case completed after human handoff. For Google there is a case that moved from the passkey
  screen to the password step and completed, and a case that did not complete. Full Naver login
  completion was not confirmed. Per-account results are not published in public docs.
- **Installed build (author's record)**: `v0.8.0-247-g76c9e90`.
- **NOT VERIFIED**: unfinished Google · Naver cases, other Chrome/host. The confirmations above do not mean acceptance for every account.
  mocktimer24 2FA, two Naver accounts, other Chrome/host.

## 2026-12-06 — kc login CDP endpoint resolution + installed build update

- **#154**: `kc login --cdp` accepts a loopback DevTools HTTP endpoint
  (`http://127.0.0.1:9222`). It proceeds only when `/json/list` yields **exactly one**
  page belonging to an approved registrable domain; with 0 or two or more it lists
  only candidates and exits with 64. The ws URL returned by the endpoint also
  passes the loopback page validation again. `kc login status` uses the same format.
- **Installed build swap**: `~/.local/bin/kc` `v0.8.0-107-g919685d` →
  `v0.8.0-229-g398de0d` (`scripts/lifecycle.sh build-dev --install`). The previous
  build was kept at `~/.local/libexec/kc-rollback/kc-v0.8.0-107-g919685d`
  (sha256 `eaf79a0b…`). The previous installed build had no `kc login`.
- **Real Chrome 158 smoke**: with a synthetic login page + isolated HOME/KC_CONFIG +
  throwaway profile, ran `--cdp http://127.0.0.1:9333` and got `ok`, then confirmed
  `kc login status` `signed_in` twice in a row. `[guard]
  window_onscreen=False`. Evidence:
  `_management/evidence/keycli/2026-12-06-login-endpoint-smoke`.
- **Cookie · session ownership**: the store is the browser profile (owned by browser-console).
  keycli does not read, write or export cookies, and expiry is handled only by
  observing `kc login status`. Stated in [agent-login-v1.md](docs/contracts/agent-login-v1.md).
  Approval belongs to keycli config, and account determination belongs to the observation skill.
- **NOT VERIFIED**: real provider login, other Chrome versions, 2FA · passkey flows.

## 2026-12-06 — Open PR re-audit (roadmap G1)

Re-queried the 20 open PRs against `main` `8d0edf5` and compared each PR's changed blobs
with current `main`. All were Drafts and none were Ready.

- **Closed after confirming exact replacement**: **#71** Draft queue prevention is replaced
  within the scope where the current `test.yml` does not assign jobs to Draft events
  (`workflow_dispatch`/main conditions in `isolated-source`). However, `cancel-in-progress: false`
  does not cancel an in-progress previous revision, so "exact replacement" covers the
  **Draft auto-assignment prevention** scope only.
  **#70** the Flip3 pinned HEAD path was replaced by the self-hosted execution halt and the
  Infra #529 ownership policy. **#45** `ci_guard.go` was removed along with the file when the
  CLI groups were split, so there is no format fix to keep.
- **Merged after rebase**: **#90** modified `verify.sh --suite release` to run the host
  architecture's Linux binary (arm64/amd64) — the problem where `--suite all` failed on an
  ARM64 runner because it executed amd64. **#89** atomically creates new `kc import` names with
  `SetIfAbsent` — a name created by a concurrent writer between the pre-list check and the write
  is not overwritten. During the rebase, the CSV importer and `secretmeta.Preserve` metadata
  preservation that `main` had landed first were kept, and atomic creation was applied only to
  new names. Both PRs were merged after required `verify` succeeded (`bd64d9d`, `d146e26`).
  **Merging is not path acceptance**:
  - `verify.yml` runs unit/docs/policy and the ARM64 cross build, but does not run the
    changed `run_release`'s ARM64 `verify-mcp-binary.sh`. `verify.sh --suite release` for the
    same candidate on native ARM64 Linux is **NOT VERIFIED**.
  - #89 writes new names to the file store and `--force` existing names to `Resolver.Set`
    (first writable backend). In a configuration with mixed backends, a single import can split
    across two stores, `createImports` diagnoses I/O · lock failures as "concurrent creation",
    and among inputs that normalize to the same name one disappears in the fresh map.
    All three items are left as follow-up fixes.
- **Remaining 15 Drafts**: #25 · #29 · #46 · #59 · #61 · #62 · #63 · #83 · #86 · #88 · #91 · #95 ·
  #101 · #106 · #42. These are not single-file fixes but the v0.9/v0.10 provider · hostbridge
  feature family (e.g. adding the Cloudflare token expiry argument in #63 changes a function
  signature), or documents requiring a policy-adoption decision (#42 bumps only `source_commit`
  and drifts from the lock hash). Each stays Draft/HOLD until the corresponding main is
  reconstructed and verified.
- Verification: both merged PRs had local PASS for `./verify.sh --suite unit|docs|policy` +
  required `verify` PASS. `isolated-source` was SKIPPED. The ARM64 release smoke above and
  #89's mixed-backend path were not run.

## 2026-12-05 — Architecture audit follow-ups (#122–#126)

- Audit record: [reviews/2026-12-05-architecture-audit.md](docs/reviews/2026-12-05-architecture-audit.md)
- **#122** `fix(file)`: stores new values as `value_b64` and compatibly reads the existing `value`
  text. Removed the non-UTF-8 DER corruption class ([ADR 0007](docs/decisions/0007-file-store-opaque-bytes.md)).
- **#123** `fix(state)`: applies `internal/statefile`'s temp+fsync+rename+sidecar flock to
  `config.Save`, `passkey.Save`, `otpstate.Save` ([ADR 0008](docs/decisions/0008-atomic-state-writes.md)).
- **#124** `fix(passkey)`: keeps the maximum so the stored signCount does not regress even with
  out-of-order writes from concurrent logins.
- **#125** `refactor`: extracting `internal/site` removes the `passkey → login` dependency, and
  `secretmeta` takes `*resolve.Resolver` instead of `*app.App`.
- **#126** `docs`: PR verification evidence template, derived secret name policy
  ([ADR 0009](docs/decisions/0009-derived-secret-policy.md)), architecture.md
  rewrite, README network sentence correction, audit record.
- **#127** `refactor(resolve)`: removes the Resolver's concrete backend type switch via
  `backend.SourceProvider`/`SourceNamer` and adds `Link.GetWithSource`.
- **#128** `test`: adds `cdp.ValidateURL` · `secretmeta` merge tests,
  removes unused `middleware.Item`.
- **#130** `ci`: adds a GitHub-hosted `verify` job (gofmt · vet · unit · Linux ARM64 build)
  and designates it as a required check on `main`. `isolated-source` stays skipped.
- **#131** `refactor(cli)`: splits delivery/auth into `internal/cli/deliverycmd`,
  moves rotation into `internal/cli/rotationcmd`, and moves the shared error types to
  `internal/cli/cliutil`.
- **#132** `fix(logs)`: rotates login/passkey/audit logs from 5MiB to `.1` with
  `internal/logfile`. Inlines `networkSkip`, adds an `Interactive`
  indicator to `plugin list`, and adds doctor/interactive tests.
- **#134** `fix(config)`: `config.Update` re-reads the current file inside the write lock and
  merges. Concurrent approvals do not overwrite each other.
- **#135** `refactor(resolve)`: removes the concrete type of `FileStore()` via
  `backend.TransferStore`, and `middleware` reuses `config.CanonicalName`.
- **#136** `fix(config)`: with `config.ErrNoChange`, a no-change `setup-git` re-run does not
  rewrite the user TOML (comments · unmodeled fields).
- **#137** `fix(logfile)`: changes rotation to a single `os.Rename` so a failure preserves both
  the current log and the previous archive.
- **#138** `test(cli)`: pins the regression that rotation does not open the secret store during
  real `newRoot` assembly.
- **#139** `ci(verify)`: the required `verify` runs the docs/policy/unit scope of the existing
  isolated-source gate plus macOS cross-vet and the Linux ARM64 build.
  Includes a grep fallback for runners without `rg`.
- **#140** `refactor(cli)`: splits plugin/MCP commands into `plugincmd`/`mcpcmd`.
- **#141** `refactor(cli)`: splits `get/set/ls/rm/cp/exec` into `secretcmd` and
  moves `readCtx` · clipboard · OTP derivation to `cliutil`/`cliputil`/`otputil`.
- Verification: `go test -tags=kc_testhooks ./...`, `./verify.sh --suite
  unit|docs|policy`, `GOOS=darwin` vet, `GOOS=linux GOARCH=arm64 go build ./...`.
  From #139 on, the required `verify` runs this whole scope. The `verify` success of
  earlier PRs is limited to the narrower check scope of that time. The `main` check of the
  merge commit `43289351` for #139 was cancelled, and the full scope passed on the follow-up
  `main` `e39ea8b8`.
- **#143** `feat(logs)`: extends log retention to two generations `.1` · `.2` and
  lets `AppendLineKeep` specify the number of retained files.
- **#144** `test(coverage)`: makes `interactive` prompts reader/writer-injectable to test
  parsing, and splits viewport · render · copy · list logic for coverage.
  Adds `login` step 2 (cross-origin/timeout/otp failure) · result · origin rules and `site`
  origin tests. interactive 12→34.9%, login 74.2→78.9%,
  site 0→86.5%. `PromptChoice` also fixed piped multi-input loss by reusing a single
  buffered reader.
- **#145** `fix(logfile)`: corrects the rotation guarantee to "the active log is always
  preserved, the archive set may progress partially", and adds a second rename failure
  injection test and a `keep=1` existing `.2` retention test.
- **#146** `test(interactive)`: splits the `RunManager` · `PickSecret` key loops into
  `managerState`/`pickerState` + pure `handleManagerKey`/`handlePickerKey`.
  Tests movement · paging · filter input · shortcuts · state init/retain ordering,
  interactive 34.9→51.0%. The TTY I/O shell itself is still a split target.
- **#147** `refactor(interactive)`: binds the wizard's name→select→value/memo→expiry
  prompts to a single `promptSession` (single buffered reader), removing the piped
  multi-input loss boundary. Makes clipboard · password input injectable and tested
  `runSetWizard` through a pipe. The boundary where the required name prompt retried
  forever on closed input (EOF) now stops with `ErrCanceled`, and `kc set` treats
  cancellation as a normal exit. interactive 51.0→63.5%.
- **#148** `test(interactive)`: splits the `RunManager`/`PickSecret` loops to take a `console`
  interface (terminal detection · raw mode · size · key read · write).
  Tests select · copy · filter · clear · exit · cancel · read error · raw error on the
  real loop path with a script console, interactive 64.1→80.3%. Real TTY rendering and
  `PromptPassword` remain NOT VERIFIED.
- **#149** `test(interactive)`: splits the detail view's metadata load · header · value
  mask/reveal render into pure functions, and lets `PromptPassword` take an injected
  terminal reader. interactive 80.3→83.1%. The remaining 0% is only the real
  terminal wrapper and the interactive shell of `viewSecretDetails`.
- **#150** `test(cli)`: adds root contract smoke for secret commands. Confirms, from real
  root assembly, command registration/help, `get --no-newline`, `ls --json`/`--all`,
  and that agent policy deny leads to exit 5 with no stdout exposure.
- **Audit P2 resolved**: there are no production `config.Save` callers (group commands all
  use `Update`, `Save` is test-seed only).
- **PTY smoke (2026-12-06, `main` `32eb964`, macOS, synthetic · isolated HOME)**:
  ran the following with the real binary in a `script` pty and all exited 0.
  This is a single author run and is not independent re-execution evidence.
  - Manager: open/exit, cursor hide/show and clear were recorded in the real pty.
  - Detail view: with default masking the synthetic value is not in the output.
  - Wizard secure input: `PromptPassword` reads without echo and is stored · retrieved.
    `kc get wizarddemo` printing the synthetic value after saving was the intended success condition.
  - `kc get` with no-argument selection: prints the selected synthetic value to stdout (intended behavior).
  - Delete: disappears from the list after the confirmation prompt.
  `PATH` was emptied to avoid clipboard reads, and only temporary
  directories were used for `HOME`/`KC_CONFIG`.
- **Real terminal acceptance (2026-12-06, `main` `1606c36`)**: performed `kc get` selection,
  manager detail masking, wizard secure input (no echo) · save · retrieval, and
  delete confirmation in Terminal.app and recorded 4/4 PASS. The receipt is
  `native-acceptance.receipt.v2` VALID (original SHA-256
  `6f32f3c98856791d43ffb74c29f56dc50f93bac71d54b3fe8b44290726e85222`).
  This VALID and 4/4 are an author execution report, not independent acceptance. The original · logs · captures are
  kept as host evidence outside the repository. `production_config` is
  false (isolated HOME, clipboard reads disabled via `allow_test_hooks`).
- **Remaining**: the clipboard path, independent re-execution and other terminal emulators are
  `not_proven`. The audit P3 manual real-terminal check items are closed within the Terminal.app
  4-case scope.
- **NOT VERIFIED**: real provider (GitHub etc.) browser login, Safari/iPhone,
  Credential Provider, and macOS physical-device acceptance are outside this change's scope.

## 2026-12-05 — Passkey P1 + 2FA P2, real Chrome verification

- **Passkey P1** (#116, #117): `internal/cdp` (minimal CDP), `internal/passkey`
  (model · storage · approval · `Authorize` · virtual authenticator · runner),
  `kc passkey register|login|approve|list|remove`. PKCS#8 keys go to the secret backend and
  metadata to `~/.kc/passkeys.json` (0600). Re-checks the approved origin, COSE public-key
  binding, monotonically increasing signCount, suspect handling, and blocks on failure.
- **2FA P2** (#118): `internal/totp` (RFC 4226/6238, Steam Guard), `internal/otpstate`
  (0600, temp+rename, flock), `kc otp`, `cp --otp`, `exec --otp`, `login` OTP.
  `--fresh` reuse blocking, Steam secret is Base64 only, state keys are canonical lowercase.
- **Real Chrome verification** (#119): on headless Chrome 158 + local RP (`localhost`),
  register→reload→assertion **PASS** (`KC_CHROME_SMOKE=1`, CI skips). During this, found and
  fixed a mismatch where Chrome CDP exchanges `credentialId` in standard Base64 (padded) while
  the metadata assumed base64url (the immediately previous main `28ba2f5` rejected such rows in
  `Load` and could not re-read the registration result). `Load` · `Upsert` · `Save`
  normalize the notation, accept strict Base64 only, and suspect/signCount comparison also
  checks `rp_id`.
- **Found and fixed**: during real CLI acceptance, the file backend stored the secret as a
  JSON string, replacing the non-UTF-8 bytes of the PKCS#8 DER with U+FFFD, and the registered key
  broke at login with `private_key_invalid`. Now the private key is stored as base64 text and
  decoded on read (safe for both keychain and file). The unit tests used a memory fake and could
  not catch this path; it surfaced in real Chrome acceptance.
- **Real external site acceptance**: on the public practice site
  `practicetestautomation.com` (documented test account, not a personal account) with
  real HTTPS + browser-console Chrome, confirmed `kc login` **`ok`**,
  navigation to `/logged-in-successfully/`, and `kc login status` **`signed_in`**.
  Because this page submits via a button handler with no `<form>`, the submit script was
  hardened so that when there is no form it clicks only the button with the exact submit
  label in the password field's nearest container. It does not click SSO (`Continue with Google`) or
  page-level cookie banners.
- **Decision**: defer P2 Touch ID (no Developer ID/App ID, CDP requires key export).
  Keep the P1 approval gate as the everyday path, and separate P3 Credential Provider as a
  means for people to use directly in Safari/Chrome.
- Verification: full `go test -tags=kc_testhooks ./...`, `-race` (otpstate/totp/cli),
  `verify.sh --suite docs|policy`, Linux build, real Chrome local RP **PASS**.
- **NOT VERIFIED**: real provider (GitHub etc.) registration · login, full Linux CI suite,
  Safari/iPhone, Credential Provider.

## 2026-12-05 — 1Password CSV migration wrap-up (`--report`)

Wrapped up the 1Password replacement path from P1 (#108).

- `kc import --report` writes count-only JSON to stdout: `rows`, `imported`,
  `skipped{archived,no_password,verification_codes}`, `otp{stored,not_stored}`,
  `renamed`, `conflicts`. It does not include names · URLs · values, and `--dry-run --report` also works.
- Pinned the real 1Password 8 export header order (`Title,Url,Username,Password,OTP,Favorite,
  Archived,Tags,Notes`) as a synthetic fixture (`internal/opcsv/testdata/1password8-export.csv`).
  It includes commas inside quotes · multi-line Notes · leading/trailing spaces in the password · archived · Korean titles.
- Documented in the contract · guide that the folder/vault structure is not in the CSV, and that
  Tags · Favorite are read only and not stored.
- Verification: `go test -tags=kc_testhooks ./internal/cli ./internal/opcsv` **PASS**,
  `verify.sh --suite docs` · `policy` **PASS**. Verification against a real user 1Password export
  file is **NOT VERIFIED** (the fixture uses synthetic values).

## 2026-12-05 — Agent browser login P2 (result verdict · session status · iframe)

Follow-up to P1 (#108). `kc login` determines a verdict after submit, and `kc login status`
reports session state without reading credentials. Supports same-origin iframe forms.

- Result verdict: `ok` (session shown + URL change), `rejected` (visible error alert, exit 1),
  otherwise `filled` + `reason` (`login_unconfirmed`/`still_on_form`).
  `--outcome-wait` (default 2s). Error text is evaluated as booleans only inside the browser and
  is not left in output · logs.
- `kc login status --site --cdp [--json]`:
  `signed_in|signed_out|mfa_prompt|captcha|unknown`. No input · click · submit,
  no credential access. Audit is the `login.status` event.
- iframe: searches fields in top + same-origin frames (depth 3). Cross-origin iframes are
  not inspected and are handed off with `needs_user:iframe_cross_origin`. Submission order is
  form submit control click → `requestSubmit` → `Enter` (confirmed in real Chrome that using
  `Enter` alone routes the iframe form submission to the top document).
- Verification: `go test -tags=kc_testhooks ./internal/login ./internal/cli` **PASS**,
  `verify.sh --suite docs` · `policy` **PASS**, and on headless Chrome 158 + a local synthetic
  server (same-origin iframe login → 303 → sign-out link) `kc login` **`ok`**,
  the server received the POST, `login status` **`signed_in`**, 0 values in `~/.kc/login.log`.
  Real provider site login is **NOT VERIFIED**.
- Contracts · guides: [agent-login-v1.md](docs/contracts/agent-login-v1.md),
  [agent-login.md](docs/guides/agent-login.md), [cli.md](docs/contracts/cli.md).

## 2026-12-05 — Agent browser login P1 (Chrome CDP)

User decision (2026-12-05): **Chrome CDP first**, **human approval once per site +
autonomous allowlist after approval**. Apple Passwords keeps human-facing autofill and only does
CSV round trips with keycli. 1Password is a **replacement target** — no `op`/SDK/Connect
integration is built, and migration is reviewed only through the 1Password CSV export → keycli
import path (header mapping not implemented).

- Added: `internal/login` (site/allowlist, registrable-domain origin validation,
  minimal CDP client, input sequence, 2-step OTP, `filled`/`needs_user` states,
  `~/.kc/login.log` JSONL audit), `internal/cli/login.go`
  (`kc login`, `approve`, `revoke`, `sites`), config `[login."HOST"]`.
- Safety boundary: `--cdp` is loopback `devtools/page` only. Origin is verified against the
  browser's actual `location.href` (https · exact match with the approved origin · standard port).
  Agent-provided input URLs are not trusted. Missing CAPTCHA/passkey/OTP seed is
  `needs_user` (exit 3), policy denial is `denied` (5). Values · OTP codes · page text are
  not left in stdout/logs/argv. `filled` means submit completed and is not a login success verdict.
- Approval: `kc login approve HOST --credential NAME` (requires a TTY, `--yes` is for user
  scripts). `auto=false` re-approves on every run. The approval gate is a guardrail, not a
  security boundary.
- 1Password replacement: `internal/opcsv` (accepts Title/Url|Website/Username/Password/OTP|OTPAuth/
  One-Time Password/Favorite/Archived/Tags/Notes headers) + `kc import
  --format 1password-csv`. `--keep-otp` is on by default for this format, archived is excluded
  by default, Notes is not kept by default. `internal/cli/import_1password_test.go` PASS.
- Verification: `go test -tags=kc_testhooks ./...` **PASS** (Go 1.27.3, macOS; fill · OTP ·
  origin denial · CAPTCHA · passkey · missing OTP · value non-exposure with a fake CDP
  server), `verify.sh --suite docs` · `policy` **PASS**, `GOOS=linux GOARCH=amd64|arm64
  go build ./...` **PASS**, `GOTOOLCHAIN=go1.22.12 go build ./...` **PASS**.
  A test binary built with Go 1.22 cannot run on this macOS with `dyld: missing LC_UUID`
  (existing environment issue, not the code). The `kc audit` path uses the existing middleware
  unchanged.
- Real Chrome smoke **PASS** (headless Chrome + local synthetic login form): `kc login`
  returned `filled`, the server received the `username=octocat&password=…` POST, and there were
  no values in `~/.kc/login.log`. Fixed the initial origin validation failure on the delayed
  `about:blank` load with `waitForDocument`/`waitForFields` and added a regression test.
- Review follow-ups: enforced **exact match** of the approved origin (rejects subdomains · other ports),
  origin re-check immediately before the password (including forms without a username), the
  `--force` requirement for re-approval and preservation of `auto=false`, preservation of
  1Password password/OTP whitespace, and removal of the dead `window.top` check (states clearly
  that iframes are unsupported). Fixed the `docs/contracts/cli.md` table · stale descriptions.
- Branch: `feat/agent-login-cdp-20261205` (6 local commits: feat login, feat import,
  docs, late-document fix, review hardening, docs record). Working tree clean.
  **Merged into `main` as PR #108** (`23eda48`, 32 files, `+3097 / −29`). The branch
  description above is the state at authoring time before the merge; what remains is not code but the
  acceptance verification below.
- Residual acceptance after merge: real provider smoke (throwaway account + user approval), Linux CI
  `verify.sh --suite all`, verification against a real 1Password export file, `browser-console`
  reinstall confirmation (after workspace-infra #1369 merges).
- **NOT VERIFIED**: real provider site login (needs a throwaway account), Linux CI `verify.sh --suite all`,
  Safari 27 MCP, computer-use (AX) adapter, 1Password integration (a non-goal as a replacement target),
  Apple Passwords
  direct read (BLOCKED: Data Protection keychain/signing/helper constraints), passkey automation
  (BLOCKED). Provider site smoke is done only with a throwaway account and after user approval.
- Research · contracts · guides: [research](docs/reviews/2026-12-05-agent-login-research.md),
  [agent-login-v1](docs/contracts/agent-login-v1.md),
  [guide](docs/guides/agent-login.md).

## 2026-11-26 — Secret kinds (`kind`) and one-time codes (S2)

Added a **kind** to secrets: `kc set --kind login|token|key|otp|note`, and
`--url` · `--username` only with `--kind login`. `kind` · `url` · `username` are
stored only in the file store and appear in `kc ls --json` **only when a value exists**
(backward-compatible addition to schema v1). Unclassified
items omit the fields exactly as before.

- Apple CSV round trips improved: import stores `kind=login` · `url` · `username` as dedicated
  fields (previously a note string), and export fills the URL · Username cells from those fields.
  `--keep-otp` stores as `kind=otp` `NAME.otp`, and merges into the `OTPAuth`
  cell of the `NAME` row on export. Unpaired seeds are reported as a count without a name.
- **One-time codes (S2)**: added `internal/totp` (RFC 6238, SHA1/256/512, 6–8 digits, rejects HOTP) and
  added `kc otp NAME [--stdout] [--at RFC3339]` · `kc cp NAME --otp` ·
  `kc exec --otp NAME -- CMD`. `kc otp` prints **only when stdout is a TTY** and
  requires `--stdout` for pipes (a different choice from `op item get --otp`). The default
  full injection of `kc exec` skips `kind=otp` items — so the seed does not leak into the child env.
- Error messages do not repeat the seed, and `totp.Config` has redacted `String`/`GoString`.
- Metadata merging happens in the CLI (`internal/secretmeta`), and the baseline record is
  the one the **write backend** has (not a read-only backend like env that masks the name earlier).
  The file store uses the received values as-is. Re-saving the same name without flags (replace)
  preserves `kind` · `url` · `username`, and an explicitly empty value such as
  `--url ""` deletes it. `--kind none` reverts to unclassified. Changing to a
  non-`login` kind deletes `url` · `username`. age restore · the wizard also preserve the existing classification.
- `kind=otp` skips provider verification on both new save and replace (the seed is not sent to an external API).
- Specifying only the seed, as in `kc export NAME.otp --format csv`, does not write a 0-row CSV as
  success; it fails and points to the paired login name.
- S3 (`--watch`, QR re-display, autofill) was not built; the reason and re-review conditions are
  left in the [plan](docs/planning/keycli-otp-s3-watch-20261126.md).
- Contracts · guides: [cli.md](docs/contracts/cli.md), [transfer.md](docs/contracts/transfer.md),
  [apple-passwords-csv.md](docs/guides/apple-passwords-csv.md),
  [one-time-codes.md](docs/guides/one-time-codes.md).
- **Merge · installed build (2026-11-28)**: merged as PR #103 → main `27e992b` and PR #104 → main `d98c459`,
  and both remote branches were deleted. `~/.local/bin/kc` is
  `v0.8.0-105-gd98c459` rebuilt from the merged main (go1.22.12, `CGO_ENABLED=0`). The two
  pre-swap binaries (`v0.10.0(352e12d)`, `v0.8.0-101-g7b65707`) are in `~/.local/share/keycli-backups/`.
  Confirmed that the `~/.kc/store.age` hash · mtime are identical before and after the swap.
- Verification: `internal/totp` RFC vectors · parser **PASS**, `internal/cli` **PASS**,
  `internal/integration` kind/CSV round trip/`otp`/`exec --otp`/`cp --otp` **PASS** (synthetic values).
  `verify.sh --suite docs` · `policy` **PASS**. `--suite unit` cannot run on this macOS because a
  cgo dynamic binary built with Go 1.22 dies with `dyld: missing LC_UUID` — reproduced with a
  minimal program containing only `import "net"`, and Go 1.27 is fine, so it was confirmed as an
  environment issue. Runs used local Go; gofmt · vet were checked with 1.22.
- On merged exact source `d98c459`, `go test -tags=kc_testhooks ./...`, `verify.sh --suite docs` · `policy`,
  and `gofmt` · `go vet` **PASS**. `scripts/mac-smoke.sh` also
  **PASS** against the real login keychain (test item create · read twice · rebuild read · `ls --json` · `cp` ·
  ai-core read-only · `kc.age` round trip · `kc link` · `setup-git` · sandbox exit 3, 0 leftovers after cleanup).
- Additional measurements: compared TOTP against an independent Python implementation across 218 cases (0 mismatches),
  the real pty/pipe TTY boundary, submitted codes to an independent TOTP verifier (200) · rejected wrong codes (401) · seed not
  injected, and set/get/replace/ls/rm on the real login keychain. For the macOS Passwords app, confirmed up to the
  import guidance · file panel, but the actual import was **BLOCKED** by session interference
  (user vault unchanged). Real provider login · autofill:
  **NOT VERIFIED**.

## 2026-11-26 — Apple Passwords CSV bidirectional

Added `kc export --format csv --output-file F --allow-plaintext` and
`kc import --format csv [--input-file F] --allow-plaintext [--dry-run] [--keep-otp]`.
Rationale: the Passwords app only offers CSV import and has no CLI · scripting interface
(`sdef` -192), so only file paths are possible. The format is `Title,URL,Username,Password,Notes,OTPAuth`
and Apple writes verification codes as `otpauth://totp?secret=…` without a label. The standard
`encoding/csv` changes CRLF inside quoted fields to LF and drops a lone `\r` in CRLF output mode,
changing the bytes, so a preserving codec was placed in `internal/applecsv`.

- Plaintext output is `0600` · `O_EXCL` · no stdout, and refused without `--allow-plaintext`.
- Import does not overwrite an existing name without `--force`, and skips rows without a password.
- `OTPAuth` is not kept by default (the note field is readable via `ls --json`, so the seed is not put in),
  with `--keep-otp` it becomes a `NAME.otp` secret.
- Contracts · guides: [cli.md](docs/contracts/cli.md), [transfer.md](docs/contracts/transfer.md),
  [apple-passwords-csv.md](docs/guides/apple-passwords-csv.md).
- Linux CI: codec · CLI guard · round trip **PASS** (synthetic values). Real Passwords app import · autofill ·
  Touch ID prompt are **NOT VERIFIED**.

## 2026-11-21 — GitCoord owner signing key custody

Generated an Ed25519 key for GitCoord owner attestation and stored it with `kc set
gitcoord_owner_ed25519` (file `~/.config/gitcoord-owner/ed25519.pem`,
`0600`). Key id `owner-camem2442-gitcoord-2026-11`, public key fingerprint
`sha256:2cf5ae70…`. Its only use is signing for `workspace-infra/tooling/gitcoord_owner_attestation.py`,
and it is not an API token · SSH key. [The custody record](docs/reviews/2026-11-21-gitcoord-owner-signing-key.md)
is canonical for where it is and how it is used.
An Apple Passwords (iCloud) copy was also created on 2026-11-21 via CSV import —
item `GitCoord owner attestation key`, username
`owner-camem2442-gitcoord-2026-11`, PEM in the notes. The import CSV was deleted immediately
afterward, and since the app has no CLI/scripting interface, later reads can only be done by a person.

## 2026-11-16 — Current plan canonical record · PR audit

Current main `2897465f` integrates v0.10 **source only** via #69, and both jobs of the
[post-merge CI](https://github.com/camem2442/keycli/actions/runs/43695782808) succeeded. The official release and Mac install pin remain v0.8.0.
Compared the blobs of 13 open PRs with the 531 paths in main to separate duplicates, historical verification and
independent changes. For current implementation gaps and G1–G6 dependencies see [the 2026-11-16 canonical record](docs/planning/keycli-current-roadmap-2026-11-16.md). The original records from 2026-11-15 and earlier below are preserved unchanged. No operational effect/installation/CI dispatch.

## 2026-11-15 — PR #69 source integration · R0 start regression fix

The user approved merging the #69 source and confirming the synthetic integration of the two-repository main combination.
After Ready, fixed the `Lstat` error variable shadowing in `cmd/kc-gateway-r0/main.go` found by Bugbot.
It was a problem where even valid new output was always rejected, and subprocess start checks were added on five paths.
Reproduced the valid-path failure on Linux ARM64 with the original `c2ffd8a3` + the new tests. The fix · exact HEAD CI · post-merge result are
owned by [PR #69](https://github.com/camem2442/keycli/pull/69) and the host evidence
`_management/evidence/keycli-pr69-main-integration-20261115/`.
Waiting for tests or not running them is not success. This fix is not operational acceptance or a release, and the
real Keychain/provider · install pin · M4.6 activation · deletion of existing PRs/branches are out of scope.

## 2026-11-10 — v0.9/v0.10 source landing candidate (MERGE_HOLD)

Reconstructed candidate Tree `ee735340` (`landing/keycli-v010-source-history-20261110` @ `80bdd82b`, 22 commits)
from only the unique changes of Draft PRs #47–#63 (excluding verification-only #54/#57/#61).
Based on `main 4c972d98` and is **code-equivalent** to #61 CI Run `42787409731` (Go 1.22.12 linux/amd64,
`verify.sh --suite all`, 37 pkg ok). The only difference is
1 file, `docs/guides/credential-rotation-lifecycle.md`, where the candidate preserves #56's K10-04R section.
`internal/rotation` (K10) is not yet wired into the CLI, so the only user-facing changes are
`kc delivery plan|status`, `kc auth probe` (offline).

- Details · reproduction: [source landing evidence](docs/reviews/2026-11-10-v010-source-landing/README.md)
- Verdict: `SOURCE_PARITY=PASS(1 doc drift)` · `INTEGRATION_CI=REUSED_VERIFIED(code equivalent)` ·
  `MAIN_LANDING=CANDIDATE_READY` · `TRUSTED_HOST=SOURCE_PARTIAL` ·
  `PROVIDER_LIVE=NOT_VERIFIED` · `RELEASE=BLOCKED`
- Blockers: PR create · merge · tag permissions (user decision), mac-smoke not run, WI-KC-02 not implemented
- Actual external effects of this work: push/PR/merge/tag 0, provider mutation 0, Keychain · `~/.kc` changes 0
## 2026-11-08 — Policy · transport layer closeout

Closed `deny`, denial reasons, `policy show|validate`, the Cursor Cloud allowlist pilot, alias real PUT, `kc push cloudflare`, and import overwrite refusal via PR #30–#39. The summary and NOT VERIFIED list are owned by the [closeout document](docs/reviews/2026-11-08-policy-lifecycle-closeout.md). Next are P5 (verification integration) and P6 (v0.8.0 proposal).

## 2026-11-08 — policy deny + live enforcement verification

Added `[policy.agent.*] deny = [...]` (PR #30, `b69c3b6`). The Cursor Cloud single-VM pilot with release `v0.7.2` is an **allowlist contract PASS** (A/B/C = 0/5/2, child execution only when allowed, synthetic secrets only) — [receipt](docs/reviews/2026-11-08-kc-cursor-cloud-p3-01.md). `policy_digest` reproduction · `pin_match` · the `deny` feature · real provider credentials are **NOT VERIFIED**. `deny` is evaluated before `allow`, an invalid glob is explicitly rejected in every command except the diagnostic commands (`doctor`/`policy`/`rules`) (PR #32) and also fails closed at the evaluation stage. Confirmed allow · deny · error on the four paths `get`/`exec`/`ls`/`policy check` with synthetic probes against the Mac local `cursor` ([verification](docs/reviews/2026-11-08-policy-deny-live-enforcement.md)). Multi-agent simultaneous enforcement · Cloud Agent · the `kc push` path are **NOT VERIFIED**, and this policy is a **mistake-prevention guardrail**, not a security boundary. Added `kc policy show` (applied rules · source · enforcement) and `kc policy validate` (pre-validation of all patterns). Real PUT via the Cursor Cloud alias → list → DELETE round trip is **COMPLETE** with synthetic values ([receipt](docs/reviews/2026-11-08-kc-p4-cursor-alias-put.md)); `--repos` scope · conflicts · limits · GUI injection are **NOT VERIFIED**. `kc push cloudflare` is **COMPLETE** including real PUT to a one-off Worker and deletion ([receipt](docs/reviews/2026-11-08-kc-p4-cloudflare-push.md)); scope · limits · rollback are **NOT VERIFIED**. An Editor token cannot delete itself, so it must be revoked by the issuing party. Expiry · rotation · cleanup ownership are fixed in the [document](docs/reviews/2026-11-08-credential-lifecycle-ownership.md), and an unguarded `kc import` **rejects** overwriting an existing name (requires `--force`) and leaves a no-expiry warning. Automatic renewal · global sweeps are non-goals.

## 2026-10-26 — Common policy adoption

Explicitly updated the policy lock to `652dec3c`. See [semantic differences · verification scope](docs/reviews/2026-10-26-workspace-policy-adoption.md). This is a local documentation change separate from product/operational acceptance. NEXT CONTEXT: keep the existing product work boundary and decide the next scope.

## Product Goal

See [README.md](README.md).

## Current Work Goal

**v0.8.0 release scope redefinition (2026-11-08):** v0.8.0 is not an operational acceptance release for every agent but a **common auth CLI stabilization release**. The release blocking conditions (exact-source Linux CI · published asset checksums · real-binary synthetic smoke · rollback) and the follow-up **consumer adoption conditions** (per-agent 1 turn · Mac GUI/Keychain · provider transmission) were separated into the [v0.8.0 release gate](docs/planning/v080-release-gate.md). The conditions in the previous roadmap §4.E were marked as replaced rather than deleted, and the current state of the consumer conditions (NOT VERIFIED/PARTIAL) is unchanged.

**v0.8.0 release: COMPLETE** (release gate scope only, [evidence](docs/planning/v080-release-evidence.md)) — tag `v0.8.0` → `ad30607`, Linux CI · published checksums · Mac `kc-darwin-arm64` synthetic smoke PASS. Only the Mac `~/.local/bin/kc` path was switched to v0.8.0, and the previous build is preserved in `~/.local/libexec/kc-rollback/`. Local install pin `v0.8.0`, Cloud pin `v0.7.2` kept. The first consumer pilot is Cursor local (highest usage in the audit log): wallet credentials added to the agent deny, deny/missing/allow synthetic confirmation PASS. Next: a receipt for one real Cursor work turn, scope reduction of the operational effect token (after the CF cutover ends), and connecting the remaining agents as needed.

**v0.8.0 multi-agent common auth acceptance (consumer adoption): PARTIAL** (2026-11-07). Implementation canonical record and operational acceptance are separated, and per the [v08 roadmap](docs/planning/v08-multi-agent-auth-infrastructure.md) the MCP safe defaults · Mac TUI/DB protection · Cursor/Claude/Codex 1 turn · Cloudflare live verification are managed as individual Goals. The default install pin is **v0.7.2**, and the release Linux binary download · SHA256 · isolated-reinstall MCP acceptance is **COMPLETE** ([evidence](docs/planning/v072-release-evidence.md)). The real Mac GUI, Codex/Claude 1-turn E2E and Cloudflare operational adoption are still **NOT VERIFIED**. MCP in binaries v0.7.1 and below exposes `get_secret` by default, so do not use them in shared clients.

### Previous Goal — v0.7.0 operational close

**v0.7.0 release + operational close: COMPLETE** (as of 2026-10-29, only the scope defined in the [release gate](docs/planning/v07-release-gate.md)). Tag [`v0.7.0`](https://github.com/camem2442/keycli/releases/tag/v0.7.0). Operational evidence: [v07-operational-evidence.md](docs/planning/v07-operational-evidence.md).

- Mac mac-smoke · `kc push cursor` real PUT · list · DELETE — **COMPLETE** (KC-55)
- Mac `kc push gh` (`camem2442/keycli`, `--app actions`) dry-run/set/delete — **COMPLETE** (KC-55); other `--app` · `--user` scopes are **NOT VERIFIED**
- Cloud Agent build · Activate · fresh VM smoke — **COMPLETE** (KC-40)
- `cursor_api_key` alias — implementation **COMPLETE** (KC-57 `c14354d`); Mac alias resolution + `--dry-run` **COMPLETE** (KC-59); real PUT via the alias **NOT VERIFIED**
- OpenCode service path (KC-22) — PR #11 CLOSED, `--standalone` becomes the default via [ADR 0006](docs/decisions/0006-opencode-execution-modes.md)

Real-use evidence: Mac Cursor · git push · OpenCode standalone, Cloud Agent VM. Codex/Claude 1 turn is **NOT VERIFIED**.

Open items: KC-25 (gh 401, only if reproduced). Optional: Mac `~/bin/kc` reinstall, Codex/Claude E2E, infra Goal.

## Milestones (M1–M6, 2026-10-29)

Implementation vs operation. A real `git-credential` push ≠ `kc push cursor/gh` Secret API transmission.

| Milestone | Implementation | Operational maturity |
|----------|------|-------------|
| M1 CLI core | **COMPLETE** | Usable in real use |
| M2 Keychain · Link | **COMPLETE** | Mac GUI real use |
| M3 Clip · CP | **COMPLETE** | `kc cp` measured (KC-20); the export dotenv clip path is integration only |
| M4 Git · Rules · Doctor | **COMPLETE** | Git real use (B-1); acceptance differs per consumer |
| M4.5 Push · Export · Import | **PARTIAL** | Mac real transmission **COMPLETE** (KC-55: `push cursor`, `push gh --app actions`); other gh scopes · Cursor team endpoint · real PUT via alias **NOT VERIFIED** |
| M5 External | **COMPLETE** | Protocol · Linux CI; third-party plugin real integration is separate |
| M6 Audit · Policy | **COMPLETE** | Drill · CI; not strong OS isolation |

## Status (2026-10-28)

| Area | Status | Evidence |
|---|---|---|
| 7 P0 release blockers | **COMPLETE** | Implementation · Linux `./verify.sh --suite all` · real Mac mac-smoke · `exec` exposure (B-2) · clip `cp` auto-delete measured (KC-20, SJ Mac 2026-10-25) ([roadmap P0](docs/planning/roadmap.md)) |
| 9 P1 contract · security conformance items | **COMPLETE** | P1-1 through P1-9 implementation · Linux CI · mac-smoke ([roadmap P1](docs/planning/roadmap.md)) |
| 6 P2 operations · docs items | **COMPLETE** | `main` merge · Actions green · tag `v0.6.0` ([roadmap P2](docs/planning/roadmap.md)) |
| `kc wire opencode-vertex` | **COMPLETE** | PR #7 merge; `internal/opencode`, `internal/cli/wire.go`, CLI · agents guide; Mac `--dry-run` · Linux unit · CI |
| M1–M6 (summary) | table above | Only M4.5 is **PARTIAL** (part of the push scope unverified); the rest of the implementation is **COMPLETE** |
| M6 audit + policy middleware | **COMPLETE** | Linux `./verify.sh --suite all`; call-site fixes are P1-2 · P1-7 |
| git credential host mapping (`[git."HOST"]`, `setup-git --host`) | **COMPLETE** | P1-1 applied, `c4b09ea` commit · mac-smoke · installed-build verification passed |
| `kc audit` / `kc policy check` | **COMPLETE** | unit · integration |
| [0005-m6-audit-policy-middleware.md](docs/decisions/0005-m6-audit-policy-middleware.md) | **COMPLETE** | |
| mac-smoke (Darwin) | **COMPLETE** | `KC="$PWD/dist/kc" bash scripts/mac-smoke.sh` passed on a real Mac (GUI login · keychain unlocked) on 2026-10-25 |
| Sandbox exit 3 (real Mac) | **COMPLETE** | `security` inside `sandbox-exec` exits 44 + `... parameters ... not valid` → mapped to exit 3, regression test added |
| Cursor Cloud real push | **COMPLETE** | B-1 (SJ Mac 2026-10-25): pushed `context-platform` with only `origin.cursor.com` · `kc git-credential` |
| gh real push | **COMPLETE** | B-1: pushed `keycli` with only `github.com` · `kc git-credential` (`setup-git` · `github` secret) |
| Agent real use + policy operation | **NOT VERIFIED** | |
| OpenCode CLI turn (real `opencode` after `kc wire`) | **PARTIAL** | KC-15/KC-18: `kc exec --only vertex-byok-proxy,PROXY_API_KEY -- opencode run --standalone` 1 turn OK; background `opencode run` (non-standalone) is NOT VERIFIED |
| `exec` environment keychain item exposure | **COMPLETE** | B-2 (SJ Mac 2026-10-25): throwaway `kc.secret.*`, no secret · `KC_*` leakage in `kc exec -- env` |
| clip auto-delete measured | **COMPLETE** | KC-20: after `KC_CP_CLEAR_SECONDS=4` · throwaway `kc cp`, the secret is not retained on the clipboard once the delay elapses |
| Installed `~/.local/bin/kc` | **COMPLETE** | Mac: `KC_INSTALL_REF=v0.7.0 bash scripts/install.sh` (sha256 verified, KC-55 2026-10-28). `~/bin/kc` may be a pre-KC-57 build — reinstalling is an optional task |
| v0.7.0 operational close | **COMPLETE** | KC-55 (Mac) · KC-40 (Cloud) · KC-57/59 (alias, dry-run) — [v07-operational-evidence.md](docs/planning/v07-operational-evidence.md) |
| TTL cache / rate limit / masking / 1Password | **DEFERRED** | roadmap |

## Verification

```bash
# Linux
./verify.sh --suite all

# macOS unit/integration (tag required)
go test -tags=kc_testhooks ./...
./verify.sh --suite mac-smoke   # after P0-2, real Mac
```

Untagged `go test ./...` does not compile the clipboard tests, so it is safe. To verify the real clipboard path, run with `-tags=kc_testhooks` (uses a fake clipboard).

## NEXT CONTEXT

Completed through the v0.7.0 [GitHub Release](https://github.com/camem2442/keycli/releases/tag/v0.7.0) and the operational close (KC-55 · KC-40 · KC-57/59).

1. Remaining after v0.7: KC-25 (gh 401, if reproduced), Codex/Claude 1-turn E2E (**NOT VERIFIED**), agent+policy once, real PUT via alias · other gh `--app` scopes (**NOT VERIFIED**). Optional: Mac `~/bin/kc` reinstall, infra Goal. The OpenCode background service is excluded from the default path by ADR 0006.
2. The real Mac mac-smoke passed on 2026-10-25 (keychain write/read · rebuild read · `kc.secret.*` in `ls --json` · ai-core keychain read · `kc.age` round trip · link · setup-git · sandbox exit 3). Re-running is also **impossible over an SSH session**: `launchctl managername=Background` plus a locked login keychain makes `security -i` fail with `-25308 User interaction is not allowed`. Run `KC="$PWD/dist/kc" bash scripts/mac-smoke.sh` from the Mac's GUI login session after unlocking the keychain.
3. P2-6: **COMPLETE** — `c4b09ea` (code) · `39a19c3` (docs), installed `~/.local/bin/kc` rebuilt · mac-smoke passed. Align the `main` @ `v0.6.0` installed build with `bash scripts/lifecycle.sh build-dev --install` or the release binary.
Behavior changed in P1/P2 (script caveats):

- `ls` does not read values by default. Stale marking is `kc ls --stale` (reads only the names present in the ledger).
- Removes `KC_KEY` · `KC_AGENT` from the `exec` child environment.
- `set --clip` clears the clipboard only after a successful save. One trailing newline is stripped from piped input.
- `github.com` works as an implicit default even without config, but is silent when there is no secret. `setup-git` records the mapping explicitly.
- Keychain writes are always `kc.secret.<name>`, and `kc.age` is reserved.
- Policy applies to both `ls` display and `get` denial only when `middleware = [..., "policy"]` is present.
- `kc_age` in `doctor --json` is the identity source (`env`/`file`/`keychain`/`missing`/`locked`/`blocked`); `identity_path` only when it is a file.
- `scripts/install.sh` installs the release binary only after comparing it against `SHA256SUMS`.
- `push` records the ledger in one go (`ledger.RecordAll`).

Note: `kc init` now prints only the recipient of the existing identity (`KC_KEY` → `~/.kc/receiver.key` → `kc.age`). If a script needs the identity itself, use `kc init --print-identity` and do not log its output.

## Cursor wire safety repair candidate — 2026-10-31

Base main 1f0224e contains the original PR #14 Cursor wire bytes. This separate repair propagates process-observation errors (only pgrep exit 1 is normal no-match), DB read failures and failed quit requests; SQL INSERT uses JSON encoding and reads open SQLite read-only. Invalid URL structures are rejected and Updated is set only after a successful write. Regression cases cover missing-row JSON escaping, corrupt DB preservation, process observation errors/timeouts and URL validation. No operating Cursor DB, process, installed binary or credentials were modified.

Local Go compilation/gofmt/owning verifier are NOT RUN: this review executor has no functioning Go toolchain or sqlite3 CLI. Earlier protected Python SQLite reproduction demonstrated the original JSON defect but is not Go test evidence. The existing PR workflow is the next verification path; its exact-head result and SQLite-dependent skips must be checked before merge. Original PR #14 and local evidence remain preserved.
