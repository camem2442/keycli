---
status: accepted
date: 2026-12-05
---
# 0008 — State files are written atomically with a sidecar lock

## Context

- `config.toml` is a human-owned trust input. It holds approvals, policy and exec commands, so a truncated file or an intermediate state can make later commands lose approvals or run the wrong thing.
- The old `config.Save` overwrote the target file directly with `os.WriteFile`. Meanwhile `store.age`, `passkeys.json` and `otp-state.json` already used temp+rename but had no directory fsync or shared helper.
- Approval commands rewrite the entire config they read at startup, so when two commands run at once the last write can win.

## Decision

1. Add `internal/statefile` with `WriteAtomic` (temp → chmod → fsync → rename → best-effort directory fsync) and `WithLock` (`flock` on the sidecar `path+".lock"`).
2. `config.Save`, `passkey.Save` and `otpstate.Save` use these helpers.
3. The lock serializes the **write section**. Read-modify-write commands such as approvals use `config.Update(home, fn)`. Inside the lock, `Update` re-reads the current file, applies `fn`, then writes atomically. Use `config.Save`, which overwrites the whole document with values read earlier outside the lock, only when the caller guarantees the merge.
4. Ignore directory fsync when the platform or filesystem does not support it (`EINVAL`, `ENOTSUP`). The rename itself is already atomic.

## Outcome

- Even after a crash or a concurrent write, a state file is left as either the previous document or the new one.
- Config changes from `link`, `login`, `passkey` and `setup-git` go through `Update`, so approving different items at the same time does not make either disappear.
- When two commands change the same key at the same time, the last write wins. That is a conflict of user intent, not something to merge.
- When nothing changed, `fn` returns `config.ErrNoChange` and the file is not re-encoded. Re-running does not erase comments the user added or fields absent from the Go structs.
- New state files can reuse the same helpers.
