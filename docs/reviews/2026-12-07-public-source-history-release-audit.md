# Independent public verification and audit (2026-12-07)

Status: PARTIAL. Snapshot: [main 6e42717b](https://github.com/camem2442/keycli/commit/6e42717be72deebcb119258cea85b5f4a54108f4). This is source and metadata evidence, not an operational acceptance, vulnerability clearance, license opinion, or release approval.

## Reproduction boundary

[PR #169](https://github.com/camem2442/keycli/pull/169) merged at 07:23:29 UTC. [Verify run 47770998392](https://github.com/camem2442/keycli/actions/runs/47770998392) on its exact head passed checkout, Go setup, formatting/vet/unit tests, docs, secret-pattern scan, Darwin cross-vet and Linux ARM64 build. The public workflow uses a single Ubuntu runner, read-only contents permission, checkout without persisted credentials, and the toolchain from go.mod. No checkout of private infrastructure is declared by that workflow. This is evidence of the CI source path, not an independently reproduced anonymous clone, a native macOS run or the complete release gate.

The private workspace policy lock remains intact. Missing private policy bindings are NOT VERIFIED, not permission to bypass them. External contributors can reproduce the source checks without claiming maintainer policy or operational acceptance.

An anonymous clone attempted in the audit environment failed at DNS resolution for github.com. No dependency downloads, credential access, provider calls, artifact execution or release publication were performed in this audit.

### Clean Linux source verification

On a disposable Linux environment with Git, Bash, Python 3 and the intended Go toolchain (go.mod declares Go 1.22), run the following from a trusted system PATH. The temporary checkout and caches must not contain real accounts or existing credentials. Network is needed only for public Git and public Go dependencies; no private repository is needed for this recipe.

```bash
scratch="$(mktemp -d)"
mkdir -p "$scratch/home"
env -i PATH="$PATH" HOME="$scratch/home" \
  GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
  git clone --no-tags https://github.com/camem2442/keycli.git "$scratch/source"

cd "$scratch/source"
git checkout --detach 6e42717be72deebcb119258cea85b5f4a54108f4
env -i PATH="$PATH" HOME="$scratch/home" CGO_ENABLED=0 \
  GIT_CONFIG_NOSYSTEM=1 GIT_CONFIG_GLOBAL=/dev/null GIT_TERMINAL_PROMPT=0 \
  GOTOOLCHAIN=local GOPROXY=https://proxy.golang.org GOSUMDB=sum.golang.org \
  GOVCS='*:off' GOCACHE="$scratch/cache" GOMODCACHE="$scratch/modules" \
  bash -euo pipefail -c '
    git rev-parse HEAD
    go version
    go mod download
    go mod verify
    bash verify.sh --suite unit
    bash verify.sh --suite docs
    bash verify.sh --suite policy
    GOOS=darwin GOARCH=arm64 go vet ./...
    GOOS=darwin GOARCH=amd64 go vet ./...
    GOOS=linux GOARCH=arm64 go build ./...
  '
```

Record exact commit, Go version, OS/architecture, individual outcomes and any network or dependency blocker. The historical SHA above reproduces the observed snapshot; use a separately reviewed full SHA for a new change. Do not use the all suite as an anonymous Linux substitute: it additionally builds release artifacts and invokes mac-smoke. A local development artifact build, native smoke, independently reproducible binary comparison, and published artifact integrity are separate receipts. No new hosted job or private runner registration is needed.

## Public history and release inventory

Read-only GitHub API observations:

- [Repository](https://github.com/camem2442/keycli): public, MIT, default branch main.
- [Snapshot tree](https://api.github.com/repos/camem2442/keycli/git/trees/6e42717be72deebcb119258cea85b5f4a54108f4?recursive=1): not truncated, 592 blobs and 111 trees, no gitlinks or symlinks, no blob larger than 1 MiB; a limited filename-pattern screen returned no candidate. This does not scan blob contents or history.
- [Head refs](https://api.github.com/repos/camem2442/keycli/git/matching-refs/heads/): 147 refs at observation; [tag refs](https://api.github.com/repos/camem2442/keycli/git/matching-refs/tags/): 12. Main-only scanning would miss side branches.
- [Releases](https://github.com/camem2442/keycli/releases): 12 visible releases (10 stable, 2 prerelease), 66 asset records, all with SHA-256 digest metadata and all 12 with a checksum manifest. None of the observed asset names is a separate provenance, SBOM or third-party notice file. Asset metadata alone cannot establish whether notices are embedded or independent attestations exist.
- [Latest stable](https://github.com/camem2442/keycli/releases/tag/v0.8.0): v0.8.0 (2026-11-08). The two v0.10.0-rc.1000/1001 releases (2026-11-18) each list only ARM64 CLI, ARM64 gateway and checksum manifest. Do not represent either as the stable operational release or assume the current release contract applies retrospectively.
- The rulesets collection returned an empty list. Branch-protection read returned 403; force-push, tag immutability, required checks and release environment enforcement remain NOT VERIFIED, not absent.

### History audit

Use a disposable, fully fetched mirror of the public repository (not a shallow or partial clone). Capture the observed branch and tag refs before and after download; reconcile a moving snapshot before declaring coverage. Do not push, rewrite history, fetch private data, or place findings in public logs. Run the audit script from a separately reviewed checkout against the local mirror:

```bash
python3 scripts/audit-public.py history /path/to/disposable-public-mirror.git
```

The screen visits unique objects reachable from all local refs, scans blobs, commit/tag content, and tree entry names, and returns only category counts. Exit 0 means no candidates in the enumerated scope, 1 means candidates require private triage (including ordinary emails or paths), and 2 means incomplete/inconsistent input. It rejects shallow and promisor repositories and marks oversized objects incomplete. It does not claim coverage of server-retained unreachable commits, forks, hidden PR refs, Git LFS external objects, compressed secrets or unrecognized encodings. Do not disclose matching values; independently assess credential rotation or privacy remediation if a genuine exposure is confirmed. The current repository's actual complete-history screen has NOT RUN.

### Release audit

Obtain a paginated public release metadata snapshot and the exact assets for each visible tag into a disposable directory, one subdirectory per tag. Preserve the JSON array of metadata as a separate file outside those directories. Do not execute historical binaries or publish a replacement release.

```bash
python3 scripts/audit-public.py releases /path/to/releases.json /path/to/assets
```

The script checks the exact asset set, byte size, API digest, and complete checksum manifest; it also screens asset bytes for candidate secret/privacy patterns. Exit 0 means checked bytes match and no pattern candidates in the supplied snapshot; exit 1 means pattern candidates; exit 2 means inconsistent or incomplete input. It does not validate signatures, independent build provenance, archive contents, vulnerability status or license compliance. Binary downloads were unavailable to the audit connection, so all 66 asset bytes and the actual manifests are NOT VERIFIED. Verify metadata completeness separately; a subset JSON is not a full release audit.

### Dependency and license audit

The pinned source go.mod declares 11 direct and five indirect module requirements. The root MIT license is present. No separate third-party notice or SBOM path was observed in the source tree by the filename inventory. This is not a determination that notices are legally missing or present in binaries.

In the clean environment after the public dependency download, save the following locally:

```bash
go list -m -json all > /path/to/private-audit/modules.json
go mod download -json > /path/to/private-audit/downloads.json
```

Use the resolved module directories and versions to inventory LICENSE, COPYING and NOTICE files and their content; inspect the actual package closure used by each release build, including its exact source tag rather than only main. Map obligations to source and distributed binary notices, check licenses for vendored assets and non-Go content, and keep unknown or incompatible licenses open pending review. Retain an SPDX/CycloneDX inventory and third-party attribution only after verification. Dependency license contents, package closure, advisories and historical release obligations remain NOT VERIFIED.

## Remaining acceptance

| Item | Status |
|---|---|
| Exact-head public CI for #169 | COMPLETE |
| Anonymous independent source reproduction | BLOCKED by DNS in this environment |
| Public source-tree and release metadata inventory | COMPLETE for the observed snapshot |
| Full reachable history content and privacy review | NOT VERIFIED |
| Historical release byte/integrity, provenance and license review | NOT VERIFIED |
| Actual dependency-license review and third-party notices | NOT VERIFIED |
| Operational provider acceptance | NOT VERIFIED; separate from this audit |

The synthetic audit self-test uses a disposable Git repository and non-executable fake release bytes. It proves only the scanner's limited regression behavior, not that the public repository or releases are free of findings. No real account or credential access is authorized by this document.
