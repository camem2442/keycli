---
status: proposal
owner: delivery
---

# Release workflow contract (v1)

| tag or input version | channel | execution result |
|---|---|---|
| `v0.10.0-dev.1` | dev | may publish a prerelease in the `release` environment |
| `v0.10.0-rc.1` | rc | may publish a prerelease in the `release` environment |
| `v0.10.0` tag | stable | refused at `guard` until the PR-14 operational acceptance and publish approval |
| manual run with version `v0.10.0` | operational | produces only a workflow artifact in the private/internal repository |

## Tag verification and dry-run

```bash
gh workflow run release.yml -f tag=v0.10.0-dev.1 -f dry_run=true
```

`classify` confirms the input tag's object and peeled commit against the remote. `verify`,
`build` and `gate` check out that commit and re-cross-check the remote tag.
When the workflow ref selected in a manual run differs from the tag, it still builds from
the tag's commit. Binding and artifact verification use scripts from the separately
checked-out workflow SHA. The release target source must also include this contract's
Gateway version output and build.

## Private operational candidate

Manually run the default branch's workflow in the approved private/internal builder
repository. A user with repository workflow execution rights on GitHub enters the
reviewed SHA and the approval record.

```bash
gh workflow run release.yml -f tag=v0.10.0 -f candidate_channel=operational \
  -f candidate_source_sha="$REVIEWED_SOURCE_SHA" -f candidate_approval_ref="$APPROVAL_REF"
```

The `tag` input is the final version recorded in the binary. The candidate builds from the
selected SHA without creating a tag, and regardless of the `dry_run` value it cannot enter
the publish stage. An operational candidate run in a public repository is refused at
`classify`. At PR-13 acceptance, record the workflow run and artifact ID together with the
verified manifest digest. The approval reference is tracking information entered by the
operator; independent host verification and signed acceptance evidence are provided by
PR-13/14.

### UTM self-hosted verification

Only an operational candidate manually run from the default branch of the private
repository can select `-F use_utm_runner=true`. The dedicated runner requires the
`self-hosted`, `Linux`, `ARM64`, `keycli-pr02` labels and an execution environment with
SQLite, ripgrep, GitHub CLI and x86-64 binfmt. Only reviewed sources are delivered to the
runner, and its registration is removed after the job. `runner_mode` in `provenance.json`
records the selected path.

On this path, ARM64 checks run natively and AMD64 checks run under emulation on the ARM64
host. AMD64 native acceptance evidence is therefore needed separately. Omitting the runner
selection uses the existing GitHub-hosted path.

## Build and download checks

| asset | contents |
|---|---|
| `kc-{darwin,linux}-{arm64,amd64}` | 4 CLI builds |
| `keycli-linux-amd64` | legacy name compatibility |
| `kc-gateway-linux-{arm64,amd64}` | 2 Gateway builds |
| `kc-effectclient-linux-{arm64,amd64}` | 2 client builds that call the Gateway with a registered session |
| `provenance.json` | source SHA, workflow SHA, version, channel, run ID and attempt number, tag object or candidate approval reference |
| `bom.cdx.json` | CycloneDX 1.5 SBOM: one `required` component per module linked into the released binaries, each carrying an SPDX license id (or the `NOASSERTION` expression when the license wording is not recognized) with the license-file hash as a namespaced property, plus one subcomponent per binary with its SHA-256 |
| `THIRD-PARTY-NOTICES.txt` | upstream license text of every module with a license file in the module cache |
| `SHA256SUMS` | all of the above assets |

`bom.cdx.json` and `THIRD-PARTY-NOTICES.txt` are produced by `scripts/release-supply-chain.py`
from the binaries themselves (`go version -m`), so the SBOM lists what is shipped instead of
the full test graph of the module set. The generator reads license text from the local module
cache, needs no network and no third-party tool, and runs as part of
`scripts/lifecycle.sh release` before the checksums are written. The build channel, version and
source SHA stay the ones used for the binaries. A release job must call the same script when G4
admission enables it; adding the files without the checksums, and the checksum gate without the
file set, is not a valid release. The build and gate jobs run
`scripts/release-supply-chain.py verify --file dist/bom.cdx.json`, which applies the same
fail-closed rules as generation. The gate also checks out this repository at
`github.workflow_sha` into `release-control/` and runs
`scripts/release-contract.sh verify-bundle`, so the artifact file set and the checksum list in
that file are the authority for what may be published; both artifacts are listed there. The SBOM is a build-composition record: it does not establish
that the published bytes were produced from that source, which remains the provenance job's
scope.

The document does not use `component.hashes` for license files: that field means the hash of the
component itself, so a license-file hash would misstate the package. A license file hash is kept
in `keycli:license_sha256`. The generator refuses to emit a document without a CycloneDX header, a versioned metadata
component and at least one component of type `library`, or whose library component is not
`required` or whose binary subcomponent is not type `application` with a SHA-256. `verify`
applies the same rules to an existing file, so an empty or truncated SBOM fails instead of
reporting `0 components`. `verify` is a structural check: it does not prove that the document
describes the shipped binaries, which stays the provenance job's scope. An unresolved license is written as the SPDX expression
`NOASSERTION`, never as a license id. `--schema <bom-1.5.schema.json>` runs an optional strict
check against the upstream CycloneDX schema; it needs the `jsonschema` Python package and is not
part of the default path.

`verify` runs `verify.sh --suite all`. The immutable artifact ID and manifest digest
uploaded by `build` are passed to `gate`. `gate` cross-checks the file set and checksums,
then checks the version and full commit of the downloaded binaries on each Linux
architecture, the Gateway lock report, and the CLI MCP. dev/rc Gateways stay locked even
when given both `KC_PROVIDER_EFFECTS=enabled` and a live provider request. The operational
Gateway's lock report reflects the runtime activation setting. Real provider connections
and operational installation are a separate acceptance scope.

The publish job downloads only the artifact ID that passed both architecture gates and
re-checks the checksums. GitHub attestation records the provenance of the assets and the
workflow run. In a manual run, the tag's source SHA is confirmed from the `provenance.json`
included in the checksums. A candidate's provenance is metadata generated by the workflow
and is distinguished from the signed real-account acceptance evidence of PR-13/14.

### Host Provision CLI manifest candidate

From a clean, dedicated KeyCLI checkout at the reviewed source revision, use a Host
Provision checkout that supports the release manifest emitter. Set `KC_VERSION` to
the intended tag. The example builds an untagged local candidate.

```bash
candidate_parent=$(mktemp -d)
KC_VERSION=v0.10.0-dev.1 bash scripts/lifecycle.sh release \
  --host-provision /absolute/path/to/host-provision \
  --candidate-dir "$candidate_parent/assets" > "$candidate_parent/manifest.json"
```

The release build creates a new directory for the regular bundle and sends build messages
to stderr. Use an absolute path outside the KeyCLI checkout. Host Provision writes its
v1 manifest to stdout after checking the Go build
identity and hashing the four `kc-{darwin,linux}-{arm64,amd64}` executables. The CLI
builds embed the full source revision, and the manifest version drops the leading
`v` while the asset URLs use the full tag. The auxiliary binaries and provenance
files are part of the regular bundle only. Keep `manifest.json` beside the asset directory.

This command creates a local manifest candidate. A future publication must admit
`manifest.json` through the release gate and publish it with those exact CLI bytes.

## Repository settings

| target | rules to apply |
|---|---|
| `refs/heads/main` | required checks, no force-push, no deletion |
| `refs/tags/v*` | no tag update, no deletion |
| Environment `release` | restricted to refs and users with publish rights |

Remote confirmation and GitHub Release creation are separate requests. To prevent ref
changes during publishing, tag updates and deletions for release tags must be blocked by
repository rules. When the event SHA of a tag push is the peeled commit, an annotated tag
object replaced to point at the same commit before `classify` runs cannot be distinguished
by comparing with the event SHA alone. The protection rule must therefore apply from tag
creation, and the tag object recorded by `classify` is an observation at that moment.
