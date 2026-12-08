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

## Correction after review (same day)

The first version of the generator, merged as #172, wrote three fields in a way that misstates
the artifact. All three are fixed in the follow-up:

| defect | why it is wrong | fix |
|---|---|---|
| license file SHA-256 in `component.hashes` | that field is the hash of the component, so the SBOM claimed the package digest was the license file digest | license file name and hash moved to the namespaced properties `keycli:license_file` / `keycli:license_sha256`; library components carry no `hashes` |
| linked modules marked `optional` because Go calls them indirect | `Indirect` only says our own source does not import the module directly; a module linked into a shipped binary is a required component | every linked module is `required` |
| `NOASSERTION` placed in `license.id` | `license.id` must be an SPDX license id; `NOASSERTION` is an SPDX expression value | unresolved licenses are emitted as `{"expression": "NOASSERTION"}` |
| `verify` accepted a document with no library components | an empty component list passes every per-component rule, so a truncated SBOM would report `0 components` and pass | `verify` and generation now require a CycloneDX document with a versioned metadata component and at least one library component |

`validate_document()` now fails closed on all three cases and runs before the file is written, and
the self-test mutates a valid document in each way to prove the validator rejects it.

The first version of the validator still accepted `optional` and `excluded` because it only
checked that the scope was a legal CycloneDX value. That check was too weak for this generator:
every component comes from a module linked into a shipped binary, so any scope other than
`required` misstates the artifact. The validator now requires `required`, and it also requires a
SHA-256 on every binary subcomponent so the real artifact hashes cannot be dropped. It also
rejects a document without a CycloneDX header, a versioned metadata component or any library
component, so `verify` cannot succeed on an empty or truncated file.

An independent review of that change found four smaller gaps, all fixed before merge: the
component list was only checked for length, so a non-`library` component passed; a non-object
`metadata` or component raised `AttributeError` instead of a clean rejection; `specVersion` was
stringified, so the JSON number `1.5` passed; and the contract did not say that `verify` is a
structural check rather than provenance. Rules now require `type: library` and
`type: application`, check every field's JSON type, require a string `1.x` `specVersion`, and
the contract states the limit.

## Verification

```
python3 -B scripts/release-supply-chain.py self-test     # synthetic graph, licenses, scopes
bash scripts/lifecycle.sh release                        # 9 binaries + 2 artifacts + SHA256SUMS
```

Local result (macOS arm64, Go 1.27.3): 15 components, all `required`, 4 license ids
(Apache-2.0, BSD-3-Clause, ISC, MIT), no `NOASSERTION`, no component `hashes`,
9 binary subcomponents, 43 KB notices, checksums covering all 11 files. The document also
passed the upstream CycloneDX 1.5 schema with 0 errors (`--schema`, `jsonschema` 4.25.1).

## Workflow wiring

`release.yml` already invoked `scripts/lifecycle.sh release`, so the SBOM and notices existed in
the build output but nothing checked them. The build and gate jobs now run
`scripts/release-supply-chain.py verify --file dist/bom.cdx.json`, which applies the same
fail-closed rules used at generation, and the release suite runs the same command.

The gate's `verify-bundle` step is not an external dependency: the release workflow checks out
this repository at `github.workflow_sha` into `release-control/`, so
`scripts/release-contract.sh` is this repository's own file and its asset list is the authority
for the published file set. It listed nine binary files (including the compatibility filename), `provenance.json` and `SHA256SUMS` but
not the two new artifacts, so a bundle containing them would have failed the gate. The list now
includes `bom.cdx.json` and `THIRD-PARTY-NOTICES.txt` in `SHA256SUMS` order.

Rehearsed locally against the real `dist/` output, with a generated `provenance.json` and
`MANIFEST_SHA`: the updated script accepts the bundle, the pre-change script rejects it
(`unexpected artifact file set`), and removing `bom.cdx.json` from `dist/` is rejected again.

## Not verified

- `release.yml` stays `if: false` (G4 SOURCE HOLD), so none of these workflow steps has run in
  CI. The bundle check was rehearsed locally on the real artifact set, but the CI release path
  remains **NOT VERIFIED**.
- Go 1.22.12 toolchain equivalence: the local run used Go 1.27.3.
- SPDX detection is marker-based over the license file. A module with unusual wording yields
  `NOASSERTION` and must be reviewed by hand; the self-test covers that path.
- The schema check is a manual step: it needs the `jsonschema` package and a downloaded
  `bom-1.5.schema.json`, and it is not part of `verify.sh`.
