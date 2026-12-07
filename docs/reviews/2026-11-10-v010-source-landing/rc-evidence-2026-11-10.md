---
status: historical
owner: keycli-delivery
---

# v0.9/v0.10 RC evidence (2026-11-10)

## Source identifiers

| Item | Value |
|---|---|
| landing branch | `landing/keycli-v010-source-history-20261110` @ `18f3b03` |
| payload commit | `80bdd82b` (Tree `ee735340`) |
| Tree including docs | `812718c0` (payload + docs commit) |
| host bridge branch | `opencode/kc-hostbridge-20261110` @ `7f19eb8` (Tree `6c456bb6`) |
| OCI WIF | same branch, `internal/identity/ociwif` |
| workspace-infra | `opencode/keycli-delivery-receipt-20261110` @ `b99824a` |
| Go | `go1.22.12 darwin/arm64` (local) / CI `linux/amd64` |
| base `origin/main` | `4c972d98` |

## Local release artifacts (commit `7f19eb8`, Go 1.22.12, `CGO_ENABLED=0`)

```
1ac731340f4c8ccf83feb2f1676ddf2904a284372f099df8a1cf5c53f5271bc2  kc-darwin-amd64
ec88c545df45edb9009f9da1d8cbbb5a663033420e94df12e13c108cab1eb414  kc-darwin-arm64
d1c0ba922e5ad601eb8c55001c5f805f2815dade75271c41f97e97a6a9460d76  kc-linux-amd64
6a20633abba7280525117866a49abc777411f7814a095f127eb4f61527236231  kc-linux-arm64
b12144db31ffef5498d5aa06173aaf9e4d0e6a62ae5d02662586810e491d18fb  keycli-linux-amd64
```

Note: these hashes are **local builds** and are not proof of signing or reproducible
builds. Rebuilding from the same commit and the same Go version must produce identical
output, and this does not claim that they match the Linux CI artifacts.

## Correction to the `verify.sh --suite release` verdict

What earlier reports wrote as "release ok" was **inaccurate**. On macOS
`run_release`:

1. `scripts/lifecycle.sh release` → 4 targets + `keycli-linux-amd64` + `SHA256SUMS` produced: **success**
2. `scripts/verify-mcp-binary.sh dist/kc-linux-amd64` → attempts to run a Linux binary on macOS
   → `exit 126` (`exec format error`): **cannot execute**

So the local verdict is "artifact generation ok / MCP execution step NOT_VERIFIED (Linux only)".
This step is only valid in Linux CI (`./verify.sh --suite all`).

## Status ladder

| Step | Status | Basis |
|---|---|---|
| `SOURCE_VERIFIED` | **PASS** (KeyCLI landing/host bridge/OCI, infra WI-KC-01/02) | Tree `ee735340` triple reproduction, 74 + 20 + 16 tests |
| `INTEGRATION_VERIFIED` | **PARTIAL** | #61 CI reuses the code-equivalent scope, landing PR CI not yet produced |
| `HOST_VERIFIED` | **NOT_VERIFIED** | no admission run on a real host |
| `PROVIDER_VERIFIED` | **NOT_VERIFIED** | 0 provider GET/mutation calls |
| `OPERATING_ACCEPTED` | **NOT_VERIFIED** | no mac-smoke, no real-account acceptance |
| `RELEASED` | **BLOCKED** | no tag or release authority |

Do not mix these six steps. `SOURCE_VERIFIED` does not imply `PROVIDER_VERIFIED`.

## Installed binary boundary

- Current installation: `~/.local/bin/kc` = v0.8.0 (`ad30607`), sha256 `fd84b597…`
- **Do not replace it.** This candidate is not an installation target.
- Rollback: nothing to undo because the installation was not touched. No release tag was created either.

## Remaining conditions for acceptance as a release candidate

1. Create the landing PR and confirm that the PR's exact test-merge Tree is `ee735340`
2. Linux CI `./verify.sh --suite all` succeeds (including the release suite)
3. Run mac-smoke once on a real Mac (throwaway `kc.test.*`)
4. `TRUSTED_HOST` promotion: prove that a real host process isolates credentials
5. Confirm the v0.9.0 scope (CLI surface: `delivery plan|status`, `auth probe`) and approve the release notes
6. Separate approval for tag and release publication
