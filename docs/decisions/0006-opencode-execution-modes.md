---
status: accepted
date: 2026-10-27
---
# 0006 — OpenCode execution modes and the KC-22 background service

## Context

- In v0.6.0 we wired OpenCode to use `PROXY_API_KEY` (alias `vertex-byok-proxy`) via `kc wire opencode-vertex` and `kc exec` env injection ([cli.md](../contracts/cli.md), [agents.md](../guides/agents.md)).
- KC-18: the `opencode run --standalone` + `kc exec` path is **COMPLETE** — the child process sees the env, so `{env:PROXY_API_KEY}` resolves.
- KC-22 / PR [#11](https://github.com/camem2442/keycli/pull/11): with `opencode run` **without** `--standalone`, the OpenCode **background service** resolves the Bearer. The `kc exec` child env is not delivered to the daemon, so the proxy fails with `Missing Bearer`. PR #11 addresses this by **persistently merging** `PROXY_API_KEY` into `service.json` and restarting the service.
- [security-model.md](../contracts/security-model.md) aims to prevent **plaintext tokens being left on disk**. Writing the Bearer into OpenCode `~/.config/opencode/service.json` is **persistent plaintext storage** even at `0600`, and `kc exec` changing shared daemon configuration without the user's knowledge is an **implicit mutation**.
- v0.7 roadmap V07-A2 / KC-41: **freeze the execution mode contract in an ADR**, and **do not put KC-22 on the default path**.

## OpenCode execution modes (3 types)

| Mode | Example invocation | Where the Bearer is resolved | `service.json` | v0.7 policy |
|------|-----------|------------------|----------------|------------|
| **Standalone run** | `kc exec --only vertex-byok-proxy,PROXY_API_KEY -- opencode run --standalone …` | Same process (standalone server) | **unchanged** | **default, recommended** |
| **Standalone interactive** | `kc exec … -- opencode --standalone` | Same process | **unchanged** | Supported (interactive) |
| **Shared background service** | `kc exec … -- opencode run …` (no `--standalone`) | `opencode service` daemon | Managed by OpenCode; **kc writing secrets requires an opt-in contract** | **forbidden by default, opt-in only** |

Common premises:

- `kc wire opencode-vertex` sets the provider `apiKey` to `{env:PROXY_API_KEY}`, and the **value comes from the kc store + `kc exec` injection** as the canonical source.
- `kc exec` children can read secrets — strong OS isolation is outside v0.7 scope ([security-model.md](../contracts/security-model.md)).

## Decision

### 1. `--standalone` is the default

- **OpenCode examples in docs, guides and agent rules assume `run --standalone` (or `--standalone`)**.
- When `kc exec` wraps `opencode` it **does not automatically choose non-standalone or strip `--standalone`**.
- Keep the KC-18 path as the v0.7 **operational default**.

### 2. The shared background service is opt-in only

Using non-standalone `opencode run` together with `kc exec` requires **explicit opt-in by a human**. It is allowed only when all of the following hold.

| Requirement | Detail |
|------|------|
| Explicit opt-in | Environment variable or CLI flag (the implementation name is decided in the KC-22 PR). **Default off.** |
| Notice | On opt-in, stderr and docs state that **a plaintext Bearer may be left in `service.json`**, that the shared daemon stops/restarts, and how concurrent `opencode` users are affected |
| Scope | Limited to non-standalone `opencode run`; bare `opencode`, `service *`, `--version` etc. are not sync targets (consistent with the PR #11 review) |
| argv | Secrets never go into argv ([AGENTS.md](../../AGENTS.md)); log and error output redacted when merging the file |
| Acceptance | Do not land default-on sync code on main before a Mac non-standalone single-turn + service recovery scenario is **COMPLETE** |

**Implicit `service.json` updates are forbidden.** If the background service secret persists through `kc exec` alone, that violates this ADR.

### 3. Recommended alternative: a dedicated server + `--server` (service.json unchanged)

When the same UX as the background service is needed, prefer a **dedicated OpenCode server** started with `kc exec` plus a client `--server`, **instead of the shared global daemon**.

```bash
# Example: one terminal — env exists only in the kc exec child
kc exec --only vertex-byok-proxy,PROXY_API_KEY -- opencode serve --hostname 127.0.0.1 --port 4096

# Another terminal — the Bearer is only needed in the server env; the client needs just the URL
opencode run --server http://127.0.0.1:4096 …
```

- kc does not touch `service.json`.
- Lifetime is tied to the terminal/session the user opened (less secret accumulation in a persistent daemon).

Concrete flag and subcommand names follow the OpenCode upstream CLI; keycli makes **this pattern the documentation canonical**.

### 4. Handling PR #11 (KC-22)

| Item | Decision |
|------|------|
| **v0.6.0 / v0.7.0 default releases** | Do **not merge** PR #11 (current form: automatic service sync on `opencode run`) |
| **PR #11 code** | Rescope as **Defer → v0.6.1 opt-in path**, then a **narrow merge** candidate. Remove automatic sync; consider merging only when the §2 opt-in, notice and acceptance conditions are met |
| **Blocking conditions** | No opt-in, default-on sync, incomplete Mac non-standalone acceptance, implicit persistent storage that contradicts the security model |
| **Alternative** | If the opt-in implementation slips, **close** the PR and keep only the §3 `--server` workflow (the KC-22 feature becomes DEFERRED; standalone already works) |

The `cursor/kc22-opencode-service-env-0640` branch may be kept as an implementation reference and test harness, but **it is not merged into main before this ADR is accepted** (user and KC-41 decision).

### 5. Documentation and contract consistency

- [security-model.md](../contracts/security-model.md): a persistent Bearer in OpenCode `service.json` is a **known risk**; allowed only on opt-in and at the user's own responsibility.
- [planning/roadmap.md](../planning/roadmap.md) / HANDOFF: the OpenCode default path is standalone; KC-22 is marked opt-in or DEFERRED.
- In the implementation, the background sync hook in `internal/cli/exec.go` is a **default no-op** and runs PR #11-style logic only on opt-in.

## Rejected

| Alternative | Reason |
|------|------|
| Default to non-standalone and always enable service sync | Security-model conflict, implicit mutation and shared daemon operational risk |
| Merge PR #11 into v0.6.1 without a contract change | Plaintext persistence and polluting the default path |
| kc acting as a central OpenCode secret server | [0001](0001-design-choices.md) — keycli is a resolution and delivery layer, not a central secret server |
| Handing `kc get PROXY_API_KEY` to agents | [agents.md](../guides/agents.md) — `kc exec` is the default |

## Outcome and verification

| Item | Status |
|------|------|
| ADR text (KC-41) | **COMPLETE** |
| PR #11 merge | **BLOCKED** (this ADR's conditions are not met) |
| KC-22 opt-in implementation + Mac non-standalone | **NOT VERIFIED** |
| Standalone OpenCode single turn (KC-18) | v0.6 acceptance **COMPLETE** (project record) |
| §3 `--server` workflow E2E | **NOT VERIFIED** |

## Related

- GitHub PR [#11](https://github.com/camem2442/keycli/pull/11) — KC-22 (hold)
- Project: `keycli-v07-architecture-roadmap.md` § OpenCode, KC-41 / V07-A2
- Prior decisions: [0001](0001-design-choices.md) (network and transfer), [0005](0005-m6-audit-policy-middleware.md) (exec path audit)
