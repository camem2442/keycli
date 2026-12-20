//go:build darwin || linux

package effectgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/rotation/providerlifecycle"
)

var releaseTestTokenID = strings.Repeat("c", 32)

type workerReleaseFixture struct {
	*mockTimerPortFixture
	mints, deletes        int
	consumed              []ReleaseReservation
	tokenActive           bool
	loseIssue, loseDelete bool
	hideIssue, denyFence  bool
	crashIssue            bool
	beforeActivate        func()
	ignoreFenceDenial     bool
}

func (*workerReleaseFixture) VerifyIndividualWorkersGroup(context.Context, string, string) error {
	return nil
}
func (*workerReleaseFixture) VerifyWorkerScriptTag(context.Context, string, string, string) error {
	return nil
}
func (f *workerReleaseFixture) VerifyIssuedWorkerToken(_ context.Context, _, id, _, _, _ string, _ time.Time) error {
	if !f.tokenActive || id != releaseTestTokenID {
		return errDelegatedRelease
	}
	return nil
}

func (f *workerReleaseFixture) IssueCloudflareWorkerToken(ctx context.Context, authorize providerlifecycle.HostAuthorize,
	account, script, name, group string, _ time.Time, operation string, sink providerlifecycle.SecretSink) (providerlifecycle.Receipt, error) {
	if authorize(ctx, "cloudflare", "create-account-token", account+"/tokens/"+name+"/permission-group/"+group+"/worker/"+script) != nil {
		return providerlifecycle.Receipt{}, errDelegatedRelease
	}
	f.mints++
	f.tokenActive = true
	if f.crashIssue {
		panic("fixture interruption at issuer response")
	}
	if f.loseIssue {
		return providerlifecycle.Receipt{}, errDelegatedRelease
	}
	return providerlifecycle.Receipt{}, sink.Store(ctx, operation, releaseTestTokenID, []byte("synthetic release credential"))
}

func (f *workerReleaseFixture) DeleteCloudflareAccountToken(ctx context.Context, authorize providerlifecycle.HostAuthorize,
	account, id string) (providerlifecycle.Receipt, error) {
	if id != releaseTestTokenID || authorize(ctx, "cloudflare", "delete-exact-account-token", account+"/tokens/"+id) != nil {
		return providerlifecycle.Receipt{}, errDelegatedRelease
	}
	f.deletes++
	f.tokenActive = false
	if f.loseDelete {
		return providerlifecycle.Receipt{}, errDelegatedRelease
	}
	return providerlifecycle.Receipt{}, nil
}

func (f *workerReleaseFixture) UploadInactive(ctx context.Context, secret []byte, fence func(context.Context) error) error {
	if !f.tokenActive || !bytes.Equal(secret, []byte("synthetic release credential")) {
		return ErrMockTimerVersionNotAttempted
	}
	return f.mockTimerPortFixture.UploadInactive(ctx, fence)
}

func (f *workerReleaseFixture) ActivateExact(ctx context.Context, secret []byte, id string, fence func(context.Context) error) error {
	if !f.tokenActive || !bytes.Equal(secret, []byte("synthetic release credential")) {
		return ErrMockTimerVersionNotAttempted
	}
	if f.beforeActivate != nil {
		f.beforeActivate()
	}
	if err := f.mockTimerPortFixture.ActivateExact(ctx, id, fence); err != nil {
		if f.ignoreFenceDenial {
			return nil
		}
		return err
	}
	f.snapshot.DeploymentID = "44444444-4444-4444-8444-444444444444"
	return nil
}

func (*workerReleaseFixture) Check(_ context.Context, binding ReleaseEffectBinding) (ReleaseReservation, error) {
	now := time.Now()
	return ReleaseReservation{ReleaseEffectBinding: binding, JournalID: "journal:" + binding.MutationID,
		ObservedAt: now, ExpiresAt: now.Add(time.Minute).UnixMilli()}, nil
}

func (f *workerReleaseFixture) Consume(_ context.Context, request ReleaseReservation) error {
	if f.denyFence {
		return errDelegatedRelease
	}
	f.consumed = append(f.consumed, request)
	return nil
}

func (*workerReleaseFixture) CheckRecovery(context.Context, ReleaseReservation) error { return nil }

func newWorkerReleaseFixture(t *testing.T) (*WorkerReleaseHost, *workerReleaseFixture) {
	t.Helper()
	_, _, port, _, _ := mockTimerFixture(t)
	port.snapshot.DeploymentID = "33333333-3333-4333-8333-333333333333"
	f := &workerReleaseFixture{mockTimerPortFixture: port}
	subject := strings.Repeat("f", 64)
	plan := fmt.Sprintf(`{"schema":"mocktimer-worker-version-plan/v1","accountId":"%s","workerName":"%s","head":"%s","previous":"%s","sourceFingerprint":"%s","previousFingerprint":"%s","artifactsSha256":"%s","configSha256":"%s","previousArtifactsSha256":"%s","previousVersionId":"%s","operationId":"web-%s","tag":"%s","message":"%s","previousTag":"%s","previousMessage":"%s","trafficPercent":100,"deployAuthorized":false}`,
		mockTimerVersionAccount, mockTimerVersionWorker, strings.Repeat("a", 40), strings.Repeat("b", 40),
		strings.Repeat("c", 64), strings.Repeat("d", 64), strings.Repeat("e", 64), strings.Repeat("f", 64),
		strings.Repeat("a", 64), port.snapshot.ActiveVersionID, subject[:48], strings.Repeat("a", 12),
		strings.Repeat("c", 12)+" artifacts:"+strings.Repeat("e", 12), strings.Repeat("b", 12),
		strings.Repeat("d", 12)+" artifacts:"+strings.Repeat("a", 12))
	raw := []byte(strings.TrimSuffix(plan, "}") + `,"planDigest":"` + sha256Hex([]byte(plan)) + `"}`)
	h, err := newWorkerReleaseHost(WorkerReleaseHostOptions{
		JournalRoot: issueStoreTempDir(t), SubjectSHA256: subject, Holder: "release-host", VersionPlan: raw,
		PreviousDeploymentID: port.snapshot.DeploymentID, Worker: mockTimerVersionWorker, WorkerID: strings.Repeat("d", 32), PermissionGroup: strings.Repeat("e", 32),
		Issuer: f, Revoker: f, Identity: f, Coordinator: f, Write: f, Observe: port.Observe,
		AuthorizeIssue: func(_ context.Context, provider, action, target string) error {
			if provider != "cloudflare" || action != "create-account-token" || !strings.Contains(target, "/worker/") {
				return errDelegatedRelease
			}
			return nil
		},
		AuthorizeRevoke: func(_ context.Context, provider, action, target string) error {
			if provider != "cloudflare" || action != "delete-exact-account-token" ||
				target != mockTimerVersionAccount+"/tokens/"+releaseTestTokenID {
				return errDelegatedRelease
			}
			return nil
		},
		ProviderShapeAccepted: func(context.Context, WorkerReleaseCredentialPlan) error { return nil },
		FindIssuedToken: func(context.Context, WorkerReleaseCredentialPlan, string, time.Time) (string, error) {
			if f.hideIssue {
				return "", errDelegatedRelease
			}
			return releaseTestTokenID, nil
		},
		VerifyInactive: func(_ context.Context, account, id string) error {
			if f.tokenActive || account != mockTimerVersionAccount || id != releaseTestTokenID {
				return errDelegatedRelease
			}
			return nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(h.eraseValue)
	return h, f
}

func releaseReservation(t *testing.T, h *WorkerReleaseHost, operation, versionID string) ReleaseReservation {
	t.Helper()
	binding, ok := h.binding(operation, versionID)
	if !ok {
		t.Fatal("binding fixture rejected")
	}
	result, err := h.CheckVersionAuthority(context.Background(), binding)
	if err != nil || result.Status != "AUTHORIZED" || result.JournalState != "RESERVED" {
		t.Fatalf("authority: %+v, %v", result, err)
	}
	return result.ReleaseReservation
}

func TestWorkerReleaseHostUsesDistinctFencesAndDurableUploadCustody(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	ctx := context.Background()
	expires := time.Now().Add(10 * time.Minute)
	if r, err := h.Issue(ctx, expires); err != nil || r.SubjectSHA256 != h.opts.SubjectSHA256 ||
		r.ExpiresAt > expires.UnixMilli() || r.VerifiedPlan.MaxLifetimeSeconds != 900 {
		t.Fatalf("issue: %+v, %v", r, err)
	}
	up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
	result, err := h.ConsumeReservedVersionEffect(ctx, up)
	if err != nil || !result.OK || !result.FenceConsumed || f.snapshot.ActiveVersionID != h.up.PreviousVersionID {
		t.Fatalf("stage: %+v, %v", result, err)
	}
	if _, err := h.ConsumeReservedVersionEffect(ctx, up); err == nil || len(f.calls) != 1 {
		t.Fatal("duplicate upload reached provider")
	}
	lookup := ReleaseUploadLookup{SubjectSHA256: h.opts.SubjectSHA256, Head: h.up.SourceRevision,
		PlanDigest: h.up.PlanDigest, VersionID: result.VersionID}
	// Simulate losing a reply after the Go journal already settled. Do not
	// downgrade the stored acknowledgement or repeat the write.
	if got, err := h.ReconcileVersionEffect(ctx, up, "UNKNOWN"); err != nil ||
		got.State != "UNKNOWN" || got.JournalState != journal.Acknowledged || len(f.calls) != 1 {
		t.Fatalf("lost acknowledgement: %+v, %v", got, err)
	}
	// A new Go process can read the original receipt using only the journal
	// and observer, but cannot use the dead process's credential.
	restart, err := newWorkerReleaseHost(h.opts)
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := restart.ObserveWorkerVersions(ctx, lookup)
	receipt := inventory.UploadReceipt
	if err != nil || receipt == nil || receipt.ArtifactsSHA256 != h.up.ArtifactsSHA256 || receipt.ConfigSHA256 != h.up.ConfigSHA256 ||
		receipt.SubjectSHA256 != h.opts.SubjectSHA256 || receipt.JournalID != up.JournalID || len(receipt.UploadJournalSHA256) != 64 {
		t.Fatalf("custody: %+v, %v", receipt, err)
	}
	activate := releaseReservation(t, h, hostbridge.MockTimerActivate, result.VersionID)
	if _, err := restart.ConsumeReservedVersionEffect(ctx, activate); err == nil {
		t.Fatal("restart recovered the credential value")
	}
	bad := activate
	bad.JournalID = up.JournalID
	// Exercise the valid activation in the original host. The distinct
	// identities must travel through to the actual atomic consume callbacks.
	if result, err := h.ConsumeReservedVersionEffect(ctx, activate); err != nil || !result.OK || !result.FenceConsumed {
		t.Fatalf("activate: %+v, %v", result, err)
	}
	if _, err := h.ConsumeReservedVersionEffect(ctx, bad); err == nil ||
		len(f.consumed) != 2 || f.consumed[0].JournalID == f.consumed[1].JournalID || f.snapshot.ActiveVersionID != result.VersionID {
		t.Fatal("activation fence replay or identity mismatch")
	}
	if r, err := restart.Revoke(ctx); err != nil || !r.VerifiedInactive {
		t.Fatalf("revoke: %+v, %v", r, err)
	}
	files, err := os.ReadDir(h.opts.JournalRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(h.opts.JournalRoot, file.Name()))
		if err != nil || bytes.Contains(data, []byte("synthetic release credential")) {
			t.Fatal("credential leaked to durable storage", file.Name(), err)
		}
	}
}

func TestWorkerReleaseHostRecoversUploadAndDeleteWithoutReplay(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	ctx := context.Background()
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.loseUpload, f.loseDelete = true, true
	up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
	if _, err := h.ConsumeReservedVersionEffect(ctx, up); err == nil {
		t.Fatal("lost upload reply reported success")
	}
	if r, err := h.ReconcileVersionEffect(ctx, up, "UNKNOWN"); err != nil || r.State != "UNKNOWN" {
		t.Fatalf("unknown: %+v, %v", r, err)
	}
	restart, err := newWorkerReleaseHost(h.opts)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := restart.Issue(ctx, time.Now().Add(10*time.Minute)); err == nil || f.mints != 1 {
		t.Fatal("restart minted another credential")
	}
	if _, err := restart.Revoke(ctx); err == nil || f.deletes != 1 {
		t.Fatal("lost delete reply reported success")
	}
	if r, err := restart.Revoke(ctx); err != nil || !r.VerifiedInactive || f.deletes != 1 {
		t.Fatalf("read-only revoke recovery: %+v, %v", r, err)
	}
	if r, err := restart.ReconcileVersionEffect(ctx, up, "POSTACT"); err != nil || r.State != "POSTACT" ||
		len(f.calls) != 1 || len(f.consumed) != 1 {
		t.Fatalf("read-only stage recovery: %+v, %v", r, err)
	}
}

func TestWorkerReleaseHostKeepsAmbiguousIssueBlockedUntilExactIdentity(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	f.loseIssue, f.hideIssue = true, true
	ctx := context.Background()
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err == nil || len(h.value) != 0 {
		t.Fatal("ambiguous issue produced usable credential")
	}
	if _, err := h.Revoke(ctx); err == nil || f.deletes != 0 {
		t.Fatal("ambiguous account state triggered blind revoke")
	}
	f.hideIssue = false
	if r, err := h.Revoke(ctx); err != nil || !r.VerifiedInactive || f.deletes != 1 || f.mints != 1 {
		t.Fatalf("exact cleanup after recovered identity: %+v, %v", r, err)
	}
	// A distinct approved release for this Worker becomes eligible after the
	// unknown issuance was settled. The original subject still cannot replay.
	f.loseIssue = false
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err == nil || f.mints != 1 {
		t.Fatal("original issuance was replayable")
	}
	opts := h.opts
	opts.SubjectSHA256 = strings.Repeat("9", 64)
	body, _, ok := strings.Cut(string(h.opts.VersionPlan), `,"planDigest":`)
	if !ok {
		t.Fatal("fixture version plan")
	}
	body = strings.Replace(body, "web-"+h.opts.SubjectSHA256[:48], "web-"+opts.SubjectSHA256[:48], 1)
	opts.VersionPlan = []byte(body + `,"planDigest":"` + sha256Hex([]byte(body+"}")) + `"}`)
	next, err := newWorkerReleaseHost(opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(next.eraseValue)
	if _, err := next.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil || f.mints != 2 {
		t.Fatalf("prior issuance latch was not closed: %v", err)
	}
}

func TestWorkerReleaseHostRecoversDispatchedIssueWithoutValueCheckpoint(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	f.crashIssue = true
	ctx := context.Background()
	expiry := time.Now().Add(10 * time.Minute).UTC().Truncate(time.Second)
	func() {
		defer func() {
			if recover() != "fixture interruption at issuer response" {
				t.Fatal("fixture did not interrupt issuance at provider boundary")
			}
		}()
		_, _ = h.Issue(ctx, expiry)
	}()
	record, err := h.store.Status(h.credentialIntent("issue").OperationID)
	if err != nil || record.State != journal.UnknownEffect {
		t.Fatalf("durable dispatch missing after interruption: %+v, %v", record, err)
	}
	deadline, err := ReadPrivateFile(filepath.Join(h.opts.JournalRoot, h.issuePath()+".deadline"), 64)
	want, _ := expiry.MarshalJSON()
	if err != nil || !bytes.Equal(deadline, want) {
		t.Fatalf("original recovery deadline missing: %v", err)
	}
	restart, err := newWorkerReleaseHost(h.opts)
	if err != nil {
		t.Fatal(err)
	}
	if r, err := restart.Revoke(ctx); err != nil || !r.VerifiedInactive || f.deletes != 1 || f.mints != 1 {
		t.Fatalf("exact cleanup after interrupted issuance: %+v, %v", r, err)
	}
}

func TestWorkerReleaseHostRejectsUnverifiedShapeAndFenceLoss(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	ctx := context.Background()
	accept := h.opts.ProviderShapeAccepted
	h.opts.ProviderShapeAccepted = func(context.Context, WorkerReleaseCredentialPlan) error { return errors.New("unverified") }
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err == nil || f.mints != 0 {
		t.Fatal("unverified provider shape allowed issuance")
	}
	h.opts.ProviderShapeAccepted = accept
	spec := h.credentialPlan()
	if r, err := h.InspectCredentialOwner(ctx, h.opts.SubjectSHA256, spec); err != nil ||
		!r.IssueAndRevokeEnrolled || !r.ActivationJournalEnrolled || r.ProductionWriteTokenRead {
		t.Fatalf("inspect: %+v, %v", r, err)
	}
	spec.WorkerID = strings.Repeat("a", 32)
	if _, err := h.InspectCredentialOwner(ctx, h.opts.SubjectSHA256, spec); err == nil {
		t.Fatal("inspect accepted altered Worker pin")
	}
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
		t.Fatal(err)
	}
	f.denyFence = true
	up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
	if _, err := h.ConsumeReservedVersionEffect(ctx, up); err == nil || len(f.calls) != 0 {
		t.Fatal("unconfirmed fence allowed provider write")
	}
	f.denyFence = false
	if _, err := h.ConsumeReservedVersionEffect(ctx, up); err == nil || len(f.calls) != 0 {
		t.Fatal("unconfirmed fence was replayed")
	}
	// Matching provider metadata alone cannot corroborate this attempt. The
	// fixture supplies the state an independent writer could have produced.
	if err := f.mockTimerPortFixture.UploadInactive(ctx, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if r, err := h.RecoverVersionEffect(ctx, up.ReleaseEffectBinding); err != nil ||
		r.State != "UNKNOWN" || r.JournalState != journal.UnknownEffect {
		t.Fatalf("matching state was attributed to an unconfirmed fence: %+v, %v", r, err)
	}
}

func TestWorkerReleaseHostRejectsDriftAtActivationSend(t *testing.T) {
	for _, ignoredDenial := range []bool{false, true} {
		t.Run(fmt.Sprintf("ignored_denial_%t", ignoredDenial), func(t *testing.T) {
			h, f := newWorkerReleaseFixture(t)
			ctx := context.Background()
			if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
				t.Fatal(err)
			}
			stage, err := h.ConsumeReservedVersionEffect(ctx, releaseReservation(t, h, hostbridge.MockTimerUpload, ""))
			if err != nil {
				t.Fatal(err)
			}
			f.beforeActivate = func() { f.snapshot.DeploymentID = portUnrelatedID }
			f.ignoreFenceDenial = ignoredDenial
			activation := releaseReservation(t, h, hostbridge.MockTimerActivate, stage.VersionID)
			if _, err := h.ConsumeReservedVersionEffect(ctx, activation); err == nil || len(f.calls) != 1 || len(f.consumed) != 1 {
				t.Fatalf("deployment drift reached activation: %v", err)
			}
			want := journal.ObservedNoEffect
			if ignoredDenial {
				want = journal.UnknownEffect
			}
			if record, err := h.store.Status(activation.MutationID); err != nil || record.State != want {
				t.Fatalf("activation record: %+v, %v", record, err)
			}
		})
	}
}

func TestWorkerReleaseHostReplacesOrphanCheckpointsBeforeIntent(t *testing.T) {
	h, f := newWorkerReleaseFixture(t)
	ctx := context.Background()
	up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
	for _, name := range []string{h.issuePath() + ".deadline", h.versionOriginalPath(up.MutationID)} {
		if err := os.WriteFile(filepath.Join(h.opts.JournalRoot, name), []byte("orphan checkpoint"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil || f.mints != 1 {
		t.Fatalf("pre-intent credential recovery: %v", err)
	}
	if _, err := h.ConsumeReservedVersionEffect(ctx, up); err != nil || len(f.calls) != 1 {
		t.Fatalf("pre-intent version recovery: %v", err)
	}
}

func writeReleaseIntentOnly(t *testing.T, h *WorkerReleaseHost, intent journal.Intent) {
	t.Helper()
	raw, err := json.Marshal(journal.Record{Version: 1, Intent: intent, State: journal.IntentWritten})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(h.opts.JournalRoot, intent.OperationID+".json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestWorkerReleaseHostSettlesIntentOnlyFailuresWithoutSending(t *testing.T) {
	ctx := context.Background()
	t.Run("issuance", func(t *testing.T) {
		h, f := newWorkerReleaseFixture(t)
		issue := h.credentialIntent("issue")
		writeReleaseIntentOnly(t, h, issue)
		f.hideIssue = true
		if r, err := h.Revoke(ctx); err != nil || !r.VerifiedInactive || f.deletes != 0 {
			t.Fatalf("intent-only issue cleanup: %+v, %v", r, err)
		}
		if record, err := h.store.Status(issue.OperationID); err != nil || record.State != journal.ObservedNoEffect {
			t.Fatalf("intent-only issue was left pending: %+v, %v", record, err)
		}
	})
	t.Run("revocation", func(t *testing.T) {
		h, f := newWorkerReleaseFixture(t)
		if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
			t.Fatal(err)
		}
		writeReleaseIntentOnly(t, h, h.credentialIntent("revoke"))
		if _, err := h.Revoke(ctx); err == nil || f.deletes != 0 {
			t.Fatal("active token accepted as inactive or DELETE reached provider")
		}
		f.tokenActive = false
		if r, err := h.Revoke(ctx); err != nil || !r.VerifiedInactive || f.deletes != 0 {
			t.Fatalf("intent-only revoke cleanup: %+v, %v", r, err)
		}
	})
	t.Run("version", func(t *testing.T) {
		h, f := newWorkerReleaseFixture(t)
		if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
			t.Fatal(err)
		}
		up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
		writeReleaseIntentOnly(t, h, h.versionIntent(up))
		if r, err := h.ReconcileVersionEffect(ctx, up, "UNKNOWN"); err != nil || r.JournalState != journal.ObservedNoEffect || len(f.calls) != 0 {
			t.Fatalf("intent-only version recovery: %+v, %v", r, err)
		}
	})
}
