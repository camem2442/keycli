---
status: deferred
---
# S3 — Auto-fill and periodic output (deferred)

This document records why **S3** among the `kc` TOTP extensions (keeping a code on
screen or automatically filling it into another app) is not being built now, and
what conditions would reopen it. What is implemented goes only up to **S2**
(`kc otp`, `cp --otp`, `exec --otp`) — [one-time code guide](../guides/one-time-codes.md).

## Scope candidates

| Candidate | Content | Screen exposure |
|---|---|---|
| `kc otp NAME --watch` | keep redrawing the code with the remaining seconds | always on |
| `kc otp --qr` | show the seed again as a QR code (enroll another device) | the seed itself |
| Browser and desktop auto-fill | macOS AutoFill integration, keyboard event injection | inside the app |
| Apple Passwords auto-sync | watch iCloud state and refresh the seed | none |

## Reasons for deferral

1. **The screen and log exposure surface grows.** S2 sends the code exactly once,
   to the clipboard or a child env. `--watch` redraws the code every 30 seconds, so
   it is continuously exposed to screen recording, pairing and remote support sessions.
   This directly conflicts with why `kc otp` refuses piped output by default.
2. **Auto-fill requires OS permissions.** macOS AutoFill/accessibility event injection
   needs TCC approval and real-device verification, and cannot be replaced by fake tests
   on Linux or a VM. The current verification budget covers only synthetic seeds and
   Linux integration.
3. **It pushes the collapse of two factors further.** Once auto-fill works, humans no
   longer read and move the code themselves, making "password and seed on the same
   machine" the default configuration. To keep S1 (seed backup only) as the recommended
   default, automation must be opt-in, and the cost of that opt-in is the core of S3.
4. **Apple Passwords already does it.** On macOS and iOS the Passwords app fills codes
   through AutoFill. There is little gain in kc implementing the same thing a second time.

## Conditions to revisit

- When several `kind=otp` entries actually accumulate and there is evidence that
  `cp --otp` is a bottleneck
- When the macOS AutoFill/TCC verification budget is secured and real-device evidence
  can be produced under `native-acceptance` criteria
- When a design separating the secret store from the second factor (e.g. the seed on a
  phone, kc receiving only the code) is decided first

## Constraints to honor if built

- Off by default. `--watch` only with an explicit flag + TTY. Reject pipes and redirects.
- `--qr` does not write the seed to stdout; it draws only on a TTY and attempts to clear
  the screen on exit.
- Auto-fill is separated into its own binary and permissions, and the kc core handles only
  reading the seed.
- Leave only the `otp` action name in `kc audit` (no code or seed). Policy deny applies as-is
  at the seed read point.
- Do not mark "auto-fill works" as PASS without real-device evidence.
