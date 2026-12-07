---
status: accepted
owner: delivery
date: 2026-12-05
scope: research and P1 decision; no real-site or provider acceptance
---
# Agent browser login research (Apple Passwords · 1Password · CDP)

## Questions

1. How far can keycli take over the functionality of Apple Passwords and 1Password.
2. On the Mac, can a human keep using Apple Passwords autofill while a browser-console /
   computer-use agent finishes a web login without asking the user for authentication.

## Conclusion

- **An agent reading Apple Passwords directly is impossible.** The storage is the
  Data Protection keychain (iCloud Keychain), and third-party processes cannot read it
  without a signed entitlement and user presence (Touch ID). From macOS 26, a
  reverse-engineered helper is SIGKILLed on launch unless it is an allowlisted browser.
  Safari automation windows also cannot access AutoFill data.
- **1Password allows unattended reads via service accounts, but it is not adopted.**
  `op` CLI/Go SDK, vault scope, read-only, hourly/daily rate limits. Desktop app
  integration is unsuitable for unattended agents because of the Touch ID session
  (10 min idle / 12 hours). The user decision (2026-12-05) is **not to use 1Password
  but for keycli to replace it**. An `op` backend or service-account integration is a
  non-goal.
- **The core of agent login is not credential exposure but a fill broker.** Chrome
  CDP has no password-manager autofill API, so keycli must type directly on an approved
  site and return only status to the agent.

## Evidence

### Apple Passwords

| Fact | Source |
|---|---|
| Passwords app data is in the Data Protection keychain, and the `security` CLI supports only the legacy file keychain | [Apple StackExchange](https://apple.stackexchange.com/questions/476247/does-passwords-app-have-a-cli), [Figment](https://figment.so/icloud-keychain-api) |
| User-stored passwords and passkeys are in a system-managed access group that ordinary apps cannot read. Access requires a signed entitlement + user presence | [Figment](https://figment.so/icloud-keychain-api), [Security framework example](https://pkg.go.dev/github.com/asnowfix/secret) |
| On macOS 26+ a helper can run only in an allowlisted signed browser | [apwh](https://github.com/bryanmatteson/keychain-tools/blob/main/apwh/README.md), [apw](https://github.com/bendews/apw) |
| Safari WebDriver/MCP automation windows cannot access AutoFill or browsing history | [Apple WebDriver](https://developer.apple.com/documentation/webkit/about-webdriver-for-safari), [Safari MCP notes](https://readus247.com/safari-mcp-server/) |
| The official scripting path is File > Export (CSV) | [Apple Support](https://support.apple.com/guide/passwords/export-passwords-mchl35b12625/mac) |
| On macOS 26+, passkeys allow only user-initiated CXP transfer | [WWDC25](https://developer.apple.com/videos/play/wwdc2025/279/) |

Local check: macOS 27.2.1, `/usr/bin/safaridriver --mcp` present (Safari 27).
The constraint that an automation window cannot read AutoFill also applies to this environment.

### 1Password

| Path | Unattended | Scope | Constraint |
|---|---|---|---|
| Desktop app integration | ❌ | All accounts | Touch ID per terminal, 10 min idle / 12 hours ([security model](https://www.1password.dev/cli/app-integration-security)) |
| Service account | ✅ | Designated vault | Personal/Private/Employee unavailable, rate limit ([CLI](https://www.1password.dev/service-accounts/use-with-1password-cli)) |
| Go SDK v0.5.0 | ✅ | resolve/resolveAll | Requires Go 1.24, no passkey support ([pkg.go.dev](https://pkg.go.dev/github.com/1password/onepassword-sdk-go)) |
| Browser extension autofill | ❌ | — | No public API |

Local check: `op` 2.40.0, 1Password.app + Safari extension installed.
KeyCLI is Go 1.22, so a backend that shells out to `op` rather than the SDK is realistic.

### Browser automation

- Chrome CDP provides only input events (`Input.insertText`, `Input.dispatchKeyEvent`)
  and has no password-manager autofill command.
- Safari 27 MCP provides click, typing, DOM and screenshots, but cannot access stored
  passwords.
- Passkeys in the CDP virtual authenticator are test-only, and real iCloud/1Password
  passkeys cannot be exported or automated.
- CAPTCHA, push 2FA and new-device verification require human hand-off.

### Browser choice (2026-12-05)

**Decision: use Chrome stable + dedicated per-role profiles as-is.** Replacing the
rendering engine, lightweight engines (Lightpanda, Obscura) and agent browsers
(Opera Neon) are not adopted.

| Candidate | Verdict | Rationale |
|---|---|---|
| Chrome stable + dedicated `--user-data-dir` | **Adopted** | `browser-console` and `kc login` are already merged onto this surface. Chrome 136+ ignores the debugging port on the default profile, so a dedicated profile is required |
| Chrome for Testing / Playwright Chromium | CI and synthetic tests only | Pinned versions help reproducibility, but do not promote real-provider login verdicts to PASS |
| Lightpanda | Not adopted | It does not render, so visibility-based outcome verdicts do not hold. Its default behavior of persisting cookies and sessions across runs is contrary to the approved-origin boundary |
| Obscura | Not adopted (candidate for extraction use) | Its own engine means form submission, iframe and visibility behavior may differ from measured Chrome behavior |
| Opera Neon | Not adopted | Full Chromium + Opera features + AI layer gives no weight benefit and requires a $19.90/month subscription. `opera-browser-cli` sets the automation flag by default |

Reconsideration conditions:

1. When memory becomes a real bottleneck in bulk extraction or CI → consider a lightweight engine **for extraction only**.
2. When Chrome blocks CDP even on a dedicated profile → explore an alternative surface.
3. When agent-native features become a product requirement → experiment with Neon and similar, then decide on adoption.

Note: Chrome auto-updates. The measurement values below are based on Chrome 158, so
when the major version changes, re-run the local synthetic login smoke (`ok`/`signed_in` verdict).

NOT VERIFIED: running the `kc login` smoke with Lightpanda and Obscura, Neon's CDP
connection, and login behavior after clearing the automation flag. The non-adoption
verdicts in the table above rest on documentation and source evidence, not measured comparison.

## Decision (2026-12-05)

1. **Chrome CDP first.** Implement `kc login --cdp` as P1. Safari MCP is P2.
2. **One-time human approval per site, then autonomy within the allowlist after approval.**
   `[login."HOST"]` is the allowlist, and only `kc login approve` is used.
   `auto=false` means re-approval on every run.
3. **Values are not given to the agent.** `kc login` prints only status, and the
   keycli process types the password and OTP via CDP.
4. **The origin is verified against the actual URL reported by the browser.** Registrable
   domain, https, and exact match with the approved origin (scheme, host, port). The URL
   entered by the agent is not trusted. iframe forms are not supported.
   → **Updated in P2**: same-origin iframes (depth 3) are supported, and cross-origin is
   handed off as `needs_user:iframe_cross_origin`. The current contract follows
   [agent-login-v1.md](../contracts/agent-login-v1.md).
5. **No automatic bypass.** Missing CAPTCHA/passkey/OTP seed is `needs_user`.
6. **Apple Passwords: CSV round-trip only.** Real-time reads and autofill automation are non-goals.
7. **1Password is a replacement target.** Do not build an `op` service-account, SDK or
   Connect backend. Migration is implemented via the 1Password CSV export → keycli
   `import --format 1password-csv` path (verification with a real export file is
   NOT VERIFIED).

### 1Password replacement scope

- Replaced: login credentials, TOTP, note, URL/username, repository namespace.
- Not replaced: passkeys, shared groups, attachments, Watchtower, browser extension UI.
- Migration path: 1Password 8 CSV export →
  `kc import --format 1password-csv`. Header variations (`Url`/`Website`,
  `OTP`/`OTPAuth`/`One-Time Password`) are allowed, OTP is kept by default,
  and archived items are skipped by default. [Guide](../guides/1password-migration.md)

## Implementation scope (P1)

- `internal/login`: site/allowlist, origin verification, CDP client,
  input sequence, OTP follow-up step, result status, JSONL audit.
- `kc login`, `kc login approve|revoke|sites`.
- `internal/opcsv` + `kc import --format 1password-csv`: a one-time migration path
  without integrating 1Password (OTP kept by default, archived excluded by default).
- Tests: fill, OTP, origin rejection, CAPTCHA, passkey, missing OTP and
  value non-exposure with a fake CDP server. Runnable in Linux CI without a browser.
- Docs: [agent-login-v1.md](../contracts/agent-login-v1.md),
  [agent-login.md](../guides/agent-login.md).

## Verification status

| Item | Status |
|---|---|
| Unit and fake-CDP integration tests | PASS (local) |
| Linux CI (`verify.sh --suite all`) | NOT VERIFIED |
| Real Chrome + local synthetic login form | PASS (headless Chrome, `filled`, POST received, no values in logs) |
| Real provider site login | NOT VERIFIED (requires a disposable account) |
| Safari 27 MCP adapter | NOT IMPLEMENTED |
| 1Password `op`/SDK/Connect integration | NOT ADOPTED (replacement target) |
| 1Password CSV migration import | COMPLETE (source and unit tests); real 1Password export file **NOT VERIFIED** |
| Direct Apple Passwords read | BLOCKED (platform constraint) |
| Passkey automatic login | BLOCKED (platform constraint) |
| computer-use (AX/CGEvent) adapter | NOT IMPLEMENTED |

## Remaining risks

- The agent can read DOM values after logging in via CDP. The broker only blocks
  exposure in tool output. Strong isolation requires a dedicated browser instance.
- `filled` is not a successful login. A per-site success verdict needs a separate contract.
- The approval gate is a TTY/`--yes` guardrail, not a security boundary.
- The local synthetic form has been confirmed. Real-site React controlled inputs,
  two-step redirects and iframe logins are **NOT VERIFIED** until a provider smoke runs.
