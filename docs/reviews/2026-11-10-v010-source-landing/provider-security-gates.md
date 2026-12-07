---
status: historical
owner: keycli-delivery
last_verified_commit: 7bbc01d533a0c7ca9eb8ff43cf51878f42289ace
---

# Provider security gates (fail-closed) mapping

Based on candidate Tree `ee735340`. Each item is written as "state that must be rejected → actual
rejection point → regression test". All tests use **synthetic transport** only (injected
`http.RoundTripper` or a `net/http` replacement function), and there are 0 real-domain calls.

## 1. The 15 mandatory items

| # | State that must be rejected | Implementation point | Regression test |
|---|---|---|---|
| 1 | different repository/owner/account/region/target | `internal/rotation/finalize.go` `validOldCredentialIdentity`, `provideridentity/*` ID regex, `target/gh/rest.go` scope check | `TestFinalizeRejectsProviderMismatchesBeforeEffect`, `TestGitHubRepositorySecretIdentity`, `TestCloudflareAccountTokenIdentity`, `TestOracleVaultVersionIdentity`, `TestPutSecretRESTFailsBeforeWriteOnWrongIdentity` |
| 2 | changed HEAD/Plan/Grant/generation | `journal.Intent{TargetDigest,PlanDigest,GrantDigest}`, `plan.ID` recomputation, `generation` number comparison | `TestDispatchRecordsAcknowledgementAndRejectsReplay`, `TestPrepareDeniesForgedPlanBeforeEffects`, `TestFinalizeRejectsForgedGrantBeforeEffect`, `TestGitHubDeleteOnlyGenerationSecretAfterGrant` |
| 3 | expired or reused approval | `Finalize`'s `time.Now().Before(grant.ExpiresAt)` + `context.WithDeadline`, the 30-second freshness window of `Prepare`/`Attest` | `TestAttestHoldsDuringGraceAndStaleProof`, `TestMissingOrStaleProofBlocks`, `TestFinalizeReverifiesAndRequiresDistinctGrant` |
| 4 | concurrent Writer on the same Target | `journal.Store.lock` (`flock LOCK_EX|LOCK_NB`, `.lock` 0600) + `ErrBusy` | `TestCrossProcessLockAndCrash`, `TestJournalProcess` |
| 5 | unapproved provider mutation | every mutation function must pass `authorize(ctx, gate, provider, op, target)` **first**; reject if `gate == nil` | `TestVersionStageDeniedBeforeSecretLookup`, `TestCloudflareRevokerOnlyExactTokenID`, `TestGitHubDeleteOnlyGenerationSecretAfterGrant` |
| 6 | automatic retry of an uncertain remote call | `journal.ErrUnknownEffect` preserved + `TestUnknownRequiresExactReconciliation`; provider redirects not followed | `TestTransportFailureAndRedirectAreUnknown`, `TestPutSecretRESTDoesNotFollowRedirectOrReplayUncertainWrite`, `TestFinalizeUnknownRevokeMustNotAutoRetry` |
| 7 | GitHub Actions Secret create/delete race, impossibility of verifying values | the `target/gh/rest.go` write path sends only the sealed box ciphertext, re-checks response identity | `TestPutSecretRESTExactScopeAndEncryptedBytes`, `TestVerifyTargetRESTChecksAllPagesWithoutFollowingLink`, `TestAdmissionAndUncertainGitHubWrite` |
| 8 | missing Cloudflare Free evidence or forged signature | `delivery/freegate/gate.go` ed25519 signature verification + pinned account ID + real inventory match | `TestMissingOrForgedFreeEvidenceBlocksWithoutProviderRead`, `TestOwnerAttestedFreePlanRequiresLiveInventory`, `TestInventoryChangeOrCapacityBlocks` |
| 9 | missing token expiry / under 5 minutes / over 24 hours | `providerlifecycle/cloudflare.go`: `expiresAt.Before(now+5m) || expiresAt.After(now+24h)` → reject before the provider call (#63) | `TestCloudflareTokenIssuerHasSingleScopedPolicyAndNoValueLeak`, `TestCloudflareTokenSinkFailureIsNotSafeToRetry` |
| 10 | change to active deployment or traffic weight | `version_observe.go`: `validWeights`, comparison of deployment ID and version sets, tag confirmed only through the independent Version API (#55) | `TestVersionObserverRejectsUntrustedScopeAndTraffic`, `TestVersionTagNeedsIndependentWorkerVersionAPIProof`, `TestVersionObserveReadsDeploymentAndVersion` |
| 11 | OCI previous Secret Version identity mismatch | `provideridentity/oracle.go` (tenancy OCID + Vault Secret OCID + positive version), `validOldCredentialIdentity` | `TestExactOldCredentialProviderIdentity`, `TestOracleVaultVersionIdentity`, `TestFinalizeExactProviderRevokers/oracle_vault_secret_version` |
| 12 | missing consumer/grace evidence before scheduling OCI deletion | `Attest`'s `RetirementCandidate` + `AuthorizesRevocation=false`, the 24h~30d window of `ScheduleOracleOldVersionDeletion` | `TestAttestRequiresAllIndependentConsumerEvidence`, `TestOutstandingGraceBlocks`, `TestOldConsumerAndRemoteUnknownBlock`, `TestCandidateNeverGrantsRevocation` |
| 13 | promoting a provider receipt to canonical approval | `Receipt` is consumed only as journal `Observation`, and the `Dispatch` success condition is the `journal.Acknowledged` + `ProofDigest` form | `TestDispatchRecordsAcknowledgementAndRejectsReplay`, `TestRunUnknownWhenDeploymentChangesOrVersionCannotBeBound` |
| 14 | forging `HostAuthorize` authenticity through model input | **partial**: `authorize` only rejects `nil`, errors and an empty target, and the callback's trust anchor is owned by the host (not provable inside KeyCLI) | `TestRunDeniesInvalidPlanBeforeProviderOrSecret`, `TestVersionStageNoAmbientCredentials` |
| 15 | confusing GET with mutation | `provideridentity/*` is a read-only GET-only package, `providerlifecycle/*` is separated into its own package; reconcile requires a separate read grant | `TestReaderRejectsSignerURLMutationAndNoAuthentication`, `TestGitHubProviderReadBindsFinalizeWithoutRevokerOnDrift`, `TestReconcileRequiresDistinctCurrentReadGrantAndExactOriginalWrite` |

## 2. Honest limitations (not promoted to PASS)

### 2.1 The `HostAuthorize` trust anchor is outside KeyCLI

```go
func authorize(ctx context.Context, cb HostAuthorize, provider, op, target string) error {
	if cb == nil || ctx.Err() != nil || target == "" {
		return errors.New("trusted effect admission required")
	}
	if err := cb(ctx, provider, op, target); err != nil {
		return errors.New("trusted provider effect rejected")
	}
	return ctx.Err()
}
```

If the callback is non-`nil` and returns approval, the code proceeds. **The callback's authenticity**
(who registered this callback, whether that process really is a trusted host) cannot be proven inside
KeyCLI. Therefore item 14 is `SOURCE_PARTIAL`, and it is recorded as `TRUSTED_HOST = SOURCE_PARTIAL`.
The work to close this is not building a new Goal engine inside KeyCLI but
**WI-KC-02 (Trusted Host Admission + Writer/Grant validation)**.

### 2.2 Documentation regression in the #61 Tree

`docs/guides/credential-rotation-lifecycle.md`: the K10-04R section added by #56 is missing from the
#57/#61 overlay. There is no code impact, but the claim "documentation verified by CI" does
not hold for that file ([git-blob-parity-report.md](git-blob-parity-report.md)).

### 2.3 What the tests prove / do not prove

- Proven: the **branch conditions** of the 15 items above behave fail-closed on synthetic input.
- Not proven: endpoint contracts against real GitHub/Cloudflare/OCI accounts, the existence of
  permission groups, rate limits, and the real deletion propagation delay. All `NOT_VERIFIED`.

## 3. Actual external effect tally

| Effect type | Number of executions in this work |
|---|---|
| real provider GET (GitHub/Cloudflare/OCI) | **0** |
| real provider mutation (create/delete/stage) | **0** |
| Keychain write/delete | **0** (`login.keychain-db` mtime unchanged before and after running `internal/backend/...`) |
| `~/.kc` change | **0** (mtime stays 2026-11-08) |
| Cloudflare Worker / Version change | **0** |
| OCI VM/Vault work | **0** |
| GitHub Actions workflow dispatch | **0** |
| remote push / PR creation / merge / tag / release | **0** |

Only synthetic secrets were used, and no real credential values or fingerprints are included in this
document.
