# 2026-11-08 policy and transport layer closeout (PR #30–#39)

This brings together in one place the scope closed for the policy layer and transport paths during the day. This document is a **summary**,
and the canonical source for each item is the linked receipt.

> **Historical document (2026-11-22):** This document is the closeout record as of PR #30–#39. Current state and
> plans are owned by `HANDOFF.md` and the latest `docs/reviews/`. The import items below hold only under the
> **single-writer condition**, and concurrent-writer protection is NOT VERIFIED.

- Baseline binary: `kc version v0.7.2-50-g513414b (513414b)`
- Repository: `camem2442/keycli`
- All PRs were merged into `main` as merge commits

## 1. PR list

| PR | Result | Key point |
| --- | --- | --- |
| [#30](https://github.com/camem2442/keycli/pull/30) | `b69c3b6` | Added `[policy.agent.*] deny`; invalid globs are not silently ignored |
| [#31](https://github.com/camem2442/keycli/pull/31) | `b5ccc69` | Mac live-enforcement verification ([receipt](2026-11-08-policy-deny-live-enforcement.md)) |
| [#32](https://github.com/camem2442/keycli/pull/32) | `fc5bf75` | Invalid globs no longer block diagnostic commands (per-command rejection + fail-closed) |
| [#33](https://github.com/camem2442/keycli/pull/33) | `043029f` | Denial reasons `deny_hit`/`not_allowed`/`invalid_pattern` + matching rule exposure |
| [#34](https://github.com/camem2442/keycli/pull/34) | `4de3d12` | Filled the 4 evidence paths, pinned the "adding fields keeps v1" rule in AGENTS.md |
| [#35](https://github.com/camem2442/keycli/pull/35) | `c6e931b` | Cursor Cloud allowlist pilot ([receipt](2026-11-08-kc-cursor-cloud-p3-01.md)) |
| [#36](https://github.com/camem2442/keycli/pull/36) | `0c94333` | `kc policy show` / `validate` |
| [#37](https://github.com/camem2442/keycli/pull/37) | `496b89e` | Real PUT through the Cursor alias → list → DELETE ([receipt](2026-11-08-kc-p4-cursor-alias-put.md)) |
| [#38](https://github.com/camem2442/keycli/pull/38) | `d62b781` | `kc push cloudflare` one-off Worker ([receipt](2026-11-08-kc-p4-cloudflare-push.md)) |
| [#39](https://github.com/camem2442/keycli/pull/39) | `513414b` | import overwrite rejection + expiry/rotation ownership ([document](2026-11-08-credential-lifecycle-ownership.md)) |

## 2. What actually works now

| Feature | Confirmation |
| --- | --- |
| `deny` evaluated before `allow` | unit + Mac live |
| Child process not started on denial | Mac + Cursor Cloud VM |
| Denial reason and matching rule exposed | `ls --json`, `policy check`, audit |
| Invalid glob | exit 1 for everything except diagnostic commands, evaluation is fail-closed |
| `policy show` / `validate` | implementation + unit tests |
| Cursor alias → canonical PUT | round trip in a real environment |
| `kc push cloudflare` | one-off Worker real PUT then deletion |
| import overwrite | rejected without `--force` (**single-writer condition**), warns on missing expiry |

## 3. NOT VERIFIED (what is not covered)

- **Simultaneous application by multiple agents**, a Codex/Claude single turn, Mac GUI/TUI native acceptance
- **Atomic no-overwrite for concurrent writers**: in unguarded import, the listing check and `Resolver.Set` are
  separate, so a concurrent writer that creates the same name in between is not protected. Rejection was
  confirmed only for a single writer.
- Cursor Cloud: `policy_digest` reproduction, `pin_match`, GUI injection, `--repos` scope
- Cloudflare: `--worker-env`, multiple secrets, rollback, free plan limits
- The `deny` feature is **absent** from the release `v0.7.2` binary — the pilot verified only the allowlist contract

## 4. Operational findings

1. **The policy allowlist is not a security boundary** — `KC_AGENT` can be changed by the same UID. The boundary is token scope and expiry.
2. **If diagnostic tools are blocked, recovery is blocked** — reject configuration errors per command and leave `doctor`/`policy` available.
3. **A one-off Editor token gets 403 on self-deletion** — revocation must be done by the issuing party.
4. **`wrangler secret put` deploys immediately** — verify with a one-off Worker.
5. **import carries no expiry** — the rotation owner must be specified by a human.

## 5. Remaining steps

| Step | Status |
| --- | --- |
| P5 verification integration (receipt `policy_digest`, workspace-infra link) | pending |
| P6 v0.8.0 proposal | after the P3 and P4 receipts |

## 6. Note: separate thread

The DEV-CF Secret migration (Issue #200, `dev_cf_worker_read`, gateway 3/15 staging) is outside the scope of
this document. That token expires at 2026-11-09T06:56Z, and the reissue procedure is in the
[ownership document](2026-11-08-credential-lifecycle-ownership.md).
