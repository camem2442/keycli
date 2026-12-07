---
status: partial
owner: delivery
---

# Release supply-chain artifacts (2026-12-07)

The public release asset set carries no build-composition record. The public audit of the
2026-12-07 releases found 66 of 66 assets intact, but nothing in the release described the
module set behind the binaries, and the pre-v0.10 binaries embed the CI builder path
(`/Users/runner/`), which later builds avoid through `-trimpath`.

This record covers adding an SBOM and third-party license notices to the release path.
It does not publish a release, rewrite history or change an existing asset.

## Decision

- **In-repo generator instead of an external SBOM tool.** `scripts/release-supply-chain.py`
  reads the module list from the released binaries (`go version -m`) and license text from the
  local module cache. This keeps the release path offline, CGO-free and free of a second
  toolchain: the current CycloneDX Go tool requires a newer Go than the product build, which
  would add a pinned tool environment that cannot be verified from this repository. A tool
  migration remains possible later; the artifact name and the contract entry stay the same.
- **One SBOM per release, not per binary.** All nine binaries are built from one module graph,
  so nine near-identical documents would add no information. Each binary is recorded as a
  subcomponent with its SHA-256, and the version and source SHA are recorded once.
- **Composition, not provenance.** The SBOM states which modules the binary was built from.
  It does not prove that the published bytes came from that source; GitHub attestation and
  `provenance.json` keep that role.
- **Checksums stay authoritative.** `bom.cdx.json` and `THIRD-PARTY-NOTICES.txt` are added to
  the asset list before `SHA256SUMS` is written, so the existing checksum gate covers them.

## Changed

| path | change |
|---|---|
| `scripts/release-supply-chain.py` | new: `sbom`, `notices` and `self-test` |
| `scripts/lifecycle.sh` | `release` emits both artifacts before checksums |
| `verify.sh` | self-test in the docs suite; the release suite asserts both assets exist |
| `docs/contracts/release-workflow-v1.md` | asset table and generator requirement |

## Verification

```
python3 -B scripts/release-supply-chain.py self-test     # synthetic graph, licenses, scopes
bash scripts/lifecycle.sh release                        # 9 binaries + 2 artifacts + SHA256SUMS
```

Local result (macOS arm64, Go 1.27.3): 15 components, 4 license ids
(Apache-2.0, BSD-3-Clause, ISC, MIT), no `NOASSERTION`, 9 binary subcomponents,
43 KB notices, checksums covering all 11 files.

## Not verified

- `release.yml` stays `if: false` (G4 SOURCE HOLD). The workflow step that must call the
  generator when admission opens is not written or executed, so the release path in CI is
  **NOT VERIFIED**.
- Go 1.22.12 toolchain equivalence: the local run used Go 1.27.3.
- SPDX detection is marker-based over the license file. A module with unusual wording yields
  `NOASSERTION` and must be reviewed by hand; the self-test covers that path.
- SBOM validity against the official CycloneDX schema was checked structurally only.
