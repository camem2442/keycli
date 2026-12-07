---
status: implemented
contract: set-time-verify
version: 1
---
# Set-time verify (v1)

`kc set` performs a remote verification matching the registered **provider**
immediately before storing. Verification uses only the value just entered, in
memory, and does not call `kc get`.

**Secret bytes:** by default the input value is used **as-is** for storing and
verification (intentional leading/trailing whitespace and newlines are
preserved). Only piped stdin has a single trailing newline removed, and `--clip`
removes only a trailing `\n` from the clipboard text. To strip CR/LF and
whitespace from a single-line token such as a pasted PAT, use `--normalize`
(trim leading/trailing whitespace + remove all CR/LF in the body). Workaround on
Mac before merge: `kc set NAME --clip`, or `printf '%s' "$TOKEN" | kc set NAME`,
with `--normalize` or `--no-verify` plus manual confirmation if needed.

## Behavior

| flag | meaning |
|---|---|
| (default) | run verify if a provider exists |
| `--normalize` | explicitly normalize leading/trailing whitespace and CR/LF, for single-line PATs only, then store |
| `--no-verify` | skip verification |
| `--force` | store even if verification fails |

On verification failure it **aborts the store** (exit 1); with `--force` it does
not abort. Partial probe warnings are reported as a single stderr line, and if
the narrow criteria are met the store continues.

## Output (stdout only)

It **does not output** secret bytes, full response bodies or token strings.
Allowed stdout:

1. `provider <id> verify_status <http>`
2. optional: `cf_codes […]` (Cloudflare errors[].code)
3. probe summary: JSON, **one per line** (`probe`, `status`, `result`, optional `code`/`count`)

## Provider v1

It applies when the name or `--note` matches a provider id **exactly**, or when
the name is `cloudflare_<suffix>` and appears in the table below.

| Provider | trigger |
|---|---|
| `cloudflare_agent` | name `cloudflare_agent` or a `cloudflare_agent` note |
| `cloudflare_billing_read` | name `cloudflare_billing_read` or the same note |
| `github_agent` | name `github_agent`, the same note, or `github_<suffix>` (table: `agent`) |
| `github_pat` | name `github_pat` (v1: verification no-op, reserved) |

### `cloudflare_agent`

1. `GET https://api.cloudflare.com/client/v4/user/tokens/verify` — `Authorization: Bearer` (the input value)
2. If verify is HTTP 200 and `success`, `GET …/accounts` — records **only the account count** (`count`, response body not printed)

### `cloudflare_billing_read`

1. The same `tokens/verify`
2. If 200, probes the account `CF_ACCOUNT_ID` (default `b398955bcfe917a4af61d179af967b6a`):

| probe | path | expectation |
|---|---|---|
| `subscriptions` | `/accounts/{id}/subscriptions` | 200 → required for narrow |
| `billable_usage_v1` | `/accounts/{id}/billable-usage` | 200 → required for narrow |
| `user_billing_profile` | `/user/billing/profile` | failure is a warning (store allowed if narrow passes) |
| `spend_policies` | `/accounts/{id}/billing/spend-policies` | HTTP 200 + `result: []` = access confirmed; 404/CF code 1003 = `not_verified` warning (not evidence of an empty list) |

**narrow passes:** `subscriptions` and `billable_usage_v1` require HTTP 200 +
`success=true` + a `result` array, and failures of the other probes remain
warnings. A 200 response alone does not prove the actual Workers Free plan,
billing cycle, zero-cost operation or Staging deployment permission.

### `github_agent`

1. `GET https://api.github.com/user` — `Authorization: Bearer` (the input value). HTTP **200** required; only `login` is recorded in the probe JSON.
2. If token verify passes, probe the repo (overridable via environment variables):

| variable | default |
|---|---|
| `GH_PROBE_REPO` | `camem2442/mock-exam-timer` |
| `GH_PROBE_BRANCH` | `integration/member-records` |

| probe | path | expectation |
|---|---|---|
| `branch` | `/repos/{repo}/branches/{branch}` | 200 → only the `protected` boolean |
| `rulesets` | `/repos/{repo}/rulesets` | 200 → pass (empty array allowed); **403 → refuse to store** (insufficient admin read) |
| `protection` | `…/branches/{branch}/protection` | called only when `protected=true`; 200 → **names only** of `required_status_checks.contexts` (up to 50); 401/403, transport error, malformed response → abort the store; 404 → `not_found` warning (not a permission confirmation) |

**Pass:** `/user` returns 200, and the branch and a valid `rulesets` response are
confirmed. On a protected branch, if the classic protection lookup returns
401/403 or an error, abort the store without `--force`. If the branch is
unprotected or the classic rule is 404, the store is allowed with a warning, and
it does not claim to have confirmed branch protection read permission. Branches
protected by rulesets may have no classic rule.

## Tests and CI

- Production verification targets are pinned to
  `https://api.cloudflare.com/client/v4` and `https://api.github.com`
  respectively and HTTP redirects are not followed. If `CF_API_BASE` or
  `GH_API_BASE` is set to a value that is not the official address, it aborts
  with an error before any external request. Environment variable contents are
  not printed in errors.
- Tests inject an in-memory HTTP transport and use no real server or secrets.
  Live Cloudflare integration is an optional check that additionally requires
  `KC_SET_VERIFY_INTEGRATION=1` + `CF_API_TOKEN`. The GitHub probe repo/branch is
  set with `GH_PROBE_REPO` / `GH_PROBE_BRANCH`.

## Prohibitions

- `kc get` on the verify path
- keeping verification response bodies in the store or logs
- leaking other API data via a GitHub PAT or similar
