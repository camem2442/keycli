# Agent browser login

Fills login forms on approved sites through the Chrome DevTools Protocol (CDP).
The agent receives only a `filled`/`needs_user` status and never the password or OTP code.

Contract source of truth: [agent-login-v1.md](../contracts/agent-login-v1.md).

## 1. Approve a site (first time only)

```bash
# The login password and OTP seed must already be stored
kc set gh-login --kind login --url https://github.com --username octocat
kc set gh-login.otp --kind otp        # optional

kc login approve github.com --credential gh-login
kc login sites
```

- Run `approve` in a terminal, or pass `--yes` in a non-interactive run. When the user has requested the login and the credential is already stored, the agent may run `approve` itself; no separate user approval is required.
- The approval is recorded under `[login."github.com"]` in `~/.config/kc/config.toml`.
- Remove it immediately with `kc login revoke github.com`.
- Approving with `--no-auto` requires human confirmation on every run.
- On sites where the second step offers a passkey by default and hides the code field,
  `--otp-path` approves the click sequence that selects the method. See section 5 below.
- If a site has multiple accounts, label them with `--account`. The label is used only
  inside keycli and is not sent to the site. Labels may appear in output and audit logs,
  so use an alias such as `primary` instead of an email. The account label in `status` is
  the requested value, not a verified identity of the currently signed-in account.

```bash
kc login approve example.com --credential demo-primary --account primary
kc login approve example.com --credential demo-secondary --account secondary

kc login --site example.com --account primary --cdp http://127.0.0.1:9222 --json
kc login status --site example.com --account secondary --cdp http://127.0.0.1:9222
```

## 2. Agent: log in

Launch Chrome with a **dedicated profile** that keeps the session. Using the same
profile as the browser-console skill lets console automation and the login broker share
the same session.

```bash
open -na "Google Chrome" --args --remote-debugging-port=9222 \
  --user-data-dir="$HOME/.local/share/browser-console/profile"
```

After navigating to the login page, **pass only the HTTP endpoint**. `kc` picks the page
belonging to the approved site from `/json/list` on its own.

```bash
kc login --site github.com --cdp http://127.0.0.1:9222 --json
```

- If exactly one page belongs to the site, it uses that tab.
- If there is no page or more than one, it does **not guess**; it exits with code 64 along with the candidate list.
  In that case, specify `webSocketDebuggerUrl` directly:
  `kc login --site github.com --cdp 'ws://127.0.0.1:9222/devtools/page/ABC…'`.
- `--cdp` allows loopback only. Remote hosts, browser targets and userinfo are refused.
- The session (cookies) stays in **this profile**. `kc` does not read or store cookies.
  Once the first login completes, the session continues with the same profile afterwards.

Result:

```json
{"v":1,"status":"filled","site":"github.com"}
```

A **two-step form** (an identifier page, then a password page) is filled in one run: keycli
types the approved username, submits, waits for the password field on the same exact origin and
continues. It only accepts an identifier when the field carries a strong hint
(`identifier`, `email`, `username`, and the localized ID and phone-number labels), and it never presses Enter when the first
page has no submit control, so an unrelated form such as a newsletter signup is left alone.

When a human is needed:

```json
{"v":1,"status":"needs_user","site":"github.com","reason":"captcha"}
```

### Together with browser-console

If the browser-console skill has already launched Chrome, use the same profile and tab as is.

```bash
S=~/.agents/skills/browser-console/scripts
PY=~/.local/share/browser-console/venv/bin/python
$PY $S/browser.py launch --url https://github.com/login
kc login --site github.com --cdp http://127.0.0.1:9222 --json
$PY $S/browser.py minimize
```

- The login stays in the profile, so on the next run `kc login` fills the form directly.
- `browser.py quit` closes only this profile's Chrome.

Agent handling rules:

- `ok`: the page left the form and showed a session indicator, confirming the login.
- `filled`: submission completed but there is no verdict (`login_unconfirmed`/`still_on_form`).
  Do not conclude success; check with `kc login status`.
- `rejected`: the page showed an authentication failure (exit 1). Do not retry with the
  same value; ask the user to confirm the credentials.
- If the second-step page asks only for a code, run `kc login` again. That run does not
  read the password and fills only the OTP.
- `needs_user`: show the browser to the user and convey the reason.
  `passkey`/`captcha`/`otp_missing`/`iframe_cross_origin` are not bypassed automatically.
  Record the handoff for **that tab**, then leave the profile alone until the user is done:

  ```bash
  $PY $S/browser.py handoff mark --target <target from --json> --origin https://id.example.com --reason captcha
  # user signs in; then, with the same tab and origin:
  $PY $S/browser.py handoff clear --target <target> --origin https://id.example.com \
      --generation <generation from handoff show> --resume
  ```

  While it is open, that profile refuses every Playwright connection
  (`HOLD_HANDOFF`, exit 3); `browser.py tabs` and `handoff show` still work. A
  timeout or a restart does not clear it.
- The identifier step is not a separate approval: it uses the same username as the password step.
- `needs_approval`: run `kc login approve …` (the agent may do this itself when the user requested the login and the credential is already stored).
- `denied`: do not retry without a policy change.

## 3. Checking session status

```bash
kc login status --site github.com --cdp http://127.0.0.1:9222 --json
```

```json
{"v":1,"status":"signed_in","site":"github.com"}
```

It reports one of `signed_in`/`signed_out`/`mfa_prompt`/`captcha`/`unknown`.
`mfa_prompt` covers not only code entry but also WebAuthn and security-key steps.

`unknown` is not "signed out". If the site lazy-loads the logout control or hides it
inside a menu, `unknown` appears even while signed in (for example, the GitHub dashboard
has only `meta[name=user-login]`, with no logout link or form in the DOM). For automatic
re-login decisions, use only `signed_out` as a retry signal and hand `unknown` to a human.
This command **does not read credentials** and does not type, click or submit on the page.
It is used to confirm after `filled` and to check state before logging in.

On a cold login page, if a page evaluation fails once or the fields are replaced shortly
after (React hydration), it retries briefly internally. If it still fails, it reports
`failed` + `detect_failed`/`username_failed`.

## 4. Checking and troubleshooting

```bash
kc login --site github.com --dry-run --json   # no value read, no CDP connection
kc login sites --json                         # approval list
kc login approve github.com --credential gh --force --yes   # change an existing approval
kc audit --since 1h                           # credential read audit
```

| symptom | cause |
|---|---|
| `needs_approval` | site not approved, or `auto=false` |
| `failed` + `origin_mismatch` | the browser is not on the approved **exact** origin |
| `needs_user` + `origin_changed` | the page moved to another origin right before the password entry |
| `needs_user` + `no_password` | there is no login form even in a same-origin document, or the identifier step had no submit control |
| `needs_user` + `iframe_cross_origin` | no username, password or code field was found and a cross-origin frame is present (a human handles it) |
| `failed` + `cdp_unreachable` | `--cdp` is not a loopback page target |
| `no open page belongs to this site` | the endpoint is open but no tab belongs to that site — open the login page first |
| `2 pages belong to this site` | more than one tab belongs to the same site — specify `webSocketDebuggerUrl` directly |
| `needs_user` + `no_username` | `--username` or `kind=login` metadata is required |
| `needs_user` + `otp_missing` | there is no OTP seed item (specify it with `--otp`) |
| `needs_user` + `otp_path_missing` | the `--otp-path` step is not on screen — check the text or let a human choose the method |
| `needs_user` + `captcha` | CAPTCHA or Cloudflare Turnstile. A widget that appears after submit is also rechecked right after the failure text |
| `filled` + `login_unconfirmed` | no evidence of a session indicator or URL change after submit → check with `kc login status` |
| `filled` + `still_on_form` | the password field is still visible after submit (validation failure or JS delay) |
| `rejected` | the page showed an authentication failure → fix the credentials and retry |

## 5. Per-site second-step path catalog

Some sites offer a **passkey by default** in the second step and hide code entry behind a
menu such as `More options`; the exact visible control texts are approved in order in
`--otp-path`, keycli performs only those clicks, and fills the OTP once the code field
appears. The passkey itself is still not automated.

```bash
kc login approve github.com --credential github.com-camem2442-gmail.com \
  --otp github.com-camem2442-gmail.com.otp \
  --otp-path "More options" --otp-path "Authenticator app" --yes
```

| site | `otp_path` | checked on | notes |
|---|---|---|---|
| `github.com` | `["More options", "Authenticator app"]` | 2026-12-06 | `/sessions/two-factor/webauthn` → `/sessions/two-factor/app`. If the on-screen text changes, it stops safely with `otp_path_missing`. |
| `nid.naver.com` | none | re-checked 2026-12-08 | The form holds a passkey-login control before the real submit button; a containing label match clicked the passkey one and the page cleared the password. Submit controls now prefer an exact label, then a real submit input, and never pick a passkey or SSO control. A failed submit injects the site's own image captcha (`img#captchaimg` + `input#captcha`), which is reported as `needs_user` + `captcha` instead of `login_unconfirmed`. |
| `accounts.google.com` | `["다른 방법 시도", "비밀번호 입력"]` | 2026-12-06, re-checked 2026-12-08 | `/challenge/pk` (passkey) → `/challenge/selection` → `/challenge/pwd` → second-factor screen. A two-step-verification account does have a password step on this path, but the second factor is still a human handoff (`passkey`/phone/SMS). On 2026-12-08 Google's challenge pages rendered the method choice several seconds late, so the automatic clicks timed out with `otp_path_missing` and a human chose the method. |

- A step clicks only a **visible control with an exact match** (no partial matches, no hidden elements).
- At most 5 steps. Add a new site only after confirming the text on the real screen, and record the checked-on date.
- If the text changes, do not guess; hand it to a human with `needs_user:otp_path_missing`.

## 5b. Registering an authenticator app (TOTP seed)

A passkey, security key or phone prompt is a human step on every login. When the provider also
offers an authenticator app, registering it once gives an OTP seed that `kc login` types
automatically, and the human step disappears.

The procedure is the same for every provider; only the settings URL and the on-screen labels
differ. The seed is read from the clipboard and never printed.

1. Sign in as the account that gets the seed: `kc login --site HOST --account LABEL`, then let a
   human finish the second factor that is already enrolled.
2. Confirm the account on screen before touching security settings. When several accounts share a
   profile, open the provider's settings page with the index that shows the intended address
   (Google: `?authuser=N`) and read the address, do not assume it.
3. A human re-authenticates, chooses the authenticator-app option and copies the **setup key**
   text. Do not photograph or decode the QR code: it contains the same secret, and an image in an
   agent session is a leaked secret.
4. Store the key. The script normalizes case and spacing, rejects anything that is not Base32 and
   clears the clipboard only after a successful save:

   ```bash
   scripts/otp-enroll.sh store accounts.google.com-NAME.otp
   ```

5. Finish the provider's verification field with a code from the same seed. The script puts a
   fresh code on the clipboard and prints only its length, so the human pastes it with the
   keyboard:

   ```bash
   scripts/otp-enroll.sh check accounts.google.com-NAME.otp
   ```

6. Record the site, account, date and that the provider accepted the code in the evidence
   document. The `otp` entry defaults to `<credential>.otp`, so no approval change is needed.

Invariants for this procedure:

- The setup key and the derived code are secrets: no stdout, no argv, no log, no screenshot.
- Never read or dump the **body text** of the enrollment page. Once the manual-entry view is
  open the key sits in it as plain text, so a "read the page to check state" step leaks the
  secret. Check structure instead (is the code field present, does the page show the
  "added" marker) and let the clipboard carry the value.
- The clipboard is cleared after a successful store; a rejected key leaves it untouched so the
  human keeps their copy.
- A provider that only offers passkeys cannot be automated this way; the handoff stays.

## 6. What it does not do

- Reading Apple Passwords directly: impossible because of macOS's Data Protection keychain,
  signing entitlements and Safari automation window isolation. Use the CSV round trip instead.
- Passkey automation: there is no export/autofill API. A human completes it with Touch ID.
- 1Password integration: not done. keycli replaces 1Password. Migrate once with
  `kc import --format 1password-csv`
  ([guide](1password-migration.md)). No `op` service account, SDK or Connect backend is built.

### Inspect an identifier step

Use `kc login --identifier-only` with an approved site, account and exact page
WebSocket target on a pinned HTTPS origin. The command uses only the approved
identifier metadata. It rejects username and OTP overrides, password and code
forms. The broker does not click submit or send Enter. The page may itself
submit on input or change events. The result `identifier_entered` confirms only
typing. Inspect the original tab before continuing. Preserve uncertain submissions.


After a rejected submission, read-only challenges and signed-out checks do not
authorize another fill. The current challenge remains visible. Correct the
stored entry with `kc set NAME` or confirm a signed-in session on the original
account. The guard uses the retained login history (up to 4,000 events).
