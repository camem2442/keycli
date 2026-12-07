---
status: accepted
---
# 0005 — M6 audit and policy middleware

## Context

When agents pull secrets with `kc get`/`exec`, we need **traceability** and **protection against reading an excessive number of names**. Since M1 only the `internal/middleware.Lookup` type existed; M6 wires the first two implementations into the resolver.

## Decision

1. **Chain position** — every value read passes through the `middleware.Chain` in `Resolver.Get`/`GetWithSource`. The order is the `config.middleware` array (first entry outermost). When empty there is no chain, which is the previous behavior.
2. **Audit** — append-only JSONL, default `~/.kc/audit.log`, `0600`, single rotation to `audit.log.1` when `max_bytes` is exceeded. Record: ts, command, name, source, outcome, agent, pid, ppid, cwd. A write failure blocks a successful read only when `audit.required=true`.
3. **Policy** — only `[policy.agent.<id>] allow = [...]` is deny-by-default. If the whole policy section is absent, everything is allowed. A denial returns `kcerrors.ExitDenied` (5) and audit `outcome=denied`.
4. **Agent identification** — `KC_AGENT` first, then environment hints (Cursor/Claude/Codex/CI/TTY `human`). The table is in [agents.md](../guides/agents.md).

## Alternatives

- Enforce policy at the kernel/sandbox level — rejected because it means nothing for agents running under the same UID.
- Audit to syslog — a local file is simpler for both agents and humans.

## Outcome

- Linux `./verify.sh --suite all` **COMPLETE**
- mac-smoke and real agent policy operations are **NOT VERIFIED**
