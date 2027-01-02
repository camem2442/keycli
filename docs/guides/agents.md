---
status: implemented
---
# Coding agent setup (Cursor / Claude Code / Codex / Antigravity)

Use the existing approved authentication route to give a command the credentials it needs. Resolve technical issues within that scope and keep credential values out of the agent transcript.

## Separating real-device acceptance debt (Draft #67)

`scripts/device-debt.sh --plan` separates portable Go verification, Mac environment checks and real Keychain ACL/TCC acceptance. On Linux, `--portable EXACT_HEAD` delegates to the existing Go unit/backend/integration. `--mac-preflight EXACT_HEAD` reads Darwin, non-privileged, clean Git HEAD, Go and the security CLI **existence only**, in read-only mode, and does not open or write the user Keychain. This is not a Keychain ACL PASS. Real keychain acceptance keeps the explicit user approval procedure of the existing `scripts/mac-smoke.sh`. Even if that existing smoke exits 0 as a skip on Linux, real Mac acceptance is NOT VERIFIED.

## Common rules

1. Identify the credential required by the target. For commands that read credentials from the environment, use `kc exec --require --only NAME -- COMMAND...`. For HTTPS Git, use its configured credential helper.
2. Verify with value-free status or diagnostics. Keep values out of stdout, command arguments, chat, logs, and commits.
3. KeyCLI pre-launch diagnostics can indicate a missing credential (exit 2), sandbox block (exit 3), locked storage (exit 4), or policy denial (exit 5). With `--require`, a missing or denied credential prevents the child from starting. If the child runs, `kc exec` returns its exit code unchanged. Use value-free diagnostics or child start status to distinguish the two. Diagnose a child failure through the command’s own diagnostics. For a confirmed KeyCLI policy denial, `kc policy check NAME` checks the named credential without retrieving its value. A diagnostic suggesting an allowlist change does not authorize it.
4. Recover through an already authorized path. If the route is unavailable, hold the dependent command and continue other work. Ask for a decision only if the effect requires new access or an action reserved for the user.
5. ai-core keychain items (`local.study.ai.*`) are **read-only**.

## Agent identification (audit and policy)

**When `KC_AGENT` is set, always use that value** (it takes precedence over auto-detection).

Otherwise check **the more specific profile first**. If Cursor leaves `CURSOR_AGENT` in the parent shell, Claude Code and Codex child processes can **inherit** it, so check for Claude/Codex markers before `cursor`.

Best-effort table by variable **name** observed on macOS on 2026-10-24 with `claude -p` / `codex exec` and a probe script (values are never logged):

| Order | Profile | Environment variable name (set and truthy, or non-empty) |
|---|---|---|
| 1 | `claude` | `CLAUDECODE`, `CLAUDE_CODE`, `CLAUDE_CODE_ENTRYPOINT`, `CLAUDE_CODE_SESSION_ID` |
| 2 | `codex` | `CODEX_SESSION_ID`, `CODEX_THREAD_ID`, `CODEX_CI`, `CODEX_SANDBOX`, `CODEX_INTERNAL_ORIGINATOR_OVERRIDE` |
| 3 | `cursor` | `CURSOR_AGENT`, `CURSOR_TRACE_ID` |
| 4 | `ci` | `CI`, `GITHUB_ACTIONS`, `GITLAB_CI` (`CODEX_CI` is treated as codex) |
| 5 | `human` | stdin is a TTY |
| 6 | `unknown` | none of the above (`policy.agent.default` may apply) |

The policy allowlist is for **mistake prevention**. An agent that changes `KC_AGENT` can bypass it, so do not treat it as a security boundary.

Automatic rule block insertion:

```bash
kc rules --target agents --write AGENTS.md
kc rules --target cursor --write .cursor/rules/keycli.mdc
kc rules --target claude --write CLAUDE.md
```

## Authentication scope per agent (v0.8.0)

What kc owns is only **local secret names, aliases, policy and delivery into one needed command**. It does not run a central auth server, shared token sync or whole-Vault transfer.

| Agent | Default recommended role | Model login / cloud auth | kc integration |
|---|---|---|---|
| Codex | Primary development, code changes | Codex/OpenAI own login | `[policy.agent.codex]` + `exec --require --only` when needed |
| Claude Code | Complex analysis, review | Claude own login | `[policy.agent.claude]` when needed |
| Cursor (local/Cloud) | UI, cloud development | Cursor own login; Cloud uses platform environment secrets | First local pilot target (receipt below) |
| OpenCode | Low-cost iteration, exploration | Provider's own key path | No auto-detected profile → `default` (deny all) until a `KC_AGENT=opencode` section is created |

Roles are default recommendations, and you can change the model and execution environment per task. Secrets are split into three layers.

- **Human only**: wallets, personal accounts, full-privilege tokens. Put them in `deny` of every agent section. A person uses them by setting `KC_AGENT=human` explicitly.
- **Limited development**: read-only, narrow-scope tokens. Agents receive them via `exec --require --only`.
- **Operational effect authority**: deploy and write tokens. Allow them only for that task and narrow them once it ends. Also limit real authority at the provider token scope.

Verification does not use `kc get`, whole-Vault transfer, broad token duplication or environment variable dumps. Allow, deny and missing are confirmed with synthetic names and `kc policy check` (no values).

## MCP (Model Context Protocol) integration

You can register `kc mcp` as an MCP stdio server in Claude Desktop, Cursor, OpenCode and others. **The default metadata-only behavior applies from released v0.7.2.** In v0.7.1 and below `get_secret` is exposed by default, so do not connect them to untrusted clients. For release assets see [release verification](../planning/v072-release-evidence.md), and check the installed version on the actual host and client separately.

```json
{
  "mcpServers": {
    "keycli": {
      "command": "kc",
      "args": ["mcp"]
    }
  }
}
```

MCP tools provided:
- `list_secrets`: list of secret names and metadata (values not included)
- `get_secret`: **disabled by default**. Only for trusted MCP clients, the tool is exposed when you explicitly pass `kc mcp --allow-secret-values`. Returned values can remain in model context and client logs, so for ordinary authenticated execution prefer `kc exec --require --only NAME -- COMMAND`
- `policy_check`: pre-check an agent's secret read permission
- `doctor`: diagnose keycli status and backend connectivity

## Cursor

- Project rules: [`.cursor/rules`](https://docs.cursor.com/context/rules) or the root `AGENTS.md`.
- `kc rules --target cursor --write .cursor/rules/keycli.mdc` is recommended.

## Claude Code

- Project root [`CLAUDE.md`](https://docs.anthropic.com/en/docs/claude-code) or `.claude/CLAUDE.md`.
- `kc rules --target claude --write CLAUDE.md`

## Codex / other CLI agents

- The same block in the root `AGENTS.md` (`kc rules --target codex --write AGENTS.md`).

## GitHub (`git` / `gh`)

```bash
kc setup-git              # git credential helper (the token is not stored in gitconfig)
# gh prints a shell function snippet — inject it with kc exec:
kc exec --only github -- gh pr list
```

The `github` name is a config alias mapped to `GH_TOKEN`, `GITHUB_TOKEN` and `gh` ([cli.md](../contracts/cli.md)).

## Other git hosts (e.g. Origin)

Put a per-host mapping in config and register the helper. If the password needs conversion, use `command`.

```toml
[git."origin.cursor.com"]
secret = "cursor_api_key"
username = "x-access-token"
command = "origin auth token"
```

```bash
kc setup-git --host origin.cursor.com
kc setup-git --host origin.cursor.com --dry-run   # preview
kc setup-git --host origin.cursor.com --undo      # remove
```

For a host with no mapping the helper prints nothing silently, so it does not interfere with other tools' helpers ([cli.md](../contracts/cli.md)).

## macOS keychain

- Items created by other apps: `kc link NAME keychain:SERVICE/ACCOUNT`
- ai-core providers (`groq`, `openai`, …) use automatic adapters ([0003](../decisions/0003-aicore-keychain.md)).
- During mac-smoke and real-device verification, use a minimal environment with `env -i` so that things like `GROQ_API_KEYS` in the shell do not mask the keychain.

## Linux / CI

- `KC_KEY` or the file store ([backends.md](../contracts/backends.md)).
- Check backend status with `kc doctor --json`.
- External stores only use the `kc-backend-<name>` plugin plus config `type = "external"` ([plugin-protocol.md](../contracts/plugin-protocol.md)). Check enabled and capabilities with `kc plugin list --json`.

## Cloud agent environments (Cursor / GitHub / Codex / Antigravity / Colab)

When the Mac has the token and the cloud VM does not ([transfer.md](../contracts/transfer.md)):

`kc push` targets are `cursor`/`gh`/`cloudflare`. Approved-host delivery executors also perform real
writes for configured delivery profiles (GitHub Actions secret/WIF, Cloudflare Workers, OCI instance
WIF) behind the journaled effect contract; that host execution is an API, not a CLI grant. Other
platforms use their existing managed secret/OAuth path (or the limited `.env`/age flow below) and
must not be treated as supported push targets. Do not ask the user which host or method to use when
an existing approved path applies.

- **Codex Cloud**: Environment variables are passed directly to programs; HTTP secrets deliver a
  placeholder that the proxy substitutes only for allowed HTTPS (443) destinations, so they cannot
  be used for local signing or direct raw-value reads. Secrets available only in the setup phase
  are removed before the agent phase. Public registration/update API/CLI is not documented; use the
  documented environment settings UI. `kc export --format dotenv NAME...` (clipboard, named items
  only) is the limited paste path where the platform supports `.env` paste.
- **Antigravity Remote**: Network secrets are injected by the proxy for allowed hosts and are not
  exposed as raw values in the remote environment; use Environment variables for direct program
  reads. Configure under Settings > Environments or Project Settings > Environment in the
  App/web; CLI access is the interactive `/credentials` flow in `--remote-agent`. Noninteractive
  registration is not documented.
- **Colab** (official README/source checked 2027-01): `google-colab-cli` OAuth2 stores its refresh
  token in the OS keyring (`service_name="google-colab-cli"`, `username="oauth_token"`) or uses
  ADC (`--auth=adc`); in OAuth2 mode, `colab logout` clears the keyring and legacy
  `~/.config/colab-cli/token.json`; in ADC mode, it leaves ADC credentials untouched. See the
  [CLI auth contract](https://github.com/googlecolab/google-colab-cli/blob/main/docs/04_automation_and_utility.md).
  The local [`colab-mcp`](https://github.com/googlecolab/colab-mcp) package bridges a local client
  to a browser session using a random WebSocket token and loopback; no separate persistent
  credential file is documented. Separately, the
  [Colab API MCP server](https://developers.google.com/colab/api/reference/mcp) is hosted at
  `https://colaboratory.googleapis.com/mcp` and requires service enablement and authentication;
  hosted agent compatibility, account eligibility and unattended authentication are NOT VERIFIED.
  Portable native OAuth R0 does not yet implement discovery/token exchange/refresh/revoke for these apps.

`kc delivery plan` validates a configured target/scope locally only:
`remote_verification` is `NOT VERIFIED` and `authorizes_execution` is always false; real writes are
performed only by an approved host executor under the journal contract (a lost response stays
`UNKNOWN_EFFECT` and blocks new operations on the same target). `Expires` metadata is not enforced
by `kc exec`/`kc get`; `kc status`/`kc ls --stale` track only value changes after a successful
`kc push`, and `kc export` is not recorded in the push ledger. A successful `kc push` skips ledger
recording (with a warning) when the file store is locked, so ledger presence alone does not prove
delivery either.

### Install

```bash
curl -fsSL https://raw.githubusercontent.com/camem2442/keycli/main/scripts/install.sh | bash
```

(or the `kc-linux-*` release binary)

### Cursor Cloud Agents

Build, install, optional ai-core clone: [cloud-agent.md](./cloud-agent.md) (KC-40).

1. Mac: `kc set cursor-api-key --clip` for the Cursor API key (or the keychain).
2. Mac: `kc push cursor --env-id <ENV_ID> OPENAI_API_KEY GITHUB_TOKEN` (you can narrow the scope with `--repos`, and check with `--dry-run`).
3. Cloud: once the platform supplies the approved secrets as environment variables, use them with the authorized command or inject the required names with `kc exec --require --only`.

### GitHub Codespaces / Actions

```bash
kc push gh --user MY_TOKEN          # user secret
kc push gh --repos org/repo TOKEN --app codespaces
```

`gh` itself is `kc exec --only github -- gh …` ([setup-git](#github-git--gh)).

### age bundle (VMs without a secret API)

```bash
# VM
kc init    # pass the age1… to the Mac
# Mac
kc export github --to age1… > bundle.age
# VM
kc import < bundle.age
```

### dotenv paste (Codex / Claude Code web)

```bash
kc export --format dotenv A B   # clipboard only (not printed to the TTY)
```

### Change tracking

`*` in `kc status` / `kc ls` — you must `push` again after changing the value on the Mac.

## Vertex BYOK (GCP) + OpenCode

**Axis A** (proxy and tunnel) is `programs/utils/vertex-byok`. keycli only handles secrets and wiring.

```bash
# Bearer = the same value as PROXY_API_KEY in ~/.config/cursor-vertex-proxy/config.env
kc set vertex-byok-proxy --clip

# local http://127.0.0.1:PORT/v1 → merge into ~/.config/opencode/opencode.json provider
kc wire opencode-vertex
kc wire opencode-vertex --dry-run

# OpenCode needs the PROXY_API_KEY env (alias vertex-byok-proxy recommended)
# v0.7 default: --standalone (no secret persisted in the background service.json) — [0006](../decisions/0006-opencode-execution-modes.md)
kc exec --only vertex-byok-proxy,PROXY_API_KEY -- opencode run --standalone
```

`kc push cursor` for Cursor Cloud Agent is **separate** from the BYOK proxy key ([transfer.md](../contracts/transfer.md)).
