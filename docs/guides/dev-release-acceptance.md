---
status: proposal
owner: delivery
---

# Dev release install acceptance (v0.10.0-dev.N)

Goal: verify published dev assets **without touching the existing v0.8.0 installation**.

## Automated script

`scripts/verify-dev-release.sh` — uses only release assets and does not change real tokens,
the Keychain or the installation.

```bash
# published release (network)
scripts/verify-dev-release.sh --tag v0.10.0-dev.1

# offline verification with locally built assets
scripts/verify-dev-release.sh --tag v0.10.0-dev.1 --assets-dir dist

# verify through the real installer too (uses install.sh)
scripts/verify-dev-release.sh --tag v0.10.0-dev.1 --use-installer
```

Checks:

| Item | Method | On failure |
|---|---|---|
| SHA256SUMS | `sha256sum -c` (all assets) | abort |
| Host asset present | `uname` → `kc-<os>-<arch>` | FAIL (or `--allow-arch-skip`) |
| Installed bytes identical | asset → copy to a temp PREFIX, then `cmp` | FAIL |
| Version string | `<prefix>/kc --version` == tag | FAIL |
| MCP smoke | `scripts/verify-mcp-binary.sh` | FAIL |
| Provider lock | `kc-gateway -lock-report` → `provider_enabled=false` | FAIL |
| Existing install unchanged | `~/.local/bin/kc` sha256 before/after | FAIL |

Exit: `PASS` exit 0, `FAIL` exit 3. Prints one line of JSON.

## Platform matrix

| Platform | Method | Current |
|---|---|---|
| macOS arm64 | download asset → temp PREFIX → `--version`, MCP, (optional) mac-smoke | **PASS** by script (offline assets) |
| macOS amd64 | build, check arch, smoke in an environment where it can run | not run |
| Linux amd64 | install and MCP smoke on a GitHub runner or in Lima | next step |
| Linux arm64 | install and run on Lima Ubuntu aarch64 | next step |
| Android Termux | the Go linux/arm64 binary cannot run due to Bionic TLS alignment → Python client only | separate contract |

On macOS live (B10), `mac-smoke.sh` creates real Keychain items. Within this acceptance scope
**it is not run**. Real Keychain testing is a separately approved scope.

## Actual run result (offline, 2026-11-11)

```
assets                             local: .tmp/assets
checksums                          PASS
host_asset                         PASS (kc-darwin-arm64)
installed_bytes                    PASS
installed_version                  PASS
mcp_smoke                          PASS
provider_lock                      PASS   ← when the gateway asset was included
existing_install_unchanged         PASS
{"status":"PASS","tag":"v0.10.0-dev.1","host_asset":"kc-darwin-arm64"}
```

The current script returns `BLOCK` and exit 3 before running the binary when it detects a
checksum failure or a missing or duplicate checksum entry for the asset to run.

## Required checks after publishing

1. `gh release view v0.10.0-dev.1 --json isPrerelease,assets` → `isPrerelease=true`
2. `gh attestation verify kc-darwin-arm64 --repo camem2442/keycli`
3. Rerun the script above in network mode (`--tag`, `--use-installer`)
4. Confirm the existing installation `~/.local/bin/kc` hash is unchanged

## Gateway asset policy

The PR-02 candidate workflow includes Linux amd64 and arm64 Gateway builds. If that asset
exists on Linux, it runs a temporary copy of the downloaded file and checks the lock report
both in the default environment and with `KC_PROVIDER_EFFECTS=enabled`. No macOS Gateway asset
is included, and as with earlier releases, the check result is `SKIP` when the host has no
Gateway asset.

The workflow's downloaded-artifact check and the actual service startup and operational
acceptance are recorded as separate evidence.
