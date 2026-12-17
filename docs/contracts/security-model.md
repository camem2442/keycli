---
status: proposed
---
# Security model

**kc's goal is removing friction and preventing mistakes. It is not a boundary that stops agents running as the same user.**

## What it prevents

- Plaintext tokens remaining on disk, in backups or in git
- Exposure during copy and paste, clipboard residue (automatic deletion after 30 seconds)
- Exposure through argv (stdin for keychain writes, stripping `KC_KEY`/`KC_AGENT` from `exec` children, checksum computed on stdin for clipboard auto-deletion)

## What it cannot prevent

- An agent holding `KC_KEY` or keychain permission can extract every value.
- Access that bypasses kc, workarounds such as `exec -- sh -c 'echo $X'`.
- Leakage caused by prompt injection.
- Values reaching the model context or logs of a client that explicitly enabled MCP `get_secret`. The default `kc mcp` exposes metadata only, and `--allow-secret-values` is an opt-in by the server owner. This is not process isolation for the same UID.
- Items allowed for `/usr/bin/security` can be read by every process of the same user.
- A launcher that materializes a secret as a file (for example a HostLink SSH key under [secret file delivery v1](secret-file-delivery-v1.md)) owns that file's permissions, lifetime, and cleanup; `kc exec` gives no file-mode or cleanup guarantee and the value remains in the child environment during the run.

## So keep these

- Tokens for agents should have narrow permissions (GitHub fine-grained, per-repository) and short expiry.
- Do not put high-risk secrets such as payment or account management into kc.
- Only humans write to storage; agents read.
- **Audit log** (`audit` middleware): append only read-attempt metadata (JSONL). No value, hash or length.
- **Allow rules** (`policy` middleware): per-agent allowlist globs and deny exceptions. `deny` is evaluated before `allow`, so a narrow exception can be placed under a broad allow. **This is a guardrail against mistakes, not a security boundary** — a process of the same user can change `KC_AGENT`. Hardening (signed agent IDs, a separate OS user, etc.) is proposed in documentation only and is not implemented.
- Output masking, the 1Password backend and similar are **DEFERRED**.

## Trust boundary: config

`~/.config/kc/config.toml` is **human-owned trusted input**. The following two grant execution rights to whoever can write the config.

- `[git."HOST"].command`: the shell command `kc git-credential get` executes. It runs with the secret injected as env, so whoever can modify the config obtains that secret.
- `[backend.*]` external plugins: only the `kc-backend-*` registered in the config is executed.

Config file permissions must therefore be `0600` (kc's default when saving), and the file must not be placed in a repository, backup or sync target. There is no automatic discovery (e.g. running a command just because it is on PATH).

## Known environment constraints

- Keychain access failures reported in the Codex/Claude Code macOS sandbox (openai/codex#24204, anthropics/claude-code#44195) → fall back to the file/env path.
- An unsigned rebuild invalidates the binary-based keychain ACL → avoided by going through the `security` CLI.
