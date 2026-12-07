# keycli (`kc`)

**Product Goal:** A terminal tool shared by macOS and headless Linux that lets AI coding agents and humans pull tokens, API keys and keychain passwords right when they need them, without repeated copy-paste or per-read UI prompts on an already authorized local path. Remote use and browser login have separate explicit authorization boundaries; same-user policy is a guardrail, not process isolation.

> **Development source (2026-11-16):** v0.9/v0.10 sources were integrated into [main 2897465f](https://github.com/camem2442/keycli/commit/2897465f7abd9ca205d774c42c26cd95d5b9899a) as #69 and passed Linux post-merge CI. This is not a formal v0.10 release or provider operational acceptance. See the [current roadmap, 13 PRs, G1–G6](docs/planning/keycli-current-roadmap-2026-11-16.md).

> Status: **v0.8.0** [released](https://github.com/camem2442/keycli/releases/tag/v0.8.0) — common auth CLI stabilization (policy deny, alias conflict rejection, `policy_digest`, `exec --require`, import overwrite rejection), local default install pin ([evidence](docs/planning/v080-release-evidence.md)). The Cloud Agent default pin stays at v0.7.2. v0.7.0 operations are closed: [release gate](docs/planning/v07-release-gate.md). v0.8.0 is the common auth CLI stabilization release, and its release conditions are in the [release gate](docs/planning/v080-release-gate.md). Per-agent operational adoption is a separate consumer condition in the [roadmap](docs/planning/v08-multi-agent-auth-infrastructure.md) and is not finished yet.

> **MCP security version note:** the published **v0.7.2** limits the default `kc mcp` tools to metadata and diagnostics, and secret values require an explicit `--allow-secret-values`. **MCP in v0.7.1 and earlier exposes `get_secret` by default**, so check the actually installed version before connecting a shared agent. For Linux download, SHA256 and isolated reinstall acceptance evidence for release binaries, see [v072-release-evidence.md](docs/planning/v072-release-evidence.md).

## Usage flow (design)

```bash
# Human: store once
kc set openai --clip          # store the clipboard value and clear the clipboard
kc set github --kind token    # label the kind (login|token|key|otp|note), shown in ls --json
kc set mybank --kind login --url https://bank.example --username me
kc link groq keychain:local.study.ai.groq

# Agent: pull it out when needed
kc ls --json                  # names and source metadata only (policy-denied names hidden by default)
kc audit --since 1h           # read audit log (no values)
kc exec --only github -- gh pr list
kc rules --write AGENTS.md     # insert the agent rules block
kc doctor --json
kc mcp                      # v0.7.2 metadata only by default; get_secret is explicit opt-in
kc interactive              # interactive management in a TTY

# Human: copy
kc cp                         # pick from the list and copy; auto-cleared after 30 seconds
kc cp mybank_otp --otp        # copy the 2FA code (cleared after 30 seconds)
kc otp mybank_otp             # show the code in the terminal only; piping needs --stdout

# Agent browser login (one approval per site)
kc login approve github.com --credential gh-login
kc login --site github.com --cdp ws://127.0.0.1:9222/devtools/page/ID --json

# Mac → cloud
kc push cursor --env-id … TOKEN   # Cursor environment secret
kc push gh --user MY_TOKEN        # gh secret (stdin)
kc push cloudflare --worker NAME TOKEN  # Worker secret (wrangler, stdin)
kc export --format dotenv A B       # dotenv to clipboard
kc export A --to age1… | ssh vm kc import
kc export A --format csv --output-file /tmp/kc.csv --allow-plaintext  # for importing into Apple Passwords
kc import --format 1password-csv --input-file 1password.csv --allow-plaintext --dry-run  # 1Password replacement migration
```

## Start here

| Question | Document |
|---|---|
| Contributing and safe local verification | [CONTRIBUTING.md](CONTRIBUTING.md) |
| Security reporting and supported trust model | [SECURITY.md](SECURITY.md) |
| Agent working rules | [AGENTS.md](AGENTS.md) |
| Current work and handoff | [HANDOFF.md](HANDOFF.md) |
| Documentation index | [docs/README.md](docs/README.md) |
| CLI, output and exit code contract | [docs/contracts/cli.md](docs/contracts/cli.md) |
| Architecture and extension points | [docs/contracts/architecture.md](docs/contracts/architecture.md) |
| External backend plugins | [docs/contracts/plugin-protocol.md](docs/contracts/plugin-protocol.md) |
| Security model and limits | [docs/contracts/security-model.md](docs/contracts/security-model.md) |
| Per-agent setup | [docs/guides/agents.md](docs/guides/agents.md) |
| v0.8 common auth acceptance plan | [v08-multi-agent-auth-infrastructure.md](docs/planning/v08-multi-agent-auth-infrastructure.md) |

## Name

The repository and package name is `keycli`; the command is `kc`. Installation provides both names. Rationale: [Decision 0001](docs/decisions/0001-design-choices.md).

## Language and dependencies

Pure Go (`CGO_ENABLED=0`). The value read paths (`get`/`exec`/`cp`/`export`) do not use the network. The network appears only in `target` push, provider verification at `set` time, and commands with separate contracts such as `auth`, `rotation` and `effectgateway`. cobra, filippo.io/age, BurntSushi/toml, atotto/clipboard. The macOS keychain is called directly through `/usr/bin/security`.

## Installation

**Cloud / Linux (recommended, no authentication needed):** a GitHub Release binary or `go install`:

```bash
curl -fsSL https://raw.githubusercontent.com/camem2442/keycli/main/scripts/install.sh | bash
# or
go install github.com/camem2442/keycli/cmd/kc@latest
```

`scripts/install.sh` defaults to `v0.8.0`, and `KC_INSTALL_REF=v0.7.2` rolls back to an earlier tag. The release binary paths (curl, `gh release download`) install only after comparing against the release `SHA256SUMS`, and abort when the sums file is missing or mismatched. `gh release download` is the optional path when `gh` is logged in.

**Mac (local development):** `bash scripts/lifecycle.sh build-dev --install` → `~/.local/bin/kc` (+ `keycli` symlink). Verification: `./verify.sh --suite release`.

**Cursor Cloud Agent:** `bash scripts/cloud-install.sh` (default release `v0.7.2` + SHA256, `kc doctor --json`). Details: [docs/guides/cloud-agent.md](docs/guides/cloud-agent.md).

**Uninstall:** `bash scripts/lifecycle.sh uninstall`

## Linux quick start

```bash
# age identity: if absent, create ~/.kc/receiver.key (0600); if present, use it as is.
# --print-identity writes the identity (a secret) to stdout — do not leave it in logs.
export KC_KEY="$(go run ./cmd/kc init --print-identity 2>/dev/null)"

# or put a single identity line generated by age-keygen(1) into KC_KEY

printf 'my-token' | kc set demo
kc get demo
kc ls --json
```

`kc init` (alias `keygen`) looks for an **existing identity** in the order `KC_KEY` → `~/.kc/receiver.key` → keychain `kc.age` and prints that public recipient (`age1…`) to stdout. It creates a new one only when no identity exists. So if a script needs the recipient, repeated `kc init` calls return the same value.

On macOS you can store the age identity in the keychain item `kc.age` / account `kc` instead of `KC_KEY` (**NOT VERIFIED**: real Mac).

Test-only: the `KC_SECURITY`, `KC_TEST_KEYCHAIN` and `KC_CLIP_*` overrides work only when `config.toml` sets `allow_test_hooks = true` or the build uses `-tags=kc_testhooks`. Clip tests that use the real clipboard compile only under the `kc_testhooks` tag, so a tagless `go test ./...` does not touch the clipboard. Linux CI points `KC_SECURITY` at [cmd/fakesecurity](cmd/fakesecurity).

## License

[MIT](LICENSE)
