---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# PR dependency matrix (#47–#63)

Baseline: 2026-11-10 KST, `origin/main = 4c972d9815cf0f89f52dbcd91a772376c8c297dd`
(confirmed identical to the pinned baseline). All values were read directly with `git cat-file` /
`git ls-tree` / `git diff-tree` and cross-checked against the GitHub API (`refs/pull/*/head`,
`refs/pull/*/merge`).

## Directional DAG (confirmed from observations)

```
main 4c972d98
 └─ #47 e61beed4 (K09-01~03)
     ├─ #48 1edf3cc5 (K09-04A)
     │   └─ #50 378b59e6 (K09-04B)
     │       └─ #55 87bc3a34 (Version tag)
     │           └─ #59 e6c9d0fb (Free gate)
     └─ #49 ffc83ea0 (K10-01)
         └─ #51 8dce0c6d (K10-02)
             └─ #52 82269ad4 (K10-03)
                 └─ #53 7e6da52f (K10-04)
                     └─ #56 54b087e3 (K10-04 fix)
                         └─ #58 d9255689 (K10-05)
                             ├─ #62 dd77ef65 (K10-05 test fix)
                             └─ #60 010d4d37 (K10-06)
                                 └─ #63 18ff271c (K10-06 fix)
```

Verification-only (not implementation ownership, **DO NOT MERGE**):

```
#54 76fb6afd  (base #47, tree 2077e2b7) — K09-04B + K10-04 join + Cloudflare REST repair
#57 60dca535  (base #54, tree 56bd06c9) — #54 + #55 + #56 blob overlay
#61 2ce3ccb0  (base #57, tree ac5c3d4a) — #57 + #59 + #60 blob overlay + #62/#63 reflected
```

## Owning PR table

`Tree` is the Tree SHA of each PR head commit. `Changed` is the number of unique changed paths in
base..head. `Verification run` is the actual run that included that source.

| PR | Goal | base SHA | head SHA | Tree | Changed | Verification run |
|---|---|---|---|---|---|---|
| #47 | K09-01~03 scoped plan / GitHub WIF / durable journal | `4c972d98` | `e61beed4` | `a8206468` | 30 | local + via upper stack |
| #48 | K09-04A Cloudflare inactive version adapter | `e61beed4` | `1edf3cc5` | `0032a5ea` | 2 | via #54 CI |
| #50 | K09-04B journaled observe/reconcile | `1edf3cc5` | `378b59e6` | `302d58bf` | 7 | via #54 CI |
| #55 | Worker Version tag double verification | `378b59e6` | `87bc3a34` | `e6ac3752` | 2 | via #57 CI |
| #59 | Free-only signed gate | `87bc3a34` | `e6c9d0fb` | `ae9bbf7b` | 3 | #61 CI (direct) |
| #49 | K10-01 static key retirement plan | `e61beed4` | `ffc83ea0` | `2d763a04` | 2 | via #53/#54 |
| #51 | K10-02 prepared generation | `ffc83ea0` | `8dce0c6d` | `72a10523` | 2 | via #53/#54 |
| #52 | K10-03 consumer proof | `8dce0c6d` | `82269ad4` | `83561007` | 2 | via #53/#54 |
| #53 | K10-04 first-generation retirement attempt | `82269ad4` | `7e6da52f` | `c3d89f34` | 3 | via #53/#54 |
| #56 | provider-bound old identity | `7e6da52f` | `54b087e3` | `a61491e3` | 6 | via #57/#61 |
| #58 | K10-05 read-only identity GET | `54b087e3` | `d9255689` | `8369a38e` | 6 | #61 CI (direct) |
| #62 | Journal path contract test fix | `d9255689` | `dd77ef65` | `adcc31e8` | 1 | included in #61 CI |
| #60 | K10-06 issuer/revoker separation | `d9255689` | `010d4d37` | `247484b3` | 6 | #61 CI (direct) |
| #63 | Cloudflare token expiry bounds | `010d4d37` | `18ff271c` | `45aa6b01` | 3 | included in #61 CI |

The 14 PRs have **75** unique changed paths in total (sum before deduplication). Per-file blob SHAs
are owned by `owning_prs[].files` in [exact-source-manifest.json](exact-source-manifest.json).

## The 5 fixes that must be included — actual inclusion confirmed

| Requirement | Owning PR | How confirmed | Result |
|---|---|---|---|
| Fix Worker Versions REST response shape | #50 (`internal/target/cloudflare/version_observe.go`) | candidate blob == `#50` head blob (`git diff-tree` shows no `M`) | included |
| Strengthen Version Tag double verification | #55 (`version_observe.go`, `version_observe_test.go`) | candidate blob == `#55` head blob, `TestVersionTagNeedsIndependentWorkerVersionAPIProof` present | included |
| Protect identity of existing credentials | #56 (`revocation_identity.go`, `finalize.go`, guide) | candidate blob == `#56` head blob | included (**1 documentation file missing in the #61 Tree**) |
| Fix journal test contract | #62 (`provideridentity_test.go`) | candidate blob == `#62` head blob (`9bf1a525`) | included |
| Bound token expiry | #63 (`providerlifecycle/cloudflare.go`) | candidate blob == `#63` head blob, 5-minute lower and 24-hour upper bound checks | included |

## Per-stack detail

### #47 — K09-01~03 (foundation)

30 paths: `internal/delivery/*`, `internal/delivery/journal/*`, `internal/identity/githubwif/*`,
`internal/target/gh/rest*.go`, `internal/cli/{auth,delivery,delivery_status}.go`, `go.mod`,
`docs/contracts/cli.md`, `docs/guides/delivery-plan.md`.
The `go.mod` change is only a `golang.org/x/sys` bump, and `go.sum` is not a change target (no module
re-resolution).

### #48 → #50 → #55 → #59 — Cloudflare/K09 line

- #48: adds only `version_stage.go` plus tests. No provider mutation (synthetic transport).
- #50: modifies `version_stage.go` and adds `version_observe.go`, `cloudflaredelivery/{run,reconcile}.go`
  and `docs/guides/cloudflare-inactive-stage.md`. Reconcile is **bound to the original journal write
  intent** (`TestReconcileRequiresDistinctCurrentReadGrantAndExactOriginalWrite`).
- #55: modifies the tag judgement in `version_observe.go` so it is verified by the **independent
  Worker Version API** rather than Wrangler output. This is the only point that overwrites a file
  created by #50, so the order must be fixed.
- #59: `internal/delivery/freegate/gate.go` + `docs/guides/cloudflare-freegate-signed-pilot.md`.
  It requires an ed25519 Owner signature, a pinned account ID, a match against real inventory and
  Free plan evidence, and blocks without a provider read on any mismatch.

### #49 → #51 → #52 → #53 → #56 — K10 line

- #49 `rotation/plan.go`, #51 `rotation/prepare.go`, #52 `rotation/attest.go`,
  #53 `rotation/finalize.go` + `docs/guides/credential-rotation-lifecycle.md`.
- #56 modifies `finalize.go` and adds `revocation_identity.go`. That is, #56 overwrites a file
  created by #53, so the order #53 → #56 is forced.
- #56 requires `RevocationGrant.OldIdentityDigest` plus a separate `VerifyOldCredential` callback.
  An "arbitrary JSON hash" or merely registering a callback is not accepted.

### #58 → #62 → #60 → #63 — read-only lookups and lifecycle effects

- #58 `rotation/provideridentity/*` (GitHub/Cloudflare/OCI read-only GET) + guide.
- #62 changes #58's tests from using a temporary path to the **actual KeyCLI journal path contract**
  (absolute, non-symlink, 0700). No code change.
- #60 `rotation/providerlifecycle/*` — separates issuer (Create) from revoker (Delete) and requires a
  host-scoped `HostAuthorize` callback.
- #63 forces an `now+5m ~ now+24h` expiry window on `CreateCloudflareAccountToken`.
  Anything outside the range is rejected before the provider call.

## Gaps, overlaps and conflicts

- **Overlapping paths**: `docs/guides/credential-rotation-lifecycle.md` (added by #53 → modified by
  #56), `internal/target/cloudflare/version_observe.go` (added by #50 → modified by #55),
  `internal/rotation/finalize.go` (added by #53 → modified by #56),
  `internal/rotation/provideridentity/provideridentity_test.go` (added by #58 → modified by #62),
  `internal/rotation/providerlifecycle/{cloudflare.go,client_test.go}` and
  `docs/guides/provider-lifecycle-effects-v010.md` (added by #60 → modified by #63).
  All are **linear follow-up modifications**, and no two different PRs compete over the same blob.
- **Source conflicts**: 0. `git apply --check` passed for all 14 patches, and the blob overlay method
  produced the same Tree.
- **Fixes, documents or tests missing from the original PRs**: none. The candidate exactly matches
  the union of the 14 PR head blobs (cross-validation result in
  [git-blob-parity-report.md](git-blob-parity-report.md)).
- **Defect in the verification-only PR**: the #61 Tree (`ac5c3d4a`) does not contain the K10-04R
  section added by `#56`. That path's blob has reverted to the `#53` state (`13993e9e`). The candidate
  keeps the `#56` head blob (`449296d2`).

## Out of scope (not mixed in)

- The #46 design document (= `docs/keycli-v09-multicloud-implementation-20261110`), #45 CI Guard,
  #29 Recipient, #42 Policy and #40 policy closeout are independent work. They were not included in
  the candidate.
- #40 is the active branch of the current shared checkout (`docs/policy-lifecycle-closeout`), so that
  worktree was not touched.
