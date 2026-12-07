---
status: proposal
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# v0.9.x → v0.10.0 release plan (proposal)

Current baseline: `main 4c972d98`, latest release **v0.8.0** (2026-11-08), installation pin also
v0.8.0 (`~/.local/bin/kc` → `kc version v0.8.0 (ad30607)`). This document is a proposal and no tag
has been created yet.

## Facts first: what the candidate actually exposes

`internal/rotation` (all of K10) is **not wired into the CLI**. In the candidate Tree, the only
package importing `internal/rotation` is itself, and it is not in the command registration in
`root.go`. So if the candidate were released as-is, the only user-visible change would be the K09
surface.

| Surface | Status | Note |
|---|---|---|
| `kc delivery plan --profile <name>` | exposed | offline profile validation, `--json` metadata v1 |
| `kc delivery status` | exposed | reads only the local journal, does not touch providers |
| `kc auth probe --offline --profile --claims` | exposed | compares synthetic claim fixtures, does not accept JWT and does not authenticate with providers |
| `internal/delivery/{githubdelivery,cloudflaredelivery,freegate}` | library only | not wired into the CLI |
| `internal/rotation/*` (K10-01~06) | library only | not wired into the CLI |

## Version placement proposal

| Version | Scope | Entry conditions |
|---|---|---|
| **v0.9.0** | 3 K09 surface commands + K09/K10 library source | landing merged + CI green + release artifacts + release notes |
| **v0.9.1** | follow-up fixes (doc regression, macOS TMPDIR, etc.) | if needed |
| **v0.10.0** | rotation CLI exposure + real provider account acceptance | CLI wiring Goal + real provider approval + mac-smoke |

Reason: putting rotation in v0.9.0 produces a state where "the version went up but there is no
command". For K10, raising the version to v0.10.0 once the CLI and real acceptance are done better
matches the release history and user expectations.

## v0.9.0 gates

| ID | Gate | Basis | Status |
|---|---|---|---|
| R1 | source landing merge approval | explicit user approval (outside this scope) | **HOLD** |
| R2 | landing PR CI green | existing #61 evidence reused in the code-equivalent scope, PR test merge Tree compared against the candidate Tree | reusable / re-confirm at PR time |
| R3 | docs suite | `verify.sh --suite docs` local ok | **PASS (local)** |
| R4 | release artifacts | `scripts/lifecycle.sh release` → kc 4 targets + keycli-linux-amd64 + SHA256SUMS | artifact generation PASS (local) / MCP execution step is Linux CI only **NOT_VERIFIED** |
| R5 | mac-smoke | needs a real Mac and real keychain | **NOT VERIFIED (not run)** |
| R6 | installation pin update | replace `~/.local/bin/kc` | **HOLD** |
| R7 | release notes | check whether CLI contract v1 fields are added (addition = compatible) | needs writing |

Note: on macOS, `verify-mcp-binary.sh` cannot run a Linux binary (exit 126), so the full release
suite only holds in Linux CI. R4 verifies only up to local artifact generation. Tag and GitHub
Release creation is `RELEASE=not_authorized`, so it is not performed.

## v0.10.0 prerequisites (separate Goal)

1. rotation CLI wiring (`kc rotation plan|prepare|attest|finalize`, etc.) + contract document update.
   Contract field **additions are compatible** (`v` stays), only removal or semantic change bumps `v`.
2. Secure `TRUSTED_HOST`: WI-KC-02 (Trusted Host Admission + Writer/Grant validation).
3. Real provider acceptance (approved account, scope, budget):
   - Cloudflare: Free plan signed evidence + inactive version stage/observe
   - GitHub: one generation-scoped Actions Secret round trip
   - OCI: Vault Secret Version read-only identity check → deletion scheduling last
4. mac-smoke: real Mac, throwaway `kc.test.*` only.

## Release notes outline (v0.9.0)

- Added: `kc delivery plan`, `kc delivery status`, `kc auth probe` (offline).
- Added (library): Cloudflare inactive version stage/observe/reconcile, Free-only signature gate,
  K10 rotation plan/prepare/attest/revoke, provider identity GET, lifecycle effect.
- Security: provider mutation does not run without a trusted host callback. Uncertain responses are
  preserved as `UNKNOWN_EFFECT` and are not retried automatically.
- Not verified: real provider account behavior, mac GUI path, rotation CLI (not wired).

## Rollback

So that the landing can be reverted with a single revert, using the **linear replay branch**
(`80bdd82b`) as the payload is recommended ([merge-strategy-decision.md](merge-strategy-decision.md)).
On revert, `dist/`, the installation pin and the release tag are rolled back separately (the tag is
not applicable because it was not created).
