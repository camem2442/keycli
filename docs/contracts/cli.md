---
status: implemented
---
# CLI contract

## For agents

| command | behavior |
|---|---|
| `kc ls [--json] [--all] [--stale]` | Available names and metadata (store, note, expiry). **Never prints values**. Names whose read is denied by policy are hidden by default (with `--all`, shown as `(policy:<reason>)` and JSON `policy_denied`). JSON additionally carries `policy_reason` (`deny_hit`/`not_allowed`/`invalid_pattern`) and `policy_rule` (the matched pattern) as **optional fields** — a backward-compatible addition to schema v1. For the same reason, `kind` (`login`/`token`/`key`/`otp`/`note`), `url` and `username` are included **only when they have a value** (file store only). `--stale` reads only names recorded in the ledger and marks `*`/`stale_export`, and does not read denied names |
| `kc get NAME [--source]` | Value only to stdout. `--source` prints only the source to **stderr** (for example `keychain:local.study.ai.groq/groq_api_key`, `env:GROQ_API_KEYS`). Never includes the value |
| `kc exec [--only a,b] [--require] [--otp NAME...] -- CMD...` | Runs with mapped environment variables injected. `--otp NAME` injects the **current one-time code** instead of the seed into `NAME_OTP` (if the name ends with `_otp`, then `NAME_OTP`). Items with `kind=otp` are not injected into the child environment unless explicitly named with `--only` (to avoid exposing seeds). `--require` starts the child only when **all** names listed in `--only` resolve and pass policy (missing/denied gives exit 2/5 with zero child runs). Omitting `--only` injects all resolvable secrets (agents should prefer `--require --only`). Returns the child's exit code as-is. `KC_KEY` and `KC_AGENT` are removed from the child environment |
| `kc policy show [--agent A] [--json]` | Shows the `allow`/`deny` actually applied to that agent plus the source (`explicit`/`default`/`none`) and whether it is enforced (`enforced`). `--json` is `{"v":1,...}`. Works even if rules are broken; for valid rules it adds the SHA-256 `policy_digest` of the effective policy and alias table, and omits those fields on pattern errors. [P5 contract](effective-policy-digest-v1.md) |
| `kc policy validate [--json]` | Validates every `allow`/`deny` pattern and reports **all of them, not just the first error**. Exit 0 if valid, otherwise writes each line to stderr and exits 1. `--json` is `{"v":1,"ok":bool,"agents":n,"errors":[...]}` |
| `kc mcp [--allow-secret-values]` | MCP JSON-RPC 2.0 stdio server. By default **metadata only** (`list_secrets`, `policy_check`, `doctor`); `get_secret` is exposed and runs only when the server owner explicitly allows it with `--allow-secret-values` |
| `kc login --site HOST --cdp WS [--json] [--dry-run] [--username U] [--otp NAME] [--allow-http] [--otp-wait D] [--outcome-wait D]` | Fills the login form of an approved site over Chrome CDP. **Prints no values, OTP codes or page text** and writes only the `ok`/`filled`/`rejected`/`needs_approval`/`needs_user`/`denied`/`failed` status to stdout. `--cdp` allows only `ws://127.0.0.1:PORT/devtools/page/ID`. The origin is verified against the browser's actual URL (exact match with the approved origin, https), same-origin iframe forms are supported, and cross-origin iframes, CAPTCHAs, passkeys and a missing OTP seed are handed to a human (exit 3). After submission it observes for `--outcome-wait` (default 2 seconds) and decides `ok` (session indicator + URL change) or `rejected` (error alert, exit 1); without evidence it is `filled`+`reason`. [contract](agent-login-v1.md) · [guide](../guides/agent-login.md) |
| `kc login status --site HOST --cdp WS [--json] [--allow-http]` | Reports the session state of an approved page as `signed_in`/`signed_out`/`mfa_prompt`/`captcha`/`unknown` **without reading credentials**. Performs no input, click or submission, and origin verification is the same as `kc login`. [contract](agent-login-v1.md) |

**Release/source distinction:** this MCP contract applies to the published **v0.7.2 binary** and to source after PR #16 was merged. **v0.7.1 and earlier** expose `get_secret` by default and lack the opt-in option, so they are not considered to have the same default security contract. [release evidence](../planning/v072-release-evidence.md) is limited to the SHA256 of the Linux distribution assets and the reinstall test.

Name resolution: the alias table (`github` = `gh` = `GITHUB_TOKEN` = `GH_TOKEN`) and case-insensitive matching. If not found, one line to stderr: `kc: NAME 없음. 사용자에게 'kc set NAME' 실행을 요청하세요.`

## For humans

| command | behavior |
|---|---|
| `kc [interactive]` (aliases `kc i`, `kc ui`) | Interactive TUI secret manager (search list, view details, copy, create, delete) |
| `kc set [NAME] [--clip] [--note TEXT] [--expires DATE] [--kind KIND] [--url URL] [--username USER] [--normalize] [--no-verify] [--force]` | Store from hidden input or the clipboard. Omitting the name runs the interactive wizard. Default is secret **byte preservation**; piped stdin has only one trailing newline removed, and `--clip` removes only a trailing `\n` from the text. Use `--normalize` to clean up a pasted PAT. `--clip` clears the clipboard only after the store succeeds. For a provider name such as Cloudflare, [set-time verify](set-time-verify-v1.md) runs before storing (on by default; skip with `--no-verify`, abort on failure and ignore with `--force`). `--kind` accepts only `login`/`token`/`key`/`otp`/`note`/`none`; omitting it means unclassified (same as existing entries) and `none` reverts to unclassified. `--url` and `--username` are allowed only with `--kind login` and are stored only in the file store (keychain, env and link do not keep metadata). Overwriting the same name without any flag (replacement) keeps the existing `kind`, `url` and `username`, and an **explicitly given empty value such as `--url ""` clears them**. Changing to a kind other than `login` clears `url` and `username`. The `otp` kind skips provider verification for both new stores and replacements (the seed is not sent to an external API) |
| `kc otp NAME [--stdout] [--at RFC3339] [--fresh]` | Prints the current code of a stored otpauth entry. Supports TOTP, HOTP and Steam (`encoder=steam`), and for HOTP it advances the counter in `~/.kc/otp-state.json` (0600) **before use** to prevent reuse. `--fresh` returns `retry in Ns` and exit 3 instead of a code if the TOTP step was already emitted. Without a TTY it refuses unless `--stdout` is given. `--at` is a usage error for HOTP. [contract](otp-v1.md) |
| `kc cp [NAME] [--otp]` | Copy to the clipboard and clear after 30 seconds (kept if something else was copied in the meantime). `--otp` copies the **current one-time code** instead of the value (the code is not left on screen or in logs). Omitting the name runs a live interactive search and selection |
| `kc get [NAME]` | Value only to stdout. Omitting the name runs an interactive selection |
| `kc rm [NAME]` | Delete. Omitting the name runs an interactive selection and confirmation |
| `kc init` (alias `keygen`) | Looks for an **existing identity** in the order `KC_KEY` → `~/.kc/receiver.key` → keychain `kc.age` and prints only the public recipient (`age1…`) to stdout. Only when none exists does it create a new identity in `~/.kc/receiver.key` (0600). `--print-identity` prints the identity (a secret) to stdout |
| `kc link NAME keychain:SERVICE[/ACCOUNT]` | Stores an existing keychain item in config as a **reference only**. Reads go through the `security` path (a one-time Always Allow is possible) |
| `kc unlink NAME` | Remove the link from config |
| `kc setup-git [--host HOST] [--dry-run] [--undo]` | `git config --global credential.https://HOST.helper '!…/kc git-credential'` (default `github.com`). The token is not written to gitconfig. If the target host has no `[git."HOST"]` mapping, it is recorded explicitly. For the default host it prints a `kc exec --only github -- gh` wrapper snippet for `gh` |
| `kc login approve HOST --credential NAME [--otp NAME] [--origin URL] [--username U] [--no-auto] [--force] [--yes]` | Adds a site to the login allowlist (a human action). `HOST` must be a registrable domain only. `--no-auto` requires re-approval on every run. Changing an existing approval requires `--force`, and omitted flags keep the existing values. `--origin` is enforced exactly when filling. `--yes` is for terminal-less user scripts and is not a security boundary. [contract](agent-login-v1.md) |
| `kc login revoke HOST` · `kc login sites [--json]` | Remove an approval · approval list (no values). |
| `kc passkey approve HOST [--origin URL] [--username U] [--no-auto] [--force] [--yes] [--allow-http]` | Adds a passkey RP (registrable domain) to the allowlist (a human action). `--no-auto` requires re-approval for every signing. `--origin` must exactly match the browser's actual origin. `--yes` is for terminal-less user scripts and is not a security boundary. The approval is recorded in `[passkey."HOST"]` of `~/.config/kc/config.toml`. [plan](../planning/keycli-passkey-2fa-2026-12-05.md) |
| `kc passkey revoke HOST` · `kc passkey sites [--json]` · `kc passkey list [--json]` | Remove an approval · approval list · stored credential metadata (RP, user, signCount, first 8 characters only, no keys). |
| `kc passkey register --site HOST --cdp WS [--user-name U] [--json] [--allow-http]` | Creates a passkey on the current page of an approved RP and stores the private key. It prints no keys or signatures and returns only `registered`/`needs_approval`/`needs_user`/`denied`/`failed`. The origin is compared exactly with the approved value using the browser's actual `location.origin`. [contract](passkey-v1.md) |
| `kc passkey login --site HOST --cdp WS [--user-name U] [--json] [--allow-http]` | Injects the stored credential into the virtual authenticator, signs, and updates `signCount`. If `auto=false`, TTY confirmation is required on every run, and without a TTY it is `needs_user` (exit 3). If the same RP has multiple credentials, `--user-name` is required (`needs_user`/`ambiguous_credential`). [contract](passkey-v1.md) |
| `kc git-credential get\|store\|erase` | git credential helper. `get` looks up the config `[git."HOST"]` mapping and prints username/password; hosts without a mapping get no response. Only when `[git."github.com"]` is absent does it use the built-in default, and it gives no response if the secret is missing. For an explicit mapping with a missing secret it exits 2. If `command` is set, it injects the secret as an env var, runs the command and uses its stdout as the password (network only in that command). store/erase are no-ops |
| `kc rules [--target cursor\|claude\|codex\|agents] [--write PATH]` | Print or insert rules blocks for agents (`<!-- kc-rules-begin/end -->`) |
| `kc doctor [--json]` | Backend, config, identity source (`KC_KEY`/`receiver.key`/`kc.age`), PATH `kc` conflicts, keychain, clipboard, git helper (values not printed). JSON `kc_age` is `env`/`file`/`keychain`/`missing`/`locked`/`blocked`, and `identity_path` only when it is file |
| `kc delivery plan --profile NAME [--config PATH] [--json]` | Offline plan for GitHub Actions WIF, Cloudflare inactive versions and OCI WIF. [settings and output](../guides/delivery-plan.md) |
| `kc auth github-check OWNER/REPOSITORY [--via git\|api\|both] [--account LOGIN] [--require-private] [--installation-repository-id ID] [--git-ref refs/heads/BRANCH] [--expect-head SHA] [--local-only\|--offline]` | Checks existing GitHub HTTPS Git and API read paths independently. Emits versioned JSON with exact API account matching when an account is supplied. Performs no login or write. [guide](../guides/vm-github-access.md) |
| `kc auth github-issuer --config OWNER_JSON [--preflight [--binding FILE] \| --check-registration --binding FILE]` | Runs the dedicated Linux single-repository read-token issuer, checks its local configuration without listening, or makes a read-only App registration check. Configures no service. [guide](../guides/github-app-issuer.md) |
| `kc auth github-issued-read --binding FILE [--check-binding \| --verify-receipt --receipt-sha256 SHA256 [--revalidate-lease]]` | Reads exact main through REST and Git with one issuer lease. Verify locally with the trusted stdout digest, or revalidate the same lease without minting another. [guide](../guides/github-app-issuer.md) |
| `kc auth probe --profile NAME --offline --claims PATH [--config PATH] [--json]` | Compares GitHub Actions WIF synthetic claims locally. [input format](../guides/delivery-plan.md#github-actions-wif-synthetic-claim-check) |
| `kc auth wif-check --registration PATH --registration-sha256 SHA256` | Runs one OpenAI model lookup on a registered GitHub Actions or OCI host and prints a metadata receipt. [host registration and execution](../guides/wif-host-check.md) |
| `kc push cursor\|gh\|cloudflare [NAME...] [--repos …] [--worker W --worker-env E --wrangler-config PATH]` | Registers directly as platform secrets ([transfer contract](transfer.md)) |
| `kc export NAME... --to KEY\|--to-github USER\|--format dotenv` | Encrypted bundle or dotenv for the clipboard |
| `kc export NAME... --format csv --output-file F --allow-plaintext` | 6-column CSV for Apple Passwords import (`Title,URL,Username,Password,Notes,OTPAuth`). **Plaintext, `0600`, `O_EXCL`**, stdout not allowed, cannot be combined with `--to`, `--to-github`, `--stdout` or `--verified-recipient`. Title=secret name, Password=value, Notes=kc note. URL and Username come from the dedicated fields of `kind=login` entries, and OTPAuth from the matching `kind=otp` entry (`NAME.otp`), empty if absent. Non-UTF-8 values are rejected. On success it reports only the row count to stderr ([guide](../guides/apple-passwords-csv.md)) |
| `kc import [--force]` | Adds an age bundle from stdin to the store. The bundle carries no expiry, and **refuses to overwrite an existing name** (`--force` required). New names are created atomically, so if a concurrent writer creates the same name first after the pre-check, that value is not overwritten either and the import is refused. On success it writes a "no expiry" warning to stderr |
| `kc import --format csv [--input-file F] --allow-plaintext [--dry-run] [--keep-otp] [--keep-notes] [--report] [--force]` | Adds Apple Passwords CSV to the store. Title→name (lowercase, `[a-z0-9._-]`, aliases are resolved to canonical before writing, duplicate titles within the same file become `-2`, and generated suffixes avoid colliding with existing names), Password→value (`kind=login`), URL/Username→dedicated fields (`url`, `username`, not note). **Apple's Notes cell is not kept by default** (it is metadata readable via `ls --json` and may contain recovery codes or seeds); include it only with `--keep-notes`. If the name already exists, `--force` is required. Rows without a password are skipped, and OTPAuth is not kept by default (only counted); with `--keep-otp` it is stored as `NAME.otp` with `kind=otp` — because the note field is readable via `ls --json`, 2FA seeds are not put in notes. `--dry-run` prints only names and writes nothing. `--report` writes a counts-only JSON (`v`, `source`, `dry_run`, `rows`, `imported`, `skipped{archived,no_password,verification_codes}`, `otp{stored,not_stored}`, `renamed`, `conflicts`) to stdout (no names or values) ([guide](../guides/apple-passwords-csv.md)) |
| `kc import --format 1password-csv [--input-file F] --allow-plaintext [--dry-run] [--include-archived] [--report] [--force]` | One-time migration of 1Password 8 CSV (Login/Password rows). Headers may vary as `Title,Url/Website,Username,Password,OTP/OTPAuth,Favorite,Archived,Tags,Notes`. Password→`kind=login`, URL/Username→dedicated fields, OTP→`NAME.otp` (`kind=otp`, **kept by default**), Notes not kept by default (`--keep-notes`), Archived skipped by default (`--include-archived`). A bare TOTP seed is wrapped as `otpauth://totp?secret=…`. Existing names are not overwritten without `--force`. `--report` writes a counts-only JSON summary to stdout (no names or values). **This is a replacement path, not a 1Password integration** ([guide](../guides/1password-migration.md)) |
| `kc status` | Shows entries changed since export. For unreadable names it reports the name and reason to stderr without a value |
| `kc doctor [--json]` | Backend, config, key, PATH conflicts (values not printed) |
| `kc plugin list [--json]` | `kc-backend-*` discovery, enabled, protocol v1, capabilities (handshake only when enabled) |
| `kc audit [--since DUR] [--name N] [--agent A] [--json]` | Queries `~/.kc/audit.log` JSONL (no values, hashes or lengths). `--json` is `[]` even when there are no entries. Policy denial records also carry `reason` and `rule` as optional fields alongside `outcome=denied` |
| `kc policy check [--agent A] NAME` | Whether the current (or specified) agent is allowed to read NAME (exit 5 on denial) |
| `kc wire opencode-vertex [--dry-run] [--config PATH]` | Merges the OpenCode `provider` block for the `vertex-byok` local proxy into `opencode.json`. `apiKey` is `{env:PROXY_API_KEY}` |
| `kc wire cursor-vertex [--dry-run] [--db PATH] [--base-url URL] [--restart]` | Automatically applies the `vertex-byok` Quick Tunnel URL to Cursor desktop's `state.vscdb` (`openAIBaseUrl`, `useOpenAIKey=true`). It does not modify the DB of a running Cursor without `--restart` (treated as failure); `--dry-run` always leaves it unchanged. With `--restart` it shuts down gracefully, records to the DB and relaunches |

## Output format

`ls --json`: `{"v":1,"items":[{"name":"","aliases":[],"backend":"","source":"","note":"","expires":null,"stale_export":false,"policy_denied":false}]}`. `source` is for link/source display (optional). `stale_export`: value changed since the ledger record (computed with `--stale`). `policy_denied`: names for which `get` etc. is denied by agent policy. Adding fields is compatible; removing or changing meaning increments `v`.

## Middleware configuration

The order of `middleware = ["audit", "policy"]` is outside→inside (the first item is outermost). If not set, there is no middleware (existing behavior).

```toml
middleware = ["audit", "policy"]

[audit]
enabled = true          # if false, the audit middleware is a no-op
required = false        # if true, a log write failure also fails a successful read
path = "~/.kc/audit.log"
max_bytes = 5242880

[policy.agent.codex]
allow = ["github", "groq*"]

[policy.agent.cursor]
allow = ["*"]
deny  = ["github", "sogang-*"]

[policy.agent.default]
allow = ["demo"]
```

Without a policy section, all reads are allowed. Only per-agent `[policy.agent.NAME]` is deny-by-default (glob allow). `default` and `human` apply to unidentified, TTY and CI, etc. **`deny` is evaluated before `allow`** — use it to place a narrow exception under a broad `allow` (`allow = ["*"]` + `deny = ["github"]`). With only `deny` and an empty `allow` it is still deny-by-default, and `deny` does not create an allow. **Invalid globs are not silently ignored**: config loading itself succeeds, but every command except `doctor`, `policy` and `rules` fails (exit 1) naming the agent, list and pattern, and the policy middleware also denies everything fail-closed. Diagnostic commands keep working so the cause can be found. **`[policy.agent.*]` rules alone are not enforced.** `get` denial and the `(policy)`/`policy_denied` display in `ls` apply only when `"policy"` is in `middleware`. `kc policy check` uses the same criterion and reports "not enforced" when there are rules but no middleware.

Policy is **based on the actual lookup name** and applies only to the read path. Write and approval commands such as `set`, `rm`, `login approve` and `passkey approve` are not subject to policy. Because the OTP seed of `kc login` (`<credential>.otp`) and the private key of `kc passkey` (`passkey-…`) are derived names, they must be listed explicitly in the allowlist or included by a glob (for example `allow = ["gh-login*", "passkey-*"]`). The decision rationale is in [ADR 0009](../decisions/0009-derived-secret-policy.md).

## git credential host mapping

`kc git-credential get` looks up `[git."HOST"]` in config from stdin's `host=`. If there is no mapping it prints nothing (no-op).

- **Only explicit mappings are enforced.** If the secret for a `[git."HOST"]` written in config is missing, it fails with exit code 2.
- If `[git."github.com"]` is absent, the built-in default (secret `github`, username `git`) is used, but this implicit default silently gives no response when the secret is missing (so git can fall through to another helper).
- `kc setup-git` records the mapping explicitly in config when the target host has none. The default host uses secret `github`, and other hosts use the host name as the secret name.

```toml
[git."github.com"]
secret = "github"        # if omitted, the host name is used as the secret name
username = "git"         # if omitted, "git"

[git."origin.cursor.com"]
secret = "cursor_api_key"
username = "x-access-token"
command = "origin auth token"   # inject the secret as env, run; stdout (trimmed) is the password
```

- Optional `repository = "OWNER/REPOSITORY"` on an explicit GitHub mapping
  requires the exact `https://github.com/OWNER/REPOSITORY.git` credential
  path (set `credential.useHttpPath=true` for the Git invocation). Missing
  or different repository paths, protocols and hosts are denied before
  resolving the secret. Empty or omitted `repository` retains the legacy
  host mapping. Provider credential permissions still control read/write.

- `secret` is read through the normal resolver path, so the **audit and policy middleware apply as-is**.
- `command` runs with `sh -c`, and the secret is passed only as the environment variable created by `resolve.EnvNames(secret)` (argv forbidden). Only stdout is used as the password and stderr is not forwarded. 60-second timeout.
- **The kc core uses no network on this path.** Network occurs only in the `command` the user explicitly sets in config.
- If `command` fails or produces empty output, it fails with exit code 1 and a stderr message (no value included).

## Exit codes

| code | meaning |
|---|---|
| 0 | success |
| 1 | general error |
| 2 | name not found |
| 3 | blocked by an environment constraint such as a sandbox |
| 4 | store locked / no key (`KC_KEY`) |
| 5 | policy denial — stderr guides the user to request an allowlist change |
| 64 | usage error |

## Rotation

`kc rotation` prints JSON v1 metadata. Use absolute paths for the file paths below.

| command | input |
| --- | --- |
| `kc rotation plan --input <metadata.json>` | Local generation and required consumer metadata |
| `kc rotation status --journal <directory> --plan <digest>` | Local journal and PR-07 rotation session |
| `kc rotation status --profile <writer.json> <operation-id>` | Authenticated Gateway status of a registered operation |
| `kc rotation submit --profile <writer.json> <operation-id>` | Authenticated submission of a registered operation |
| `kc rotation reconcile --profile <writer.json> <operation-id>` | Authenticated independent observation request of an original operation |

The plan input is a single-link regular file owned by the current UID with mode
`0600` or `0400`. Top-level JSON fields are `v`, `old`, `new`, `required_consumers`.
`v` is 1 and each generation's fields are `alias`, `kind`, `provider`, `target`,
`number`. `required_consumers` is an array of unique consumer IDs. Local queries
do not open the secret store. Stored consumer evidence and the grace time are
marked unverified until independent verification is connected.

The writer profile is a `0600` file owned by the current UID. Top-level fields are
`v`, `gateway_config`, `session_key_file`, `goal_id`, `owner`, `session`,
`generation`, `operations`. `gateway_config` is a separately protected Gateway
HTTPS address settings file and `session_key_file` is the current session key
file. The exact fields of each `operations` entry are as follows.

- `operation` and `mutation_id`
- `provider` and `provider_operation`
- `resource_digest`, `target_digest`, `plan_digest`, `grant_digest`

The command's `operation-id` corresponds to `operation` in the profile. The
Gateway re-verifies host registration and the current session. If the submission
response cannot be confirmed, it queries the status once with the original
`mutation_id`. [Gateway configuration contract](effect-gateway-v1.md).

Output includes `v`, `command` and, as applicable, `plan`, `rotation`, `effect`,
`error`. Gateway results also show the registration ID `operation`.
`effect.outcome` distinguishes `ACKNOWLEDGED_UNVERIFIED`, `UNKNOWN_EFFECT`,
`OBSERVED_APPLIED`, `OBSERVED_NO_EFFECT`, `DUPLICATE`, `SUBMIT_UNCONFIRMED`.
`journal_state` is shown only when the Gateway confirms it. `status_lookup`
indicates whether a status lookup was attempted after submission. A response
replaced by a lookup does not show the original submission's `provider_calls`.
When the Gateway reports the Authority settlement state, the optional field
`effect.authority_settlement` shows one of `DONE`, `FAILED`, `UNCONFIRMED`. This
field does not change the existing `outcome` or exit codes.
Errors are shown as `error.code`.

| exit code | meaning for Rotation commands |
| --- | --- |
| `0` | plan/status query success, application observation confirmed, or no effect confirmed in recovery |
| `2` | input, plan metadata or registration input error |
| `3` | unavailable, unconfirmed response, ACK only received, or submission/recovery still pending |
| `5` | authentication or permission denied |

A successfully queried status may include `UNKNOWN_EFFECT`. In that case the
status query itself returns `0`.
