---
status: proposed
---
# Storage (backends)

| kind | environment | write | notes |
|---|---|---|---|
| env | all | no | Environment variables already injected, such as Cursor cloud Secrets. `ls` shows only names registered as aliases, and `KC_*` internal variables are not subject to listing or lookup |
| file | all | yes | Single age-encrypted file, 0600, dedicated `.lock` flock + temp-file rename. Read-modify-write is serialized across processes. Key: `KC_KEY` → `~/.kc/receiver.key` (0600) → macOS keychain item `kc.age`/`kc` |
| keychain | macOS | yes (humans only) | Calls `/usr/bin/security`. Writes use `security -i` + hex `-X` (no plaintext in argv). ACL fixed with `-T /usr/bin/security` |

## keychain naming rules

- Write names are always stored under the `kc.secret.<name>` service. Names containing dots (`foo.bar`) are no exception, and a name that already has the `kc.secret.` prefix is used as is.
- Names allow only `[A-Za-z0-9][A-Za-z0-9._:#-]*`. Whitespace, quotes, backslashes and newlines are refused in order to block `security -i` command injection.
- `kc.age` is reserved exclusively for the age identity and is refused in `set`/`rm`/`get`.
- `ls` shows only valid names among `kc.secret.*`.
| external | all | implementation-dependent | `kc-backend-<name>`; executed only when registered in config and `enabled`. [Plugin protocol](plugin-protocol.md). Not executed on PATH discovery alone |

## macOS Keychain ACL

- **Items kc creates** (`kc.secret.*`, `kc.age`, etc.): `add-generic-password` includes `-T /usr/bin/security` so that **only `security(1)`** is the trusted party. Subsequent reads go through `security find-generic-password -w`, so **rebuilding the kc binary** does not require pressing "Always Allow" again for each kc.
- **Items created by other apps** (ai-core `local.study.ai.*`, legacy lecturetranscriber, etc.): kc is **read-only**. On the first read macOS may ask **once** for "Always Allow" (real-machine confirmation is `verify.sh --suite mac-smoke` — passed 2026-10-25). mac-smoke uses the **real `HOME`** and isolates only `KC_CONFIG` — a temporary `HOME` causes "keychain cannot be found".
- **age key (`kc.age`)**: the identity a human obtained with `kc init --print-identity` and similar is stored **once** in the keychain. Afterwards the file backend reads it under the same `-T` rule.

## Rules

- Default order `env → file → keychain`. `NeedsNetwork` stores are skipped for value reads and listing (`ls/get/exec/cp`) (the core does not use the network on the read path).
- If a keychain failure is due to the sandbox, exit code 3 plus the cause message. Inside the sandbox, `security` reports access denial as exit 44 + `SecKeychainSearchCreateFromAttributes: ... not valid`, so when this stderr is encountered it is mapped to **blocked (3)**, not "item not found" (2) (`internal/backend/keychain/errors.go`).
- If a keychain link exists on Linux, "there is no keychain in this environment" (code 3). Linux CI emulates it with `cmd/fakesecurity` + `allow_test_hooks`.
- ai-core items are exposed only through the [0003](../decisions/0003-aicore-keychain.md) read adapter (no automatic migration).
- Linux Secret Service and keyctl are unstable headless and are **DEFERRED**.
