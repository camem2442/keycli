---
status: accepted
date: 2026-10-24
---
# 0001 Design choices

| Decision | Reason | Rejected alternative |
|---|---|---|
| Build a new tool | No single tool solves Mac + headless Linux + sandbox + keychain links + clipboard together | envchain (Mac only), 1Password `op` (paid, network), `~/.secrets.env` (owner wants a program) |
| Go, no CGO | Needed for Linux cloud, single binary, cross-compilation | Swift (Mac only), Rust (too heavy for a personal tool), zsh (limited extensibility) |
| Pull on demand | Same friction, less constant exposure | Export everything at shell startup |
| Keychain via `/usr/bin/security` | ACLs survive rebuilds, no CGO needed | 99designs/keyring keychain (cgo only), native API + Developer ID signing |
| age for the file store | Pure Go, simple | JOSE (keyring file), GPG (gopass) |
| `get` is free for agents too | The top priority is "pull and use it immediately" | TTY-only get (research proposal) |
| Leave allow rules, audit and redaction out | Bypassable, so they only add friction. Only reserve a middleware slot | A policy layer from the start |
| Command `kc`, repository/package `keycli` | Confirmed on 2026-10-24 on the SJ Mac that no `kc` command, alias or function exists and there is no Homebrew formula/cask. Keep the short command and avoid search and package collisions with the long name | `kc` alone (hard to search, future collision risk), long name alone (typing friction) |
| Transfer in the order platform secrets → push → dotenv → age | Per the official docs, direct registration works via the Cursor API and `gh secret set -f -`; syncing the whole store exposes everything if even one target leaks | Store + `KC_KEY` sync, manual web entry only |
| Network only for `push` | Reads must work in sandboxes and offline, and sending is run by a human on the Mac | Forbid entirely (no push possible), allow entirely |
| Destinations are a separate `Target`, not the store | Write-only, remote and list semantics differ, so the interface stays clean | Add `Push` to the store |
| Extensions are external executables | Keeps the core light, language-agnostic | hashicorp/go-plugin (overkill) |

## Settled questions

- Name: command `kc`, repository/package `keycli`, both names installed (table above). Collisions with cloud Linux images and the kubectl alias are **NOT VERIFIED**; `kc doctor` warns about PATH collisions.

- Transfer: [transfer contract](../contracts/transfer.md). Team-level Cursor API and bulk dotenv paste are **NOT VERIFIED**.

## Open questions

- When to register in workspace-infra.
