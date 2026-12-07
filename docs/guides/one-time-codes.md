# One-time codes (TOTP)

`kc` stores 2FA seeds **the same way as other secrets** and computes codes when needed. The
calculator is `internal/totp` (RFC 6238), and the seed lives in a single `kind=otp` item.

## Storing

```bash
# From Apple Passwords CSV (explicit, since it is not kept by default)
kc import --format csv --input-file Passwords.csv --allow-plaintext --keep-otp

# Directly: otpauth URI or Base32 seed
kc set github_otp --kind otp        # otpauth://totp?... or a seed at the value prompt
```

- The value is an `otpauth://totp/...` URI or a Base32 seed. If it is not a URI, the defaults
  are SHA1, 6 digits, 30 seconds.
- `otpauth://hotp` is rejected (counter synchronization is not supported).
- Apple's label-less form (`otpauth://totp?secret=…`) is also accepted.
- Do not move the seed into a note. A note is metadata readable via `kc ls --json`.
- Re-storing (replacing) the same name keeps `kind=otp`, and provider validation is skipped
  here as well. `--kind none` returns it to unclassified.

## Getting a code

| Method | Use | Note |
|---|---|---|
| `kc cp NAME --otp` | Human paste | Copies the current code instead of the value, auto-clears after 30 seconds |
| `kc exec --otp NAME -- CMD` | Scripts | Injected only into the child env `NAME_OTP`. No argv, no logs |
| `kc otp NAME` | Terminal check | Prints **only when stdout is a TTY**. Pipes need `--stdout` |

```bash
kc cp github_otp --otp
kc exec --otp github_otp -- ./login.sh      # child env: GITHUB_OTP
kc otp github_otp --at 2030-01-01T00:00:00Z  # compute for a past/future instant (for tests and verification)
```

The environment variable name is the name uppercased, non-alphanumerics replaced with `_`, and
`_OTP` appended (`github_otp` → `GITHUB_OTP`, `github_2fa` → `GITHUB_2FA_OTP`).

`kc exec`'s default full injection **skips** `kind=otp` items. This is so the seed does not
leak into the child environment. To include it, inject only the code with `--otp` or name it
explicitly with `--only`.

`kc otp` does not print to a pipe for the same reason. If the 6 digits remain in an agent
session, CI log or `tee`, a 30-second password becomes a permanent record. 1Password CLI's
`op item get --otp` always writes to stdout, so kc did not adopt that behavior as its default.

## Security boundaries

- Storing the password and the TOTP seed in the **same store on the same machine** effectively
  turns 2 factors into 1. If one device is compromised, both are. kc allows this trade-off for
  convenience, but for important accounts it is better to keep the seed only in a phone
  authenticator app.
- kc policy (`[policy.agent.*]`) is a **guardrail** that can be bypassed with `KC_AGENT`, not a
  boundary. For `kind=otp` items, blocking agent reads with `*_otp` and `*2fa*` deny rules is
  recommended.
- `kc audit` records only the command name, not codes or seeds.
- `--at` is for deterministic testing. Since it means a real code can be regenerated for a past
  instant, do not log `--at` together with its result.

## Verification status

- RFC 6238 standard vectors (SHA1/256/512), label-less URIs, defaults, HOTP rejection, no seed
  exposure in error messages, step boundaries: `go test ./internal/totp` **PASS**.
- Comparison against an independent implementation (Python stdlib) with 218 codes (27 parameter
  combinations × 8 instants, including step boundaries, Apple label-less URIs and lowercase
  seeds): **match 218/218**.
- TTY boundary: prints on a real pty, rejects a pipe, allows `--stdout` — **measured PASS**.
- Submitting kc codes to an independent TOTP validator (±1 step) via `kc exec --otp`:
  **accepted (HTTP 200)**, wrong-code control rejected (401), no seed in the child env. This is
  a local validator, not a real provider.
- `kc otp`, `exec --otp`, `cp --otp`, no-seed-injection: Linux integration test **PASS**
  (synthetic seeds).
- End-to-end entering a code on a real provider login screen: **NOT VERIFIED** (substituted by
  the validator).
- Automatic fill and periodic output (S3) are recorded as deferred with reasons in the
  [plan](../planning/keycli-otp-s3-watch-20261126.md).
