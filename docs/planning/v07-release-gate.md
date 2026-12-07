# v0.7.0 release gate (GO/NO-GO)

**Status:** COMPLETE — v0.7.0 release + operational close (2026-10-29). Scope: limited to the gates in the table below. Evidence: [v07-operational-evidence.md](./v07-operational-evidence.md).
Remaining acceptance (outside this gate's scope): a single Codex/Claude turn **NOT VERIFIED**, one agent+policy run **NOT VERIFIED**, a real PUT through the KC-59 alias **NOT VERIFIED**, KC-25 (gh 401, when reproduced).

| Gate | Status |
|------|--------|
| Linux `verify.sh --suite all` (excl. mac-smoke on Linux) | COMPLETE (v0.7.0+) |
| `kc exec --require` | COMPLETE |
| KC-22 PR #11 | CLOSED — ADR 0006 |
| KC-57 cursor_api_key alias | COMPLETE on `main` (`c14354d`) |
| KC-59 post-merge alias smoke (Mac) | COMPLETE — alias resolution plus `kc push cursor --dry-run` only; a real PUT through the alias is NOT VERIFIED |
| Cloud install build `bld-6404dc8d` | SUCCEEDED + Activate; fresh VM smoke COMPLETE (KC-40) — see [v07-operational-evidence.md](./v07-operational-evidence.md) |
| Mac mac-smoke / push cursor (real PUT, list, DELETE) | COMPLETE (KC-55) — see [v07-operational-evidence.md](./v07-operational-evidence.md) |
| Mac `kc push gh` (`camem2442/keycli`, `--app actions`) | COMPLETE (KC-55, dry-run/set/delete); other `--app`/`--user` scopes are NOT VERIFIED |
| Acceptance matrix | PARTIAL (Codex/Claude NOT VERIFIED) |

Rollback: install `KC_INSTALL_REF=v0.6.0 bash scripts/install.sh`.
