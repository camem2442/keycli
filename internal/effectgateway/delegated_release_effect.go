package effectgateway

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
)

type ReleaseVersionAuthority struct {
	ReleaseReservation
	Status               string `json:"status"`
	Effect               string `json:"effect"`
	AuthorizesExecution  bool   `json:"authorizes_execution"`
	Current              bool   `json:"current"`
	ResourceFenceCurrent bool   `json:"resourceFenceCurrent"`
	JournalDurable       bool   `json:"journalDurable"`
	JournalState         string `json:"journalState"`
}

type ReleaseVersionResult struct {
	OK            bool   `json:"ok"`
	FenceConsumed bool   `json:"fenceConsumed"`
	SubjectSHA256 string `json:"subjectSha256"`
	MutationID    string `json:"mutationId"`
	JournalID     string `json:"journalId"`
	VersionID     string `json:"versionId"`
}

type ReleaseUploadCustody struct {
	VersionID           string `json:"versionId"`
	ArtifactsSHA256     string `json:"artifactsSha256"`
	ConfigSHA256        string `json:"configSha256"`
	SourceRevision      string `json:"sourceRevision"`
	SourceFingerprint   string `json:"sourceFingerprint"`
	WorkerName          string `json:"workerName"`
	AccountID           string `json:"accountId"`
	SubjectSHA256       string `json:"subjectSha256"`
	PlanDigest          string `json:"planDigest"`
	MutationID          string `json:"mutationId"`
	JournalID           string `json:"journalId"`
	UploadJournalSHA256 string `json:"uploadJournalSha256"`
}

type ReleaseReconciliation struct {
	SubjectSHA256 string        `json:"subjectSha256"`
	MutationID    string        `json:"mutationId"`
	JournalID     string        `json:"journalId"`
	State         string        `json:"state"`
	Durable       bool          `json:"durable"`
	JournalState  journal.State `json:"journalState"`
}

func (h *WorkerReleaseHost) binding(operation, versionID string) (ReleaseEffectBinding, bool) {
	p := h.up
	switch operation {
	case hostbridge.MockTimerUpload:
		if versionID != "" {
			return ReleaseEffectBinding{}, false
		}
	case hostbridge.MockTimerActivate:
		p = h.activation
		if versionID != "" && (!mockTimerVersionUUID.MatchString(versionID) || versionID == p.PreviousVersionID) {
			return ReleaseEffectBinding{}, false
		}
	default:
		return ReleaseEffectBinding{}, false
	}
	return ReleaseEffectBinding{SubjectSHA256: h.opts.SubjectSHA256, Head: p.SourceRevision, Holder: h.opts.Holder,
		Operation: operation, PlanDigest: p.PlanDigest, MutationID: p.MutationID, ResourceDigest: p.ResourceDigest,
		TargetDigest: p.TargetDigest, VersionID: versionID}, true
}

func (h *WorkerReleaseHost) validReservation(got ReleaseReservation) bool {
	want, ok := h.binding(got.Operation, got.VersionID)
	return ok && want == got.ReleaseEffectBinding && releaseJournalID.MatchString(got.JournalID)
}

func currentReservation(got ReleaseReservation) bool {
	now := time.Now()
	return !got.ObservedAt.IsZero() && !got.ObservedAt.After(now) &&
		now.Sub(got.ObservedAt) <= time.Minute && time.UnixMilli(got.ExpiresAt).After(now)
}

func (h *WorkerReleaseHost) CheckVersionAuthority(ctx context.Context, binding ReleaseEffectBinding) (ReleaseVersionAuthority, error) {
	want, ok := h.binding(binding.Operation, binding.VersionID)
	if ctx == nil || ctx.Err() != nil || !ok || want != binding {
		return ReleaseVersionAuthority{}, errDelegatedRelease
	}
	got, err := h.opts.Coordinator.Check(ctx, want)
	if err != nil || !h.validReservation(got) || !currentReservation(got) || got.ReleaseEffectBinding != want {
		return ReleaseVersionAuthority{}, errDelegatedRelease
	}
	return ReleaseVersionAuthority{ReleaseReservation: got, Status: "AUTHORIZED", Effect: "production_effect",
		AuthorizesExecution: true, Current: true, ResourceFenceCurrent: true, JournalDurable: true, JournalState: "RESERVED"}, nil
}

// Both version operations share the same durable journal conflict domain.
// The reservation digest binds the distinct coordinator identity to each
// journal record without giving the external caller a journal target choice.
func (h *WorkerReleaseHost) versionIntent(reservation ReleaseReservation) journal.Intent {
	binding, _ := json.Marshal(reservation.ReleaseEffectBinding)
	reservationDigest := sha256Hex(append(binding, []byte("\x00"+reservation.JournalID)...))
	return journal.Intent{OperationID: reservation.MutationID, TargetDigest: h.up.ResourceDigest,
		PlanDigest: h.up.PlanDigest, GrantDigest: reservationDigest}
}

type scopedReleaseVersionPort struct {
	host       *WorkerReleaseHost
	activating bool
	before     MockTimerVersionSnapshot
	after      MockTimerVersionSnapshot
}

func (p *scopedReleaseVersionPort) Observe(ctx context.Context) (MockTimerVersionSnapshot, error) {
	got, err := p.host.opts.Observe(ctx)
	// Before either write, and after an inactive upload, the exact serving
	// deployment must be unchanged. A different deployment of A is drift too.
	expectChanged := p.activating && p.before.ActiveVersionID != ""
	if err != nil || !mockTimerVersionUUID.MatchString(got.DeploymentID) ||
		(got.DeploymentID != p.host.opts.PreviousDeploymentID) != expectChanged {
		return MockTimerVersionSnapshot{}, errDelegatedRelease
	}
	got.Versions = append([]MockTimerVersionMetadata(nil), got.Versions...)
	if p.before.ActiveVersionID == "" {
		p.before = got
	} else {
		p.after = got
	}
	return got, nil
}

func (p *scopedReleaseVersionPort) UploadInactive(ctx context.Context, guard func(context.Context) error) error {
	return p.write(ctx, guard, p.host.opts.Write.UploadInactive)
}

func (p *scopedReleaseVersionPort) ActivateExact(ctx context.Context, id string, guard func(context.Context) error) error {
	return p.write(ctx, guard, func(ctx context.Context, value []byte, fence func(context.Context) error) error {
		return p.host.opts.Write.ActivateExact(ctx, value, id, fence)
	})
}

func (p *scopedReleaseVersionPort) write(ctx context.Context, guard func(context.Context) error,
	run func(context.Context, []byte, func(context.Context) error) error) error {
	value := append([]byte(nil), p.host.value...)
	defer clear(value)
	// The trusted adapter's synchronous callback must invoke the guard once.
	// A broken adapter reporting success without a guard is an unknown effect.
	var called bool
	var denied error
	err := run(ctx, value, func(beforeSend context.Context) error {
		if called || beforeSend == nil || ctx.Err() != nil || beforeSend.Err() != nil {
			denied = journal.ErrUnknownEffect
			return denied
		}
		called = true
		denied = guard(beforeSend)
		return denied
	})
	if denied != nil {
		return denied
	}
	if err != nil {
		if called && errors.Is(err, ErrMockTimerVersionNotAttempted) {
			return journal.ErrUnknownEffect
		}
		return err
	}
	if !called {
		return journal.ErrUnknownEffect
	}
	return nil
}

type releaseVersionOriginal struct {
	Reservation ReleaseReservation
	Baseline    MockTimerVersionSnapshot
}

func (h *WorkerReleaseHost) versionOriginalPath(operationID string) string {
	return operationID + ".version-original"
}

func (h *WorkerReleaseHost) versionOriginal(operationID string) (releaseVersionOriginal, error) {
	var original releaseVersionOriginal
	if operationID != h.up.MutationID && operationID != h.activation.MutationID {
		return original, errDelegatedRelease
	}
	raw, err := ReadPrivateFile(filepath.Join(h.opts.JournalRoot, h.versionOriginalPath(operationID)), 128<<10)
	if err != nil || json.Unmarshal(raw, &original) != nil ||
		original.Reservation.MutationID != operationID || !h.validReservation(original.Reservation) ||
		original.Baseline.DeploymentID != h.opts.PreviousDeploymentID || !previousMatches(original.Baseline, h.up) {
		return releaseVersionOriginal{}, errDelegatedRelease
	}
	return original, nil
}

func (h *WorkerReleaseHost) ConsumeReservedVersionEffect(ctx context.Context, reservation ReleaseReservation) (ReleaseVersionResult, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx == nil || ctx.Err() != nil || !h.validReservation(reservation) || !currentReservation(reservation) ||
		len(h.value) == 0 || !h.expiry.After(time.Now()) ||
		(reservation.Operation == hostbridge.MockTimerActivate && reservation.VersionID == "") {
		return ReleaseVersionResult{}, errDelegatedRelease
	}

	ctx, cancel := context.WithDeadline(ctx, h.expiry)
	defer cancel()
	intent := h.versionIntent(reservation)
	port := &scopedReleaseVersionPort{host: h, activating: reservation.Operation == hostbridge.MockTimerActivate}
	resultID := reservation.VersionID
	var baseline MockTimerVersionSnapshot
	_, err := h.store.DispatchChecked(intent, func() error {
		// Before the dispatch marker, persist the recovery identity while the
		// same journal lock excludes another writer. Recheck it before send.
		observed, err := h.opts.Observe(ctx)
		if err != nil || observed.DeploymentID != h.opts.PreviousDeploymentID || !previousMatches(observed, h.up) ||
			(reservation.Operation == hostbridge.MockTimerUpload && len(observed.Versions) >= 99) {
			return errDelegatedRelease
		}
		baseline = observed
		baseline.Versions = append([]MockTimerVersionMetadata(nil), observed.Versions...)
		raw, err := json.Marshal(releaseVersionOriginal{Reservation: reservation, Baseline: baseline})
		if err != nil || len(raw) > 128<<10 {
			return errDelegatedRelease
		}
		return writeDelegatedReleaseMetadata(h.opts.JournalRoot, h.versionOriginalPath(intent.OperationID), raw)
	}, func() (journal.Observation, error) {
		noEffect := func(reason string) (journal.Observation, error) {
			return releaseProof(journal.ObservedNoEffect, intent.OperationID, reason), nil
		}
		if _, err := h.store.Status(h.credentialIntent("revoke").OperationID); !errors.Is(err, journal.ErrNotFound) {
			return noEffect("credential-cleanup-started")
		}
		stagedGrant := intent.GrantDigest
		action := hostbridge.ActionStage
		if reservation.Operation == hostbridge.MockTimerActivate {
			action = hostbridge.ActionIssue
			upload, err := h.versionOriginal(h.up.MutationID)
			if err != nil || upload.Reservation.JournalID == reservation.JournalID {
				return noEffect("independent-upload-journal-required")
			}
			stagedGrant = h.versionIntent(upload.Reservation).GrantDigest
		}
		executor := MockTimerVersionExecutor{upload: h.up, activation: h.activation,
			uploadGrant: stagedGrant, activationGrant: intent.GrantDigest, port: port}
		request := Request{Provider: "cloudflare", Operation: reservation.Operation, Action: action,
			MutationID: intent.OperationID, PlanDigest: intent.PlanDigest, TargetDigest: reservation.TargetDigest, GrantDigest: intent.GrantDigest}
		guard := func(ctx context.Context) error {
			if ctx.Err() != nil || !h.expiry.After(time.Now()) || !currentReservation(reservation) {
				return fenceRejection("DELEGATED_RELEASE_EXPIRED")
			}
			if reservation.Operation == hostbridge.MockTimerActivate {
				v, ok := findVersion(port.before, reservation.VersionID)
				if !ok || !candidateMatches(v, h.up) {
					return fenceRejection("DELEGATED_RELEASE_STAGE_IDENTITY")
				}
			}
			if err := h.verifyCurrentCredential(ctx); err != nil {
				return fenceRejection("DELEGATED_RELEASE_CREDENTIAL_DRIFT")
			}
			if !reflect.DeepEqual(port.before, baseline) || !currentReservation(reservation) {
				return fenceRejection("DELEGATED_RELEASE_BASELINE_DRIFT")
			}
			if err := h.opts.Coordinator.Consume(ctx, reservation); err != nil {
				// The Coordinator may have consumed a fence despite losing the
				// reply. Latch the operation and never issue a provider request.
				return journal.ErrUnknownEffect
			}
			if ctx.Err() != nil || !h.expiry.After(time.Now()) || !currentReservation(reservation) {
				return fenceRejection("DELEGATED_RELEASE_EXPIRED")
			}
			return nil
		}
		observed, _, err := executor.executeWithJournalTarget(ctx, request, h.store, guard, h.up.ResourceDigest, true)
		var rejection fenceRejection
		if errors.As(err, &rejection) {
			return noEffect(string(rejection))
		}
		if err != nil {
			return journal.Observation{}, journal.ErrUnknownEffect
		}
		if reservation.Operation == hostbridge.MockTimerUpload {
			for _, v := range port.after.Versions {
				if candidateMatches(v, h.up) && stageProof(h.up, v) == observed.ProofDigest {
					resultID = v.ID
				}
			}
			if resultID == "" {
				return journal.Observation{}, journal.ErrUnknownEffect
			}
		}
		return observed, nil
	})
	if err != nil || resultID == "" {
		return ReleaseVersionResult{}, errDelegatedRelease
	}
	record, err := h.store.Status(intent.OperationID)
	if err != nil || record.State != journal.Acknowledged {
		return ReleaseVersionResult{}, errDelegatedRelease
	}
	return ReleaseVersionResult{OK: true, FenceConsumed: true, SubjectSHA256: h.opts.SubjectSHA256,
		JournalID: reservation.JournalID, MutationID: reservation.MutationID, VersionID: resultID}, nil
}

func (h *WorkerReleaseHost) corroborateReleaseVersion(ctx context.Context, original releaseVersionOriginal) (journal.Observation, error) {
	after, err := h.opts.Observe(ctx)
	if err != nil || !versionSnapshotValid(after, h.up) || !mockTimerVersionUUID.MatchString(after.DeploymentID) ||
		(after.DeploymentID != h.opts.PreviousDeploymentID) != (original.Reservation.Operation == hostbridge.MockTimerActivate) {
		return journal.Observation{}, journal.ErrUnknownEffect
	}
	if original.Reservation.Operation == hostbridge.MockTimerUpload {
		if v, ok := observedMockTimerStage(original.Baseline, after, h.up); ok {
			return journal.Observation{State: journal.ObservedApplied, ProofDigest: stageProof(h.up, v)}, nil
		}
		return journal.Observation{}, journal.ErrUnknownEffect
	}
	stage, err := h.store.Status(h.up.MutationID)
	v, ok := findVersion(after, original.Reservation.VersionID)
	if err != nil || (stage.State != journal.Acknowledged && stage.State != journal.ObservedApplied) ||
		stage.TargetDigest != h.up.ResourceDigest || stage.PlanDigest != h.up.PlanDigest || !ok ||
		!candidateMatches(v, h.up) || after.ActiveVersionID != v.ID || stage.ProofDigest != stageProof(h.up, v) {
		return journal.Observation{}, journal.ErrUnknownEffect
	}
	return releaseProof(journal.ObservedApplied, "mocktimer-active-version/v1", h.up.PlanDigest, stage.ProofDigest), nil
}

func (h *WorkerReleaseHost) ReconcileVersionEffect(ctx context.Context, reservation ReleaseReservation, outcome string) (ReleaseReconciliation, error) {
	if ctx == nil || ctx.Err() != nil || !h.validReservation(reservation) ||
		(outcome != "UNKNOWN" && outcome != "POSTACT") || h.opts.Coordinator.CheckRecovery(ctx, reservation) != nil {
		return ReleaseReconciliation{}, errDelegatedRelease
	}
	intent := h.versionIntent(reservation)
	record, err := h.store.Reconcile(intent, func(record journal.Record) (journal.Observation, error) {
		if outcome == "UNKNOWN" {
			return journal.Observation{}, journal.ErrUnknownEffect
		}
		original, err := h.versionOriginal(intent.OperationID)
		if err != nil || h.versionIntent(original.Reservation) != intent {
			return journal.Observation{}, journal.ErrUnknownEffect
		}
		return h.corroborateReleaseVersion(ctx, original)
	})
	// UNKNOWN describes the caller's lost response. Preserve and expose the
	// exact journal state if Go had already settled before the reply was lost.
	durableUnknown := outcome == "UNKNOWN" && ((errors.Is(err, journal.ErrUnknownEffect) &&
		(record.State == journal.UnknownEffect || record.State == journal.IntentWritten)) ||
		(err == nil && (record.State == journal.Acknowledged || record.State == journal.ObservedApplied ||
			record.State == journal.ObservedNoEffect)))
	applied := outcome == "POSTACT" && err == nil && (record.State == journal.Acknowledged || record.State == journal.ObservedApplied)
	if !durableUnknown && !applied {
		return ReleaseReconciliation{}, errDelegatedRelease
	}
	return ReleaseReconciliation{SubjectSHA256: h.opts.SubjectSHA256, MutationID: reservation.MutationID,
		JournalID: reservation.JournalID, State: outcome, Durable: true, JournalState: record.State}, nil
}

type ReleaseUploadLookup struct {
	SubjectSHA256 string `json:"subjectSha256"`
	Head          string `json:"head"`
	PlanDigest    string `json:"planDigest"`
	VersionID     string `json:"versionId"`
}

// ReadUploadReceipt joins authenticated original plan fields with a protected
// upload journal and independently byte-verified exact provider version.
func (h *WorkerReleaseHost) ReadUploadReceipt(ctx context.Context, lookup ReleaseUploadLookup) (ReleaseUploadCustody, error) {
	if ctx == nil || ctx.Err() != nil || lookup.SubjectSHA256 != h.opts.SubjectSHA256 ||
		lookup.Head != h.up.SourceRevision || lookup.PlanDigest != h.up.PlanDigest ||
		!mockTimerVersionUUID.MatchString(lookup.VersionID) {
		return ReleaseUploadCustody{}, errDelegatedRelease
	}
	got, err := h.opts.Observe(ctx)
	if err != nil || !versionSnapshotValid(got, h.up) || !mockTimerVersionUUID.MatchString(got.DeploymentID) ||
		!(got.DeploymentID == h.opts.PreviousDeploymentID && previousMatches(got, h.up) ||
			got.DeploymentID != h.opts.PreviousDeploymentID && got.ActiveVersionID == lookup.VersionID) {
		return ReleaseUploadCustody{}, errDelegatedRelease
	}
	return h.uploadCustody(ctx, lookup.VersionID, got)
}

func (h *WorkerReleaseHost) uploadCustody(ctx context.Context, versionID string, got MockTimerVersionSnapshot) (ReleaseUploadCustody, error) {
	p := h.up
	original, err := h.versionOriginal(p.MutationID)
	if err != nil || h.opts.Coordinator.CheckRecovery(ctx, original.Reservation) != nil {
		return ReleaseUploadCustody{}, errDelegatedRelease
	}
	record, err := h.store.Status(p.MutationID)
	if err != nil || (record.State != journal.Acknowledged && record.State != journal.ObservedApplied) ||
		record.Intent != h.versionIntent(original.Reservation) {
		return ReleaseUploadCustody{}, errDelegatedRelease
	}
	v, ok := findVersion(got, versionID)
	if !ok || !candidateMatches(v, p) || record.ProofDigest != stageProof(p, v) {
		return ReleaseUploadCustody{}, errDelegatedRelease
	}
	raw, _ := json.Marshal(record)
	return ReleaseUploadCustody{VersionID: v.ID, ArtifactsSHA256: p.ArtifactsSHA256, ConfigSHA256: p.ConfigSHA256,
		SourceRevision: p.SourceRevision, SourceFingerprint: p.SourceFingerprint, WorkerName: p.Target.WorkerName,
		AccountID: p.Target.AccountID, SubjectSHA256: h.opts.SubjectSHA256, PlanDigest: p.PlanDigest,
		MutationID: p.MutationID, JournalID: original.Reservation.JournalID, UploadJournalSHA256: sha256Hex(raw)}, nil
}

// RecoverVersionEffect only reopens the recorded reservation. A restarted
// owner can corroborate an applied effect without a credential or resend.
func (h *WorkerReleaseHost) RecoverVersionEffect(ctx context.Context, binding ReleaseEffectBinding) (ReleaseReconciliation, error) {
	original, err := h.versionOriginal(binding.MutationID)
	if err != nil {
		return ReleaseReconciliation{}, errDelegatedRelease
	}
	stored := original.Reservation
	expected := stored.ReleaseEffectBinding
	// The caller may have lost the response containing the original version ID.
	if binding.VersionID == "" {
		binding.VersionID = expected.VersionID
	}
	if binding != expected {
		return ReleaseReconciliation{}, errDelegatedRelease
	}
	result, err := h.ReconcileVersionEffect(ctx, stored, "POSTACT")
	if err != nil {
		return h.ReconcileVersionEffect(ctx, stored, "UNKNOWN")
	}
	return result, nil
}
