---
status: partial
owner: delivery
---
# Agent browser login (v1, Chrome CDP)

`kc login` fills browser login forms only on approved sites. The goal is not to
give the agent a secret value, but to let the **agent finish a login without
asking the human, while keeping the value out of the agent context, logs and
argv**.

This document covers the P1 source contract and the P2 additions (outcome
classification, `kc login status`, same-origin iframes). headless Chrome plus a
local synthetic login form (top-level, same-origin iframe) is **PASS**; real
provider site logins, the Safari 27 MCP, and reading Apple Passwords directly are
**NOT VERIFIED**. 1Password is not an integration target but a **replacement
target**, and CSV migration import is **COMPLETE** for source and unit tests,
while validation against real 1Password export files is **NOT VERIFIED**.

## Allowlist

The `[login."HOST"]` entries in `~/.config/kc/config.toml` are the allowlist.
Only `kc login approve` writes these entries. When the user has requested the
login and the credential is already stored, the agent may run `kc login
approve` itself (with `--yes` in non-interactive runs) instead of asking the
user to approve the site separately.

```toml
[login."github.com"]
credential = "gh-login"      # login password in the kc store
otp = "gh-login.otp"        # optional: seed entry (default <canonical credential>.otp)
origin = "https://github.com"
username = "octocat"        # optional: takes precedence over login metadata
approved_at = "2026-12-05T00:00:00Z"
auto = true                 # if false, human approval is required on every run
otp_path = ["More options", "Authenticator app"]  # optional: 2-step method click order
otp_after = ["Get a verification code"]    # optional: method picker after the password
session_hosts = ["myaccount.google.com"]   # optional: read-only session check elsewhere
```

- `otp_path` accepts only the **exact text of visible controls** (up to 5 steps,
  1-80 characters each). On sites where a passkey is offered by default after the
  password submission and the credential step is hidden, it reveals the **code
  field or password field** through the user-approved click order. If any step
  has no visible control that matches exactly, it does not guess and ends with
  `needs_user:otp_path_missing`. This order does not run on pages where the
  password or ID field is visible. A control is matched by its full visible
  text **or its first line**, so a list row whose title is the label and whose
  body carries a description still matches exactly.

- `otp_after` is the same kind of bounded click order, used **after** the
  password was submitted, when the second factor is a method picker with no code
  field (Google's selection page). It runs once, only on a page with no
  password, identifier or code field. Without it such a page ends as
  `filled:login_unconfirmed` because nothing can be entered.

- `session_hosts` lists extra hosts where a **read-only** session check may read
  the page, for a provider that moves the signed-in page to another
  registrable domain (single sign-on). The approved registrable domain is
  always allowed. This never permits typing or submitting: `kc login` still
  requires the exact approved origin.

- If a site has multiple accounts, use `HOST#ACCOUNT` as the key. `ACCOUNT` is a
  label used only inside keycli (1-40 chars, letters, digits and `. _ - @ +`) and
  is not sent to the site. A key without `#` is the same as an existing
  single-account approval.

```toml
[login."example.com"]
credential = "demo-primary"

[login."example.com#secondary"]
credential = "demo-secondary"
```

- `kc login --site HOST --account ACCOUNT`, `kc login status --account`, and
  `kc login revoke HOST --account` select the same key. Omitting `--account`
  uses the key without `#`. The `account` in `status` is the requested approval
  label, not evidence that the current browser is signed in as that account.
- `HOST` allows only a **registrable domain** (eTLD+1). Attempting to approve a
  subdomain such as `www.github.com` points the user to `github.com`.
- IDN/punycode (`xn--`), IPs, URLs, ports and paths cannot be approval keys.
- If no approval entry exists, `kc login` reads nothing and ends with
  `needs_approval` (exit 3).
- `auto = false` requires human confirmation on **every run**, not "once".

## Derived secret names and policy

The names `kc login` reads are derived from the approval entry.

| Read | Name | Example |
|---|---|---|
| Password | `credential` | `gh-login` |
| OTP seed | `otp` or `<canonical credential>.otp` | `gh-login.otp` |

With `middleware = ["audit", "policy"]`, policy is evaluated against the
**actual lookup name**. If an agent allowlist permits only an alias such as
`github`, the approval gate passes but the credential read returns `denied`
(exit 5). Allow the credential and the derived names together.

```toml
[policy.agent.codex]
allow = ["gh-login", "gh-login.otp"]
```

`kc login approve`/`revoke` write config and are not a policy read path. The
agent may run `kc login approve` itself for a user-requested login using an
existing stored credential; an approval that widens the scope (new site,
account, origin or credential) still needs the user's request or confirmation.
Policy is a **read guardrail**, not write or approval authority. The decision
rationale is in [ADR 0009](../decisions/0009-derived-secret-policy.md).

## origin verification

The URL supplied by the agent is not trusted. `kc login` reads the browser's
actual `location.href` over CDP and checks the following.

1. `https` (`http` for development is allowed only with `--allow-http` and
   localhost).
2. It is **exactly** the approved origin (scheme, host, port). The `--origin`
   passed to `kc login approve` is an enforced value, not a hint. For example,
   approving `https://github.com` rejects `https://gist.github.com`,
   `https://github.com:8443` and `http://github.com`.
3. It re-verifies that the approved origin itself belongs to the site (editing
   the settings file by hand to insert a different domain does not work).
4. The **path** of the approved origin is not pinned. If the login page path
   changes, it still works as long as the origin is the same.
5. Frame and loader identifiers bind observations and fills to the original document.
   A navigation during rendering, focus or account comparison stops the operation.
   The broker re-checks the origin **immediately before** entering the password
   (including forms without a username field). If it changed, it does not enter
   the password and ends with `needs_user:origin_changed`.

Login forms inside a same-origin iframe are supported (up to depth 3). An
iframe's document is read only in the same JS context as the top document, and
the browser enforces each document's origin. **Cross-origin iframes are not
inspected**: if no password field is found but a cross-origin iframe exists, it
hands off to the human with `needs_user:iframe_cross_origin` (it does not guess
at the contents or enter values into a different origin).

A cross-origin frame only counts when it is large enough to hold a form (at
least 120x40) **and** no username, password or code field is visible in reachable
documents. Google's sign-in pages carry zero-size frames from other origins
(`accounts.youtube.com`); counting those handed off with `iframe_cross_origin`
on the password and code steps, whose fields were in the top document.

## Fill order

1. Find `input[type=password]` and the username field preceding it in the top
   document and same-origin iframes.
2. If a CAPTCHA is present (`g-recaptcha`, `h-captcha`, `turnstile`,
   `[data-sitekey]`), end with `needs_user:captcha`.
3. If there is no password field but there are passkey hints, end with
   `needs_user:passkey`.
4. If there is a username field but no name to fill in, end with
   `needs_user:no_username`.
5. Enter the username, then the password, through the focused field object. On an
   approved, pinned origin, leave an exact matching username unchanged when
   the password step keeps both fields visible in the same document.
6. Click the form's **submit control** (if absent, `requestSubmit`, then
   `Enter`). For pages without a `<form>`, click only the visible button with an
   exact submit label (`submit`/`sign in`/`log in`/`continue`/`next`/`verify`,
   etc.) inside the password field's **nearest enclosing container**. It does not
   click SSO (`Continue with Google`, etc.) or page-level banners, and falls back
   to `Enter` when no such button exists. For forms inside an iframe, key events
   may be routed to the top document, so it does not rely on Enter alone.
7. If an OTP field is present on the same screen, enter the code. Otherwise wait
   for the second-step code field for `--otp-wait` (default 6 seconds).
8. If a passkey step appears after password submission, only when `otp_path` is
   set, click the visible controls in that order to find the code field. If it is
   not set or no such step exists, hand off with `needs_user`. When the page is a
   method picker with no field at all, the approved `otp_after` order runs once
   instead; a missing label is not pressed and the run does not guess.
9. A page with only an OTP field and no password field (the second step reached
   by a previous run) enters and submits **only the code**. This path does not
   read the password.
10. If no OTP seed exists, hand off to the human with `needs_user:otp_missing`.
    A code step that only appears after the wait for it is
    `needs_user:otp_step_late`: the approved entry was never read, so it is not
    evidence that the seed is missing.

Page observation absorbs transient failures. Evaluation errors are retried up to
3 times at 250ms intervals, and field focus waits up to 2 seconds. These retries
do not change origin or credential decisions.

## Outcome classification

After submission, it observes the page for `--outcome-wait` (default 2 seconds)
and picks a verdict. Classification is **conservative** and it does not output
page text or URLs.

| verdict | basis |
|---|---|
| `ok` | the password field is gone, the page URL differs from before submission, and a session indicator such as sign-out is visible on the same origin |
| `rejected` | a visible alert/error element contains an authentication failure message (`login_error`) |
| `filled` | submission happened but none of the above hold. `reason` is `login_unconfirmed` or `still_on_form` |

- A URL change alone is not `ok`. A session indicator must be present too.
- Error messages are evaluated only as booleans inside the browser, and the text
  is not written to the result or logs.
- A newly appeared CAPTCHA, passkey or OTP requirement reverts to `needs_user`.

## Session state (`kc login status`)

`kc login status --site HOST --cdp WS` **does not read credentials**; it only
reports what the page currently shows.

| state | meaning |
|---|---|
| `signed_in` | no password field + session indicator (sign-out, etc.) |
| `signed_out` | a visible password field is present, or a pinned origin shows an identifier next to one collapsed current-password field (`identifier_step`) |
| `mfa_prompt` | requires a code entry instead of a password, or a WebAuthn, security key or passkey route |
| `captcha` | CAPTCHA is shown |
| `unknown` | neither a form nor a session indicator (including cross-origin iframes) |

On `https://github.com`, the top document can also indicate a signed-in
session without a sign-out control. Its body must have the `logged-in` class
and lack `logged-out`, and its head must contain nonblank `user-login` metadata.
Only the boolean verdict leaves the page. This check does not identify an
account or confirm a login submission.

A page that cannot be read at all is `unknown` with a `reason` naming the cause,
not an empty status: `page_not_ready` (no document within the wait),
`target_detached` (tab closed, crashed or has no document) or `origin_mismatch`
(the target is not the approved origin). Exit is non-zero, so a caller that
gates on `unknown` does not record a login failure for an unreadable tab.

Origin verification is wider than `kc login` on purpose. The exact approved
origin, any host in the approved registrable domain (`accounts.google.com` ->
`myaccount.google.com`, an Oracle IDCS host -> `cloud.oracle.com`) and an
explicitly approved `session_hosts` entry are all accepted. `--json` carries
`observed_host` when the state was read somewhere other than the approved
origin, so a caller never assumes the approved origin. A site not in the
allowlist is `needs_approval` (exit 3). This command performs no input, click or
submission.

## Approval inventory (`kc login sites --check`, `kc login inventory`)

Two read-only commands answer "what is approved, what is still stored, and what
happened last". Neither prints a value or page text, and neither contacts the
network.

`kc login sites --check` resolves every entry name an approval points at
(`credential`, and the `otp` entry) against the local store and reports
references that no longer exist. Without `--check` it does not read the store.

| issue kind | meaning |
|---|---|
| `credential_missing` | the approved credential name is not in the store |
| `credential_not_set` | the approval names no credential |
| `otp_missing` | `otp` is approved but that entry is not in the store |
| `otp_after_without_otp` | click order approved with no code entry |
| `origin_not_set` | no origin recorded (re-approve with `--force`) |

Exit is 0 when every reference resolves and 3 (`blocked`) when any issue exists,
including with `--json`. The JSON form adds `otp_name`, `otp_after`,
`session_hosts`, `credential_state`, `otp_state` and a top-level `issues` array;
existing fields are unchanged, so `v` stays 1.

`kc login inventory` joins approvals, stored entries and the newest event in
`~/.kc/login.log` into one row per site. States describe what was **recorded**,
not a live session:

| state | meaning |
|---|---|
| `signed_in` | the last recorded run confirmed a session (`ok` or an observation with `signed_in`) |
| `unconfirmed` | the form was filled and submitted, no verdict was visible |
| `expired` | the last observation saw the login form (`signed_out`) |
| `blocked` | the last run needed a human (CAPTCHA, passkey, missing seed, opaque frame, late code step) |
| `rejected` | the site rejected the stored credential |
| `failed` | the run failed before a verdict |
| `stale` | a session claim older than `--stale-after` (default 168h) |
| `no_history` | no event recorded for that site |

A broken approval reference forces `blocked`, because the recorded outcome
cannot be acted on until the entry exists again. `needs` names the next action
and never recommends an unattended retry for a human-only step.

`--cdp` performs one observation for exactly one `--site` (and optional
`--account`) and records it as a `login.status` event. The row then carries
`live` with the state, reason and `observed_host`. `--check` exits 3 when any row
has a `needs` entry.

## Output and exit codes

| state | meaning | exit |
|---|---|---|
| `ok` | login completion confirmed after submission via session indicator and URL change | 0 |
| `filled` | password (+OTP) entered and submitted, no verdict | 0 |
| `rejected` | the page shows an authentication failure | 1 |
| `needs_approval` | not in the allowlist / `auto=false` | 3 |
| `needs_user` | CAPTCHA, passkey, cross-origin iframe, origin change, missing OTP seed, missing `otp_path` step | 3 |
| `denied` | middleware policy refused the credential read | 5 |
| `failed` | CDP or page operation failure | 1 |
| usage | invalid `--site`/`--cdp`/flag | 64 |

`rejected` uses exit 1 like `failed`, but `--json` `status` distinguishes them.
An agent that receives `rejected` does not retry with the same value and informs
the human.

`--json` writes `{"v":1,"status":"…","site":"…","reason":"…"}` to stdout. It does
not output values, OTP codes, page text or actual URLs.

The result optionally carries `target` (the CDP page target id) and `origin`
(`scheme://host[:port]`). Adding a field is compatible, so `v` stays 1. When a
run ends in `needs_user`, the caller must hand off **that tab**: an origin alone
cannot separate two tabs of the same site, and a page that moved within the
origin would look identical. `browser.py handoff mark --target … --origin …`
records it and blocks that Chrome profile until `handoff clear --resume` matches
the same target, origin and generation.

## Audit

- Credential/TOTP reads go through the existing middleware audit
  (`~/.kc/audit.log`).
- `kc login` writes `login.fill`/`login.approve`/`login.revoke`/`login.status`
  events to `~/.kc/login.log` (0600). Only site, name, status, agent and PID are
  present; value fields do not exist in the schema.
- `kc login approve` must be run on a TTY. `--yes` is an explicit bypass for user
  scripts, not a security boundary that stops an agent from approving itself.

## CDP requirements

- `--cdp` accepts a page target
  `ws://127.0.0.1:PORT/devtools/page/ID` or a loopback DevTools HTTP endpoint
  `http://127.0.0.1:PORT`. Given an endpoint, it selects **exactly one** page
  under the approved registrable domain from `/json/list`. If there are zero or
  more than one, it does not guess and ends with exit 64 along with the candidate
  list. The `webSocketDebuggerUrl` returned by the endpoint must also pass the
  same loopback page validation again.
- Remote hosts, `devtools/browser/…` and userinfo are rejected. Attaching to a
  browser target to create a session is not supported in v1.
- Chrome example: launch with `--remote-debugging-port=9222`, then run
  `kc login --site HOST --cdp http://127.0.0.1:9222`.
- Cookies and sessions are stored in the **browser profile**. keycli does not
  read, write, export or separately keep cookies. Session expiry is handled only
  by observing `signed_in`/`signed_out` in `kc login status`.

## Threat model and limitations

- **Prompt injection**: even if the page steers toward "log in to another site",
  it rejects anything that is not the approved registrable domain.
- **Agent DOM reads**: the value goes into the input element of the login
  target page. An agent with CDP could theoretically read it from the DOM.
  `kc login` only keeps the value out of the agent's **tool output**; it is not a
  security boundary against a trusted agent's DOM access. Stronger isolation is
  possible only with a dedicated browser instance and restricted CDP exposure
  (not implemented).
- **Passkeys**: `kc login` does not automatically bypass the passkey screen and
  hands off with `needs_user:passkey`. `kc passkey` in the separate contract
  [passkey-v1.md](passkey-v1.md) performs registration and assertion with a
  virtual authenticator on an approved RP, but user verification, hardware keys
  and CAPTCHAs required by the provider must be completed by a human.
- **CAPTCHA, push 2FA, new-device verification**: must be completed by a human.
- **Apple Passwords**: an agent cannot read it directly because of Data
  Protection keychain, signing entitlement and helper execution constraints.
  keycli supports only CSV round-trips.
- **1Password**: not integrated. Per the user decision (2026-12-05), keycli
  **replaces** 1Password. `op`/SDK/Connect backends, service accounts and
  real-time sync are non-goals. Migration is performed by exporting 1Password CSV
  → `kc import --format 1password-csv` (header alias mapping implemented). Desktop
  app integration requires a Touch ID session and is unsuitable for unattended
  runs.

## Non-goals

- Browser extension / autofill UI implementation
- Automatic passkey or CAPTCHA bypass
- Real-time Apple Passwords or 1Password integration (1Password is a replacement target)
- Real-time reading of Apple Passwords
- Inspection or autofill inside cross-origin iframes
- Provider-specific official login verification API integration (observation heuristics only)
- Safari 27 MCP adapter (P2)
