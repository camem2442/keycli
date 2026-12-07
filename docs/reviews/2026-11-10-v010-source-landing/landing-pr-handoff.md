---
status: historical
owner: keycli-delivery
last_verified_commit: 6a44a1344462ef4c80cd62ab4226a347c8b15d83
---

# Landing PR handoff (Phase 1)

## Verdict: publication HOLD — no authority

`git_push` and `open_pr` are effects defined in `goal_authority_core.EXPLICIT_ONLY`, but no
Grant has been issued for this work. Following the rule **do not create a Grant yourself**,
remote publication was not performed.

| Basis | Observation |
|---|---|
| registered Goals (`_management/state/goal-runtime/registry.json`) | 3: `M4.5-F-STUDY-APPS-20261024`, `M4.5-F-AI-CORE-GAC-20261024`, `M4.5-F-WI-VERIFY-SLOTS-20261024` — **no KeyCLI landing Goal** |
| Grant files (`state/goal-runtime/authorizations/*.json`) | all 3 have effects in the `local_edit`, `local_test`, `git_commit_local` family — **0 `git_push`/`open_pr`** |
| active Writer Claims (`claims.db`) | 3 ACTIVE (`study-apps`, `ai-core`, `workspace-infra` verify-slots) — no KeyCLI claim |
| remote PR with the same purpose | none (0 landing branches among 23 open PRs) |
| remote `main` | `4c972d98` — same as the baseline |

## Publication readiness (executable immediately once authority exists)

| Item | Value |
|---|---|
| payload branch | `landing/keycli-v010-source-history-20261110` (= `80bdd82b`, 22 commits) |
| payload Tree | `ee73534082147438211d27d1adddbe25a9c97c5e` |
| comparison candidate | `landing/keycli-v010-source-20261110` (= `7bbc01d`, single commit, same Tree) |
| base | `main` @ `4c972d98` |
| change size | 65 files, +7437/−35 |
| publication commands (not run) | `git push -u origin landing/keycli-v010-source-history-20261110` → `gh pr create --draft --base main --head landing/keycli-v010-source-history-20261110` |

## PR body draft (use if publication is approved)

```markdown
## Source landing: KeyCLI v0.9/v0.10 (Draft)

Composes only the owning Draft PR heads, in dependency order:
#47 → #48 → #50 → #55 → #59 → #49 → #51 → #52 → #53 → #56 → #58 → #62 → #60 → #63
(22 commits preserved with original authors and `cherry picked from` trailers)

- Tree: ee73534082147438211d27d1adddbe25a9c97c5e (reproduced by 3 independent methods)
- Base: main 4c972d98
- Verification-only PRs #54 / #57 / #61 are NOT merged and not part of this history.
- Blob manifest: docs/reviews/2026-11-10-v010-source-landing/exact-source-manifest.json
- Parity vs #61 tree ac5c3d4a: 277/278 identical; the single difference is
  docs/guides/credential-rotation-lifecycle.md, where #61 lost #56's K10-04R
  section. This PR keeps #56's version.
- CI evidence reuse: run 42787409731 (Go 1.22.12 linux/amd64, `verify.sh --suite all`)
  applies to code parity only; this PR's own test-merge tree must be checked.
- Provider live acceptance: NOT_VERIFIED (no real provider mutation was performed).
```

## Work to do after publication (if approved)

1. Observe only **one** automatically created `test / linux` run with `gh pr checks --watch` (no manual re-run).
2. Compare the test merge commit/Tree against the candidate Tree. If the base is `4c972d98`, fast-forward
   is possible, so the merge Tree must be `ee735340`.
3. Append the result to [landing-ci-evidence.md](landing-ci-evidence.md).

## Prohibitions retained

- Do not merge `#54`, `#57`, `#61`.
- Do not change the base of or close the existing Draft PRs.
- No force push.
