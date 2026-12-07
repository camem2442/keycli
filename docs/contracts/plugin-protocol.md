---
status: accepted
---
# External backend plugin protocol (v1)

`kc` invokes only a `kc-backend-<name>` executable that is **explicitly registered** in the config. A plugin that is merely discovered on PATH appears in `kc plugin list` but **is not executed automatically**.

## Execution model

- It spawns **one** subprocess per invocation.
- **stdin**: one line of JSON request + `\n`
- **stdout**: one line of JSON response + `\n` (secret values only here)
- **stderr**: human-readable logs (no secrets)
- **argv and environment variables**: no secrets. `kc` passes only `PATH`.

Default timeout 30 seconds. Adjust with `timeout = "5s"` in `[backend.NAME]`.

## Request (`v` = 1)

| `op` | fields | description |
|---|---|---|
| `handshake` | `backend` | config instance name |
| `list` | `backend` | |
| `get` | `backend`, `name` | |
| `set` | `backend`, `name`, `value_base64`, `note`, `expires` | `expires` is `YYYY-MM-DD` or null |
| `delete` | `backend`, `name` | |

## Response

Success:

```json
{"v":1,"ok":true,"protocol":1,"capabilities":{"can_write":true,"can_list":true,"needs_network":false,"interactive":false}}
{"v":1,"ok":true,"items":[{"name":"x","note":"","expires":null}]}
{"v":1,"ok":true,"value_base64":"..."}
```

Failure (`ok: false`):

| `errno` | kc exit code |
|---|---|
| `not_found` | 2 |
| `blocked` | 3 |
| `locked` | 4 |
| `denied` | 5 |
| other | 1 |

A plugin process is recommended to exit with **0** even on a protocol error and return `ok:false`. kc treats a crash, timeout or invalid JSON as 1.

## Binary location

1. If `command` is an absolute/relative path, that file
2. If `command` is only a name, `~/.kc/plugins/<name>` → PATH
3. If `plugin = "demo"`, search for `kc-backend-demo` in the same order

## config example

```toml
order = ["link", "env", "store", "vault"]

[backend.vault]
type = "external"
plugin = "1password"
timeout = "15s"
enabled = true
```

Example implementation: [examples/kc-backend-demo](../../examples/kc-backend-demo/main.go)
