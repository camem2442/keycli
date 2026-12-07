# policy deny — live enforcement verification (2026-11-08, macOS)

Scope: confirm that `kc`'s `allow`/`deny` rules apply on the **actual read paths** (`get`/`exec`/`ls`/`policy check`).
No value was printed; a **throwaway probe secret** was used instead of a real credential.

- Binary: `kc version v0.7.2-32-gb69c3b6 (b69c3b6)`
- Host: `SJ-Mac.local`, Darwin 27.2.0 arm64
- Agent: `KC_AGENT=cursor`
- Policy canonical source: `~/.config/kc/config.toml` (`allow = ["*"]` + deny list)

## Method

Stored `dev_policy_probe` with a fake value (`kc set --no-verify`) and repeated the same reads under three configurations.

1. **A** — live configuration (probe is not in the deny list)
2. **B** — `dev_policy_probe` added to `[policy.agent.cursor] deny` in the live configuration
3. **C** — invalid glob `dev_policy_probe[` added at the same location

A/B/C differ only by `KC_CONFIG`, and the canonical file was not touched.

## Results

### A. Allowed (probe not blocked)

| Command | Result |
| --- | --- |
| `kc get dev_policy_probe` | exit 0 |
| `kc exec --require --only dev_policy_probe -- true` | exit 0 |
| `kc ls --json` | `policy_denied=false` |
| `kc policy check dev_policy_probe` | exit 0 |

### B. deny applied

| Command | Result |
| --- | --- |
| `kc get dev_policy_probe` | **exit 5** |
| `kc exec --require --only dev_policy_probe -- true` | **exit 5** (blocked before the child process starts) |
| `kc ls --json` | **`policy_denied=true`** |
| `kc policy check dev_policy_probe` | **exit 5** |

### C. Invalid deny glob — all four paths

Measured binary: `kc version v0.7.2-38-g043029f (043029f)`.
The configuration is a copy of the live one with `bad[` added to `[policy.agent.cursor] deny`.

| Command | Result | Message |
| --- | --- | --- |
| `kc get github_agent` | **exit 1** | `Error: policy.agent.cursor.deny: invalid glob "bad[": syntax error in pattern` |
| `kc exec --require --only github_agent -- true` | **exit 1** | same (child not run) |
| `kc ls` | **exit 1** | same |
| `kc policy check github_agent` | **exit 1** | `kc: policy.agent.cursor.deny: invalid glob "bad[": …` |
| `kc rules` (diagnostic) | exit 0 | — |

It is not silently ignored; it fails, naming the agent, the list and the pattern.

On the earlier build (`b69c3b6`, at PR #31), the same commands ended with exit 1 at the **configuration load stage**.
The table above is the build after PR #32 and measures the behavior where the failure is reported per command.
Both builds share the conclusion that all four paths exit 1, but the failure point differs.

## Cleanup

- `kc rm dev_policy_probe` completed, nothing left in the list (20 total).
- The canonical configuration file was not changed (the temporary copy was deleted on exit).

## What this verification proves / does not prove

Proves:

- `deny` applies identically on the four paths `get`/`exec`/`ls`/`policy check`.
- `kc exec --require --only` **does not start the child process** on policy denial.
- An invalid glob is explicitly rejected at the load stage.

Does not prove:

- Use as a security boundary. `KC_AGENT` can be changed by a same-UID process, so this policy is a **mistake-prevention guardrail**.
- Simultaneous application by multiple agents, a real Codex/Claude single turn, Cloud Agent VM, the `kc push` path.
- Behavior against real credentials — the probe is a synthetic value.

## Status

| Item | Status |
| --- | --- |
| Mac local `cursor` policy enforcement (get/exec/ls/check) | **COMPLETE** (this scope) |
| Invalid glob rejection | **COMPLETE** |
| Multi-agent / Cloud / push E2E | **NOT VERIFIED** |
