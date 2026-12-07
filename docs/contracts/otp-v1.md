---
status: draft
owner: delivery
date: 2026-12-05
scope: OTP generation contract (TOTP, HOTP, Steam); no provider acceptance
---

# keycli OTP contract v1

`kc otp`, `kc cp --otp`, `kc exec --otp` and `kc login` use the same one-time
code rules. The seed exists only in the secret backend, and this document fixes
the **behavior**, not the value.

## 1. Input formats

| input | interpretation |
|---|---|
| `otpauth://totp/...` | RFC 6238. `algorithm` (SHA1/256/512), `digits` (6–8), `period` (1–300) |
| `otpauth://hotp/...` | RFC 4226. `counter` (0 or greater, default 0) |
| `...&encoder=steam` (totp) | Steam Guard. The secret is Base64; SHA1, 30 seconds, 5 characters fixed |
| bare Base32 | TOTP defaults (SHA1, 6 characters, 30 seconds) |

- Query values are decoded with `%XX` but `+` is left as-is (Base64 secrets).
- Steam secrets are **Base64 only**. There is no Base32 fallback, because a
  Base32 string also decodes validly as Base64 and could silently become a
  different key.
- Error messages do not repeat the seed.

## 2. HOTP counter

HOTP repeats the same code if the counter is reused, so the counter is reserved
and persisted **before** emitting a code.

- State file: `~/.kc/otp-state.json` (**0600**, temp+rename, `flock`).
- The state key is `Resolver.CanonicalName` folded to lowercase. Alias and
  canonical, `Bank.otp` and `bank.otp`, share the same counter/step.
- Schema: `{"v":1,"entries":{"NAME":{"counter":N,"step":S,"updated_at":"…"}}}`
- The counter used = `max(stored counter, URI counter)`. If the URI is ahead it
  skips forward, and if the URI is behind it does not rewind.
- If the file is corrupted or has a different version, it fails **without
  overwriting**.
- Even if the step that emits the code (clipboard, child process, browser input)
  fails, the counter is already consumed. This skips codes rather than reusing
  them, which is safer.
- Restoring the state file from a backup also rolls the counter back. The server
  is the final judge; keycli guarantees only monotonic increase within the same
  file.

## 3. TOTP reuse

For TOTP, the server rejecting reuse is the last line of defense. keycli records
the last emitted step as an additional measure.

- `kc otp --fresh` does not print a code if the step was already emitted; it
  returns exit 3 (`blocked`) and `retry in Ns`.
- The default is off. It is normal for a human to see the same code again.
- `kc login` computes a fresh code on every run and advances the counter for
  HOTP.
- `--at` applies only to TOTP/Steam and is a usage error for HOTP.
- `--fresh` and `--at` cannot be used together (reserving a future step blocks
  the current step).

## 4. Output boundaries

- `kc otp` prints the code only on a TTY and does not write to a pipe without
  `--stdout`.
- `kc cp --otp` sends the code only to the clipboard and does not write to
  stdout.
- `kc exec --otp` injects the code only as a child environment variable.
- `kc login` does not print the code.

## 5. Known limitations

- Clock drift is not corrected. If needed, specify the computation time with
  `--at`.
- Steam Guard device approval and trade confirmation are not supported.
- HOTP/Steam seeds are not synchronized with other devices.
- Real provider login acceptance is **NOT VERIFIED**.
