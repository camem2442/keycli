---
status: implemented
---
# Architecture

This document describes the structure of the current source. The behavioral
contract of each feature is defined canonically by
[cli.md](cli.md), [agent-login-v1.md](agent-login-v1.md),
[passkey-v1.md](passkey-v1.md) and [otp-v1.md](otp-v1.md).

## Layers and dependency direction

```mermaid
flowchart TD
  CLI["cmd/kc → internal/cli"] --> APP["internal/app: graph assembly"]
  APP --> R["internal/resolve"]
  R --> MW["internal/middleware (audit·policy)"]
  R --> B["backend registry"]
  B --> E[env] & F["file (age)"] & K["keychain"] & X["kc-backend-*"]
  CLI --> LOGIN["internal/login"]
  CLI --> PK["internal/passkey"]
  CLI --> OTP["internal/totp + otpstate"]
  LOGIN --> CDP["internal/cdp"]
  PK --> CDP
  LOGIN --> SITE["internal/site"]
  PK --> SITE
  CLI --> T["internal/target"]
  T --> LEDGER["internal/ledger"]
  CLI --> DEL["delivery · auth · rotation"]
  DEL --> EG["effectgateway · hostbridge · effectclient"]
  CLI --> VER["internal/verify"]
```

- `config → resolve → backend` is the core. The core knows nothing about browser login or passkeys.
- `login` and `passkey` share only `cdp` and `site`. `passkey` does not depend on `login`.
- `secretmeta` takes only a `resolve.Resolver` (no app graph dependency).
- `delivery`, `auth`, `rotation` and `effectgateway` are separate execution surfaces, isolated from the core read path. Their entry points are `cmd/kc-gateway`, `cmd/kc-effectclient` and `cmd/kc-gateway-r0`.
- `cmd/keycli` is the alias binary under the old name. It uses the same `internal/cli` as `cmd/kc`.

## Subsystems

| area | packages | contract·notes |
|---|---|---|
| secret storage and lookup | `backend`, `resolve`, `middleware`, `secretmeta`, `statefile` | [cli.md](cli.md), [plugin-protocol.md](plugin-protocol.md) |
| browser login | `login`, `cdp`, `site` | [agent-login-v1.md](agent-login-v1.md) |
| passkeys | `passkey`, `cdp`, `site` | [passkey-v1.md](passkey-v1.md) |
| OTP | `totp`, `otpstate` | [otp-v1.md](otp-v1.md) |
| transfer and delivery | `target`, `ledger`, `delivery`, `auth` | target push, delivery journal |
| rotation and effects | `rotation`, `effectgateway`, `effectclient`, `hostbridge`, `authoritybinding` | operational effects · Writer/Generation |
| verification | `verify` | set-time provider verification |
| import | `opcsv`, `applecsv`, `agebundle`, `exportrecv` | CSV · age bundle |
| output and diagnostics | `clip`, `interactive`, `doctor`, `rules`, `mcp`, `plugin` | TTY · MCP · plugins |

## State files

| path | content | write |
|---|---|---|
| `~/.config/kc/config.toml` | approvals, policy, aliases (human-owned trust input) | `config.Update`: re-read and merge under flock, atomic write, 0600 |
| `~/.kc/store.age` | age-encrypted secret store | temp+fsync+rename, sidecar flock |
| `~/.kc/passkeys.json` | passkey metadata (no private keys) | `statefile.WriteAtomic` + flock, 0600 |
| `~/.kc/otp-state.json` | HOTP counter and last step | `statefile.WriteAtomic` + flock, 0600 |
| `~/.kc/audit.log` | read audit (no values or hashes) | `logfile` append, rotated every 5MiB, keeps the latest 2 (`.1`, `.2`) |
| `~/.kc/login.log`, `~/.kc/passkey.log` | site, status, PID (no values or codes) | `logfile` append, rotated every 5MiB, keeps the latest 2 (`.1`, `.2`) |
| `~/.kc/ledger.json` | transfer records and HMAC | temp+rename |
| `~/.kc/delivery-journal/` | delivery application records | journal store |

New values in the file store are stored as `value_b64` (base64) and `value` is
read only as a legacy plaintext compatibility field
([ADR 0007](../decisions/0007-file-store-opaque-bytes.md)). The state file write
contract is in [ADR 0008](../decisions/0008-atomic-state-writes.md).

## Network boundary

The value lookup path (`get`/`exec`/`cp`/`export`) uses no network. Features that
need network are separated into their own commands and contracts.

- `target` push: cursor API, `gh secret set`, external targets
- `set`-time provider verification (`internal/verify`)
- `auth`, `rotation`, `identity`: provider APIs, OIDC, WIF
- `effectgateway`, `hostbridge`: operational effect delivery
- `login`, `passkey`: loopback CDP only

Policy and audit apply only to the read path. Approval for network features
follows each command's contract.

## Extension points

1. **Backend interface** — `Get/List/Set/Delete` + `Capabilities{CanWrite, CanList, Interactive, NeedsNetwork, Available}`. Each kind self-registers in `init()`. Configuration uses **named instances**.
2. **Resolver** — reads aliases and order from config. Precedence: flags > `KC_*` environment variables > config. It puts the middleware chain on the read path.
3. **Middleware** — `func(next Lookup) Lookup`. Built-in `audit` (JSONL) and `policy` (agent allowlist). Policy is based on the read name and does not cover writes or approvals ([ADR 0009](../decisions/0009-derived-secret-policy.md)).
4. **Target interface** — send-only. Built-in `cursor` and `gh`, external `kc-target-*`.
5. **Ledger** — send records `{name, target, hmac, exported_at}`. The HMAC key is inside the encrypted file.
6. **Output adapters** — clipboard: pbcopy / wl-copy·xclip (atotto) / OSC 52.
7. **External extensions** — subcommands `kc-<name>`, backends `kc-backend-<name>` ([plugin-protocol.md](plugin-protocol.md)). They run only with config `[backend.*]` + `type = "external"`.

## Folder structure

```
cmd/kc/                  entry point, error→exit code mapping
cmd/keycli/              alias binary for the same CLI
cmd/kc-gateway/          operations gateway
cmd/kc-effectclient/     effect client
cmd/kc-gateway-r0/       R0 hostbridge harness
internal/cli/            command tree assembly and secret commands
internal/cli/cliutil/    shared error types and read context for command groups
internal/cli/cliputil/   shared clipboard copy and auto-clear
internal/cli/deliverycmd/  offline delivery and auth command group
internal/cli/mcpcmd/       MCP stdio server commands
internal/cli/otputil/     shared OTP code derivation
internal/cli/plugincmd/    external backend plugin commands
internal/cli/rotationcmd/  credential rotation command group
internal/cli/secretcmd/   get/set/ls/rm/cp/exec secret commands
internal/app/            dependency graph assembly
internal/config/         ~/.config/kc/config.toml
internal/resolve/        aliases, order, read chain
internal/backend/        interface, registry, env|file|keychain|external
internal/middleware/     audit and policy wrappers
internal/statefile/      atomic writes and sidecar locking
internal/logfile/        log append and size rotation
internal/site/           registrable domain and origin rules
internal/login/          login broker (script, runner, audit)
internal/passkey/        WebAuthn broker (authenticator, runner, store)
internal/totp/           HOTP, TOTP, Steam
internal/otpstate/       counter and step state
internal/cdp/            minimal Chrome DevTools Protocol client
internal/secretmeta/     preserve metadata on overwrite
internal/target/         send (cursor|gh|external)
internal/ledger/         transfer records
internal/delivery/       delivery plan and journal
internal/auth/           OAuth and WIF
internal/rotation/       credential rotation
internal/effectgateway/  effect gateway
internal/hostbridge/     host bridge
internal/verify/         provider verification
internal/clip/           clipboard adapters
```

## Configuration example

```toml
order = ["link", "env", "store", "work"]

[backend.store]
type = "file"
path = "~/.kc/store.age"

[backend.work]
type = "keychain"
service_prefix = "local.study.ai"   # read-only access to ai-core entries

[backend.link]
type = "link"

[link.myapp]
type = "keychain"
service = "other.app.service"
account = "default"

[backend.vault]
type = "external"
plugin = "1password"
timeout = "15s"

[alias]
github = ["gh", "GITHUB_TOKEN", "GH_TOKEN"]
```

## Verification gate

PRs make the `verify` job in `.github/workflows/verify.yml` a required check.
This job runs `verify.sh --suite unit|docs|policy`,
`GOOS=darwin GOARCH={arm64,amd64} go vet ./...` and
`GOOS=linux GOARCH=arm64 go build ./...` on the standard GitHub-hosted Ubuntu
runner. It keeps the docs/policy/unit scope run by the previous isolated-source
gate and adds macOS cross-vet and the Linux build. The standard runner is free for
public repositories.

The `isolated-source` job in the existing `.github/workflows/test.yml` remains
skipped to avoid public self-hosted execution. Because skipping this job does not
mean verification, browser, device and provider acceptance must be recorded
separately in the PR with the command, environment and result.

## Known limitations

- Policy is not a security boundary against processes with the same UID ([security-model.md](security-model.md)).
- `config.toml` is a human-owned trust input, and some sections grant execution authority.
- Read-modify-write commands can overwrite each other's config changes over a short window (ADR 0008).
- "No network" is limited to the **value lookup path**. target, verify, auth, rotation and effect features use the network.
