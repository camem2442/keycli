# English documentation and public contribution audit (2026-12-07)

Status: PARTIAL. This audit does not change a runtime or provider-acceptance contract.

## Translation evidence

[PR #168](https://github.com/camem2442/keycli/pull/168) is merged. Compared its exact pre-translation base [1daf4470](https://github.com/camem2442/keycli/commit/1daf44706bf946d098ce1ab1faac29edc416062a) with the merged tree [2cdd4720](https://github.com/camem2442/keycli/commit/2cdd4720fca8c4270785d43debf2c8236c000e3e). The changed-file inventory returned 82 paths, including 15 contract documents; that count is not the total number of contracts in the repository.

Read both revisions of AGENTS.md and all 15 changed contracts:
agent-login-v1, architecture, backends, cli, otp-v1, passkey-v1,
plugin-protocol, portable-native-oauth-discovery-fetch-r0,
portable-native-oauth-discovery-r0, portable-native-oauth-token-exchange-r0,
portable-native-oauth-token-lifecycle-r0, release-workflow-v1,
security-model, set-time-verify-v1 and transfer.

A multiset comparison of single-line backtick spans containing digits, punctuation used in identifiers/paths/flags, or all-uppercase tokens, excluding spans containing Hangul, found no missing candidates in those 16 files. This is a lexical screen, not a proof that natural-language semantics, commands in every fence, or all numbers were preserved. Added spans were the translated passkey name template, two transfer examples whose placeholders were translated, and an HTTP client identifier. No broad rewrite of the contracts is warranted on this evidence.

Sample old/new clause review:
- AGENTS: explicit remote authorization, no unauthorized fallback, fake-store tests and read-only shared items.
- CLI/security: no values in listing/source metadata; explicit MCP value opt-in; same-user policy is not an isolation boundary.
- Agent login: approved registrable domain, exact visible-control labels; human handoff boundary.
- OTP/passkey: no unsafe overwrite of damaged state, fail-closed behavior and restricted code output; the translated passkey name template does not establish an implementation change.
- Backend/plugin: reject unsafe names, explicit registration, no secret in argv or environment of plugin.
- Native OAuth: source-only pilot, custom transport TLS responsibility, no promotion of operational evidence.
- Release/verification: stable release, source-only and real-provider acceptance remain separate.

NOT VERIFIED: an exhaustive sentence-by-sentence bilingual semantic review of all 82 files, all fenced commands and numerical evidence, live provider behavior, and actual release or installation acceptance. Do not treat the lexical screen or the sampled clauses as closure of those items.

## Language and link policy

The exact retained Hangul lines observed in five files are preserved as narrow one-occurrence exceptions. They are literal CLI output, provider UI labels, a recognition pattern, observed output and historical diff evidence. New prose remains English; changing the exception list requires justification.

The cloud-agent install link now points to the repository-root script. A historical relative link into the private workspace-infra checkout is represented as a textual historical reference rather than a broken public link. The pinned historical target was not independently recoverable; no new evidence is asserted.

The existing docs suite is extended with a synthetic self-test and English check. Common local inline link and ATX heading candidates are diagnostic until the whole-repository baseline is confirmed. Reference-style links, complex Markdown constructs, and external URLs are outside the lightweight parser's completeness claim; a zero count would not prove all links valid.

## Public contribution readiness

| Item | Observation / next step |
|---|---|
| Repository visibility | Public, already; no visibility change needed. |
| License | MIT file present. |
| Contribution and security policies | CONTRIBUTING.md and SECURITY.md present; link from README and clarify synthetic-only contributor workflow. |
| Toolchain | go.mod declares Go 1.22; use the actual CI toolchain when reproducing checks. |
| Security messaging | Distinguish already-authorized local access from remote/browser authorization and same-user isolation. |
| Independent contributor verification | NOT VERIFIED: clean anonymous checkout, all suites and release artifact reproduction. Private infrastructure access must not be assumed. |
| Security/privacy review | NOT VERIFIED: complete public git history, artifact contents, dependency/license inventory and secret exposure audit. Do not run real credentials or live providers. |
| OSS program eligibility | NOT VERIFIED: external adoption and program-specific eligibility require separate evidence; public visibility alone is insufficient. |

This is a documentation follow-up, not a release, credential operation, new autonomous execution authority or a change to private workspace infrastructure. Preserve normal existing CI and merge requirements.
