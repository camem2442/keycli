# Explicit adoption of shared policy — 2026-10-26

Scope: L1 document and policy lock changes in the independent `keycli` repository. Existing JSON structure and `local_binding` were preserved. The HEAD of the clean `main` before the change was `0a346da592d0c73d43fb72f30e37ccc95c757d22`.

## Baselines and direct evidence

- `source_commit`: `ae5e8378a652cd6d55e28d2bcdf7d113a106b251` → `652dec3cde2b93aa42432d57bb4ae7e6b804ed38` (local workspace-infra commit).
- Confirmed that the local binding `../../../workspace-infra` resolves to `/Users/k/Developer/workspace-infra` from this repository. If it is missing, there is no fallback to another checkout.
- The two hashes in the old lock matched the `git show` bytes of the old commit. The two hashes in the new lock were also independently compared with SHA-256 against the committed bytes of the new commit, and the current working-tree bytes of the same policies matched as well.
- `policies/development-policy.md`: `750ae6f912f1c0fb46799773c95c79a4a46b27298d054797b19d6df6868f4eb5`.
- `policies/documentation-structure.md`: `d11b1eee289362f1ad703a5b76f9078afcb83dbd0136bb80a7413316e7a3a34d`.

## Semantic changes reviewed

- The user is the sole human developer and decision-maker. Distinguishes temporary executor/coordinator assignment, actual writer/resource claims, and the canonical role of components, source and documents. Coordinator acceptance is a confirmed integration scope and does not replace human attestation or real operational success.
- Reuses existing approval for the same stage, scope, target, effects and budget. Product-specific strict per-item/plan, pause/resume, retention, and security/permission/budget boundaries, plus real-time writer claims, are maintained. Blockers are concretized as a required user decision, an actual writer conflict, missing tooling/binding, or insufficient evidence.
- Preserves the `owner` frontmatter and the existing status/`NEEDS_OWNER_DECISION` fields. This adoption is not a code/DB/schema/API field rename or automatic enforcement implementation.
- Also adopts changes already committed since the old pin: WIP commits instead of `git stash`, hooking heavy verification into the infra `docs/verification.md` queue/slot/progress/output/evidence rules, and the dev-feedback limits of small direct unit checks. The canonical cross-repository meta planning authority is infra planning/tracks/catalog, and past Vault/workflow documents are historical evidence for that information. Archive cleanup is a separate user-approved scope.
- The Linux-first, progressive-context, and L1/L2/L3 document verification cost policies are maintained contracts and are not tools newly implemented by this change. Local product contracts, prohibitions and execution commands are not expanded by adopting the shared policy.

## Verification and limits

`bash verify.sh --suite docs`, `--suite policy` (checks secret pattern hygiene only; not lock verification).

The checks in the above scope passed with exit 0. Also confirmed `git diff --check`, the new review/HANDOFF links, and the task-only diff. Independent of the native verifier's check scope, the committed-blob identities above were verified directly. Apps, Go/Swift build/test, Mac UI, real devices, installation, services, deployment, and remote publish/merge are not included in this verification. No access was made to the keychain, `~/.kc`, secret values, or real push/services.

An independent parent review confirmed the actual diff of the four files and this record, and approved the local task-only commit with no findings. No remote publish or merge was performed.

Current product and operational state and the next work are maintained by [HANDOFF](../../HANDOFF.md). This record is the basis for policy adoption and does not promote product acceptance.
