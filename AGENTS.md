# keycli (`kc`) — agent working rules

## Shared policy binding

- Lock file: [`dependencies/workspace-policy-lock.json`](dependencies/workspace-policy-lock.json)
- Local binding: `../../../workspace-infra` (relative to `~/Developer/programs/utils/keycli`)
- `source_commit`: `652dec3cde2b93aa42432d57bb4ae7e6b804ed38`
- On hash mismatch, automatic fallback is forbidden → **BLOCKED**. If the infra path is missing, **NOT VERIFIED**.

Status words: use only **COMPLETE / PARTIAL / BLOCKED / DEFERRED / NOT VERIFIED**. A check that was not run is not a PASS.

## Invariants

1. Never leave secret values in argv, logs, commits, docs or test fixtures. Keychain writes go through `security -i` stdin.
2. Output for agents (`get` values, `ls --json` schema v1) and exit codes are fixed by the [CLI contract](docs/contracts/cli.md). Adding a field is treated as **compatible**, so `v` stays the same; only removals and meaning changes bump `v`.
3. The core runs without CGO. `ls/get/exec/cp` against the local store are offline by default. Remote secret reads or use are allowed only through paths the user has explicitly registered and approved. Limit target, operation and privilege, and design and verify endpoint authentication, transport protection, time limits, revocation and fail-closed behavior. Automatic connections and unauthorized fallback to other remote paths are forbidden. This policy text does not mean remote features are already implemented or verified. Agent browser login (`kc login`) follows the same principle: it runs only on registrable domains recorded in the allowlist via `kc login approve`. When the user has requested the login and the credential is already stored, the agent may run `kc login approve` itself (with `--yes` in non-interactive runs) instead of asking the user to approve the site separately. It leaves no passwords or OTP codes in agent output or logs, and hands CAPTCHA, passkeys and missing OTP seeds back to the human.
4. Tests must not touch the real user keychain or the `~/.kc` store. The keychain is tested on Linux with a fake implementation.
5. The `local.study.ai.*` keychain items in `ai-core` are **read-only**. Writing and deleting are forbidden.

## Documentation language and evidence

Write new or edited documentation in English. Keep literal CLI output, provider UI labels, recognition patterns, and historical evidence unchanged where translation would alter their meaning. The exact path/line exceptions in `scripts/check-docs.py` are narrowly scoped; additions require a reason in the PR. Preserve commands, identifiers, exit codes, normative strength and verification status. Do not translate or rewrite runtime messages or generated rule markers as a documentation-only change. Run the existing docs suite; link candidates are diagnostic until their baseline is independently verified.

## Verification (planned after implementation)

`bash verify.sh --suite <docs|policy|unit|backend|release|all>`. Run only the suites for the changed scope. Passing `./verify.sh --suite all` in Linux CI marks that scope **COMPLETE**; mac-smoke, real Mac and real third-party plugin integration remain **NOT VERIFIED**.

## Goal placement and next selection

Planning decisions follow the [semantic Goal placement and convergence authority](https://github.com/camem2442/workspace-infra/blob/5bcb5796559282d06a87b15dfb3adf703140a100/docs/planning/autonomous-dev-cycle-2026-11-24.md#goal-placement-and-convergence).

- Compare new work against the outcome, completion criteria and owned scope of related existing Goals. Implementation, fixes, CI retries, main alignment, merging and acceptance for the same outcome finish inside the existing Goal/WorkItem.
- Split optional improvements into follow-ups that preserve the current completion criteria. A request for an independent outcome, or one that unfairly widens existing scope, may become a new Goal proposal, and is not selected as an execution target before user promotion at D2.
- The number of open Goals, new proposals and closures, and their ratios, are observations. Do not use them as a creation ban, a quantity limit or a closure condition for unrelated Goals.
- On completion, or when the effect is deferred, the original owner selects or hands off the next eligible approved Goal from the existing roadmap. Reconfirm actual state and Claim/Writer conflicts, and do not act beyond the managed target, approved scope, effect, budget and exit conditions.

This section is a planning placement and selection rule. It preserves the existing policy lock, product verification, execution authority and operational acceptance conditions.
