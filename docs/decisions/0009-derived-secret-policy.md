---
status: accepted
date: 2026-12-05
---
# 0009 — Policy is evaluated on the actual lookup name, and derived names are documented

## Context

- The allowlist of `middleware = ["policy"]` applies to the **name** the resolver looks up.
- Besides the password, `kc login` reads the OTP seed as `<canonical credential>.otp`, and `kc passkey` reads the private key as `passkey-<rp>-<hash>-<hash>`.
- When a user allows only one alias such as `[policy.agent.codex] allow = ["github"]`, login and passkey still end up `denied` (exit 5) by policy even after passing the approval gate. The contract docs did not describe this interaction.
- Conversely, exempting derived names from policy just because the site is approved creates a new privilege that bypasses the read policy.

## Decision

1. Policy is evaluated against the **actual lookup name**. There is no implicit inheritance or exemption for derived names.
2. `agent-login-v1.md`, `passkey-v1.md` and `cli.md` spell out derived names and the allow patterns they require.
   - Login OTP: `<credential>.otp` (or the explicitly set `otp` value)
   - Passkey key: `passkey-…`
   - Example: `allow = ["gh-login", "gh-login.otp", "passkey-*"]`
3. Policy is a **read guardrail**. Write and approval commands such as `set`, `rm`, `login approve` and `passkey approve` are not subject to policy; that authority belongs to the person who owns the config and to the TTY approval rules.
4. The behavior is pinned by a regression test (`TestPolicyDerivedSecretNamesFollowTheAllowlist`).

## Alternatives considered

- **Inheritance from site approval**: allow derived-name reads in policy whenever `[login."github.com"]`/`[passkey."github.com"]` exists. Simple to implement, but it creates a second privilege axis that bypasses the read policy and makes auditing and explanation harder.
- **Auto-registering derived names in policy aliases**: add `gh-login.otp` to the aliases when loading config. Rejected because names the user never specified would appear in the allowlist.

## Outcome

- The contracts and examples make sure login and passkey do not fail silently under a narrow allowlist.
- Operators must allow derived names explicitly. It is verbose, but read authority is visible in one place.
- Write and approval authority stays outside policy; this document only states that boundary and creates no new privilege.
