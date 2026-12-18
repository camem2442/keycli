package effectgateway

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
)

type mockTimerPortFixture struct {
	snapshot        MockTimerVersionSnapshot
	calls           []string
	guardCalls      int
	denyGuardBefore string
	refuseBefore    string
	loseUpload      bool
}

func (f *mockTimerPortFixture) Observe(context.Context) (MockTimerVersionSnapshot, error) {
	out := f.snapshot
	out.Versions = append([]MockTimerVersionMetadata(nil), out.Versions...)
	return out, nil
}
func (f *mockTimerPortFixture) UploadInactive(ctx context.Context, guard func(context.Context) error) error {
	if f.refuseBefore == "upload" {
		return ErrMockTimerVersionNotAttempted
	}
	if f.denyGuardBefore == "upload" {
		return fenceRejection("FIXTURE_FENCE_DENIED")
	}
	if err := guard(ctx); err != nil {
		return err
	}
	f.guardCalls++
	f.calls = append(f.calls, "upload")
	f.snapshot.Versions = append(f.snapshot.Versions, MockTimerVersionMetadata{
		ID: "22222222-2222-4222-8222-222222222222", Tag: strings.Repeat("a", 12),
		Message:         strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
		ArtifactsSHA256: strings.Repeat("e", 64), ConfigSHA256: strings.Repeat("f", 64)})
	if f.loseUpload {
		return errors.New("fixture lost response")
	}
	return nil
}
func (f *mockTimerPortFixture) ActivateExact(ctx context.Context, id string, guard func(context.Context) error) error {
	if f.refuseBefore == "activate" {
		return ErrMockTimerVersionNotAttempted
	}
	if f.denyGuardBefore == "activate" {
		return fenceRejection("FIXTURE_FENCE_DENIED")
	}
	if err := guard(ctx); err != nil {
		return err
	}
	f.guardCalls++
	f.calls = append(f.calls, "activate")
	f.snapshot.ActiveVersionID = id
	return nil
}
func mockTimerFixture(t *testing.T) (*harness, *MockTimerVersionExecutor, *mockTimerPortFixture, Request, Request) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"schema": "mocktimer-worker-version-plan/v1", "accountId": "a3f7ae5cc3a22033fa53964e935c413a",
		"workerName": "mocktimer-members-production", "head": strings.Repeat("a", 40), "previous": strings.Repeat("b", 40),
		"sourceFingerprint": strings.Repeat("c", 64), "previousFingerprint": strings.Repeat("d", 64),
		"artifactsSha256": strings.Repeat("e", 64), "configSha256": strings.Repeat("f", 64),
		"previousArtifactsSha256": strings.Repeat("a", 64), "previousVersionId": "11111111-1111-4111-8111-111111111111",
		"operationId": "mt-fixture", "tag": strings.Repeat("a", 12), "message": strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
		"previousTag": strings.Repeat("b", 12), "previousMessage": strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
		"trafficPercent": 100, "deployAuthorized": false,
		"planDigest": "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539",
	})
	if err != nil {
		t.Fatal(err)
	}
	f := &mockTimerPortFixture{snapshot: MockTimerVersionSnapshot{AccountID: mockTimerVersionAccount, WorkerName: mockTimerVersionWorker, ActiveVersionID: "11111111-1111-4111-8111-111111111111", TrafficPercent: 100,
		Versions: []MockTimerVersionMetadata{{ID: "11111111-1111-4111-8111-111111111111", Tag: strings.Repeat("b", 12),
			Message: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12), ArtifactsSHA256: strings.Repeat("a", 64), ConfigSHA256: strings.Repeat("f", 64)}}}}
	e, err := NewMockTimerVersionExecutor(raw, testGrant, strings.Repeat("4", 64), f)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.gw.Provider = nil
	h.gw.MockTimerVersions = e
	makeReq := func(op string, b hostbridge.MockTimerBindingReview, grant string) Request {
		q := testRequest()
		if op == hostbridge.MockTimerUpload {
			q.Action = hostbridge.ActionStage
		} else {
			q.Action = hostbridge.ActionIssue
		}
		q.Operation = op
		q.MutationID = b.MutationID
		q.TargetDigest = b.TargetDigest
		q.PlanDigest = b.PlanDigest
		q.GrantDigest = grant
		return q
	}
	return h, e, f, makeReq(hostbridge.MockTimerUpload, e.upload, e.uploadGrant), makeReq(hostbridge.MockTimerActivate, e.activation, e.activationGrant)
}
func TestMockTimerVersionExecutorUsesRealGatewayJournal(t *testing.T) {
	h, e, f, upload, activate := mockTimerFixture(t)
	submit := func(q Request) Receipt {
		r, err := h.gw.Submit(context.Background(), Sign(q, []byte(testKey)))
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if r := submit(upload); r.Status != StatusApplied || r.ProviderCalls != 1 {
		t.Fatalf("upload: %+v", r)
	}
	if f.snapshot.ActiveVersionID != e.upload.PreviousVersionID {
		t.Fatal("upload changed traffic")
	}
	if r := submit(upload); r.Status != StatusDuplicate || r.ProviderCalls != 0 {
		t.Fatalf("duplicate: %+v", r)
	}
	// Reconstruct the typed executor; only durable journal and independent
	// observed metadata are needed for activation, not a process-local flag.
	copyExecutor := *e
	h.gw.MockTimerVersions = &copyExecutor
	if r := submit(activate); r.Status != StatusApplied || r.ProviderCalls != 1 {
		t.Fatalf("activate: %+v", r)
	}
	if r := submit(activate); r.Status != StatusDuplicate || r.ProviderCalls != 0 {
		t.Fatalf("duplicate: %+v", r)
	}
	if strings.Join(f.calls, ",") != "upload,activate" || f.guardCalls != 2 {
		t.Fatal(f.calls, f.guardCalls)
	}
	h.gw.Operational = true
	if _, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey))); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("operational mode opened: %v", err)
	}
}
func TestMockTimerUnknownUploadCannotActivate(t *testing.T) {
	h, _, f, upload, activate := mockTimerFixture(t)
	f.loseUpload = true
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusUnknown {
		t.Fatalf("unknown: %+v %v", r, err)
	}
	r, err = h.gw.Submit(context.Background(), Sign(activate, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || r.ProviderCalls != 0 || strings.Join(f.calls, ",") != "upload" {
		t.Fatalf("activation: %+v %v %v", r, err, f.calls)
	}
}
func TestMockTimerPortGuardConsumesOneShotFenceOncePerAction(t *testing.T) {
	h, _, _, upload, activate := mockTimerFixture(t)
	verified := 0
	h.bridge.after = func(int32) { verified++ }
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusApplied || verified != 1 {
		t.Fatalf("upload: receipt=%+v err=%v fence verifications=%d", r, err, verified)
	}
	r, err = h.gw.Submit(context.Background(), Sign(activate, []byte(testKey)))
	if err != nil || r.Status != StatusApplied || verified != 2 {
		t.Fatalf("activation: receipt=%+v err=%v fence verifications=%d", r, err, verified)
	}
}

func TestMockTimerWrongGrantAndUnacknowledgedStageCannotDispatch(t *testing.T) {
	h, _, f, upload, activate := mockTimerFixture(t)
	wrong := upload
	wrong.GrantDigest = activate.GrantDigest
	if _, err := h.gw.Submit(context.Background(), Sign(wrong, []byte(testKey))); !errors.Is(err, ErrAdmissionRejected) {
		t.Fatalf("wrong grant: %v", err)
	}
	r, err := h.gw.Submit(context.Background(), Sign(activate, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || len(f.calls) != 0 {
		t.Fatalf("early activation: %+v %v", r, err)
	}
}

func TestMockTimerActivationRequiresItsOwnActionClass(t *testing.T) {
	h, _, f, upload, activate := mockTimerFixture(t)
	// An activation request cannot reuse the upload stage class or reach the port.
	wrongAction := activate
	wrongAction.Action = hostbridge.ActionStage
	if _, err := h.gw.Submit(context.Background(), Sign(wrongAction, []byte(testKey))); !errors.Is(err, ErrAdmissionRejected) || len(f.calls) != 0 {
		t.Fatalf("activation accepted upload action: %v %v", err, f.calls)
	}
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusApplied || len(f.calls) != 1 {
		t.Fatalf("upload: %+v %v %v", r, err, f.calls)
	}
	if r, err = h.gw.Submit(context.Background(), Sign(activate, []byte(testKey))); err != nil || r.Status != StatusApplied || strings.Join(f.calls, ",") != "upload,activate" {
		t.Fatalf("activation: %+v %v %v", r, err, f.calls)
	}
}

func TestMockTimerWrongObservedWorkerCannotDispatch(t *testing.T) {
	h, _, f, upload, _ := mockTimerFixture(t)
	f.snapshot.WorkerName = "mocktimer-r4-rehearsal"
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || len(f.calls) != 0 {
		t.Fatalf("wrong target: %+v %v", r, err)
	}
}

func TestMockTimerPortStartGuardDenialStopsBeforeProviderAction(t *testing.T) {
	h, _, f, upload, _ := mockTimerFixture(t)
	f.denyGuardBefore = "upload"
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || r.ProviderCalls != 0 || len(f.calls) != 0 || f.guardCalls != 0 {
		t.Fatalf("upload fence denial: %+v %v %v", r, err, f.calls)
	}
	record, statusErr := h.gw.Journal.Status(upload.MutationID)
	if statusErr != nil || record.State != journal.ObservedNoEffect {
		t.Fatalf("denied upload journal: %+v %v", record, statusErr)
	}
}

func TestMockTimerPortPreStartRefusalIsNoEffect(t *testing.T) {
	h, _, f, upload, _ := mockTimerFixture(t)
	f.refuseBefore = "upload"
	r, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || r.ProviderCalls != 0 || len(f.calls) != 0 {
		t.Fatalf("upload refusal: %+v %v %v", r, err, f.calls)
	}
	record, statusErr := h.gw.Journal.Status(upload.MutationID)
	if statusErr != nil || record.State != journal.ObservedNoEffect {
		t.Fatalf("refused upload journal: %+v %v", record, statusErr)
	}

	h2, _, f2, upload2, activate2 := mockTimerFixture(t)
	if r, err := h2.gw.Submit(context.Background(), Sign(upload2, []byte(testKey))); err != nil || r.Status != StatusApplied {
		t.Fatalf("upload: %+v %v", r, err)
	}
	f2.refuseBefore = "activate"
	r, err = h2.gw.Submit(context.Background(), Sign(activate2, []byte(testKey)))
	if err != nil || r.Status != StatusNoEffect || r.ProviderCalls != 0 || strings.Join(f2.calls, ",") != "upload" {
		t.Fatalf("activation refusal: %+v %v %v", r, err, f2.calls)
	}
	record, statusErr = h2.gw.Journal.Status(activate2.MutationID)
	if statusErr != nil || record.State != journal.ObservedNoEffect {
		t.Fatalf("refused activation journal: %+v %v", record, statusErr)
	}
}
