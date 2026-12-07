---
status: accepted
date: 2026-10-24
---
# 0004 External backend plugins

## Context

M5 must allow attaching network or GUI stores such as 1Password and Bitwarden without putting them in the core. [0001](0001-design-choices.md) rejected hashicorp/go-plugin.

## Decision

| Item | Choice | Reason |
|---|---|---|
| IPC | subprocess + stdin/stdout JSON (v1) | Similar to docker-credential-helper, no CGO or RPC framework needed |
| Invocation unit | a new process per request | Simplifies state leaks and deadlocks, delegates timeouts to `exec` |
| Activation | only config `[backend.*]` + `type = "external"` | PATH discovery alone **never** executes anything |
| Secret passing | `value_base64` in JSON on stdin | argv, env and stderr are forbidden ([AGENTS.md](../../AGENTS.md)) |
| Registry | the existing `backend.Register("external")` | Same as resolver order and `NeedsNetwork` skipping |
| Discovery | `kc plugin list` scans PATH + `~/.kc/plugins` | Shows enabled state and handshake capabilities |

## Rejected

- Long-lived connection sessions: timeouts and version negotiation get complex
- go-plugin / gRPC: conflicts with deployment, CGO and the light-core goal
- Automatic registration of PATH plugins: risk of unintentional code execution

## Contract

[plugin-protocol.md](../contracts/plugin-protocol.md)
