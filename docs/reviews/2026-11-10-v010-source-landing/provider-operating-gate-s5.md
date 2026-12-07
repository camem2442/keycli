---
status: historical
owner: keycli-delivery
---

# Operating-effect approval gate verdict (Phase S5)

On top of the S3 (source) and S4 (read-only) results, this evaluates only whether actual
provider effects are permitted. Each effect is an independent approval target, and one
approval does not imply another effect.

## Verdict table

| Effect | Requested scope | Verdict | Reason |
|---|---|---|---|
| `CF_PILOT_BOOTSTRAP` | create 1 non-production Worker | **NOT_AUTHORIZED** | Free evidence, account ownership, host binding unconfirmed |
| `CF_PILOT_STAGE` | 1 inactive secret version | **NOT_AUTHORIZED** | bootstrap prerequisite incomplete, deployment-invariance target undetermined |
| `CF_PILOT_CLEANUP` | delete exactly 1 Worker | **NOT_AUTHORIZED** | nothing exists yet to delete, separate approval required |
| `PROVIDER_ISSUE_ONE` | 1 issuance for Cloudflare/GitHub/OCI | **NOT_AUTHORIZED** | real account, scope and budget undetermined |
| `PROVIDER_REVOKE_EXACT_OLD` | revoke exactly 1 previous-generation item | **NOT_AUTHORIZED** | no evidence of a provider-bound old identity |

`PROVIDER_MUTATION` total: **0**. The provider calls executed in this phase are 0, GETs included.

## Seven-item gate check

| # | Condition | Status |
|---|---|---|
| 1 | Exact account and test target | **Not met** — account ID not pinned |
| 2 | Provider Free/cost evidence | **Not met** — HOLD |
| 3 | Current Writer and Grant | **Not met** — KeyCLI Goal/Grant not registered |
| 4 | Non-production, least-privilege execution credentials | **Not met** — no host binding |
| 5 | Actual Effect and execution count | **Undetermined** — needs an approval limiting it to 1 run |
| 6 | Post-verification and uncertain-outcome reconciliation | **Partial** — the journal `UNKNOWN_EFFECT` and reconcile paths exist in code, not verified against a real account |
| 7 | Separately approved cleanup and recovery path | **Not met** — no cleanup approval |

Because at least one item is missing, hold at HOLD without any provider mutation.

## Minimum material needed for the approval decision (for the Owner)

1. **Account pinning**: `CF_ACCOUNT_ID` (not a secret) and the host binding name
2. **Free evidence**: dashboard signed evidence (ed25519) or the raw entitlement API response
3. **Target**: one new Worker following the naming rule `kc-pilot-<date>-<rand>`, Worker URL not called
4. **Credentials**: a one-off token holding only Worker Edit + Workers Versions Write (account scope),
   expiry 5 minutes to 24 hours (enforced by #63), revoked immediately after execution
5. **Execution budget**: bootstrap 1, stage 1, cleanup 1 (3 runs total)
6. **Abort conditions**: change of the active deployment ID, change of traffic weight, change of the
   existing Worker list, occurrence of UNKNOWN_EFFECT → abort immediately and reconcile
7. **Cleanup signature**: separate approval wording and the executor

## Prohibitions retained

- Do not run bootstrap+stage+cleanup together under a single approval.
- Do not retry automatically after a failure (`UNKNOWN_EFFECT` means reconcile first).
- Do not touch the existing Development Workers / MockTimer / #230 Auth Cutover Worker.
