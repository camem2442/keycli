package hostbridge

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestMockTimerVersionPlanSharedVector(t *testing.T) {
	p := mockTimerVersionPlan{mockTimerVersionBody: mockTimerVersionBody{
		Schema: "mocktimer-worker-version-plan/v1", AccountID: mockTimerAccount, WorkerName: mockTimerWorker,
		Head: strings.Repeat("a", 40), Previous: strings.Repeat("b", 40),
		SourceFingerprint: strings.Repeat("c", 64), PreviousFingerprint: strings.Repeat("d", 64),
		ArtifactsSHA256: strings.Repeat("e", 64), ConfigSHA256: strings.Repeat("f", 64),
		PreviousArtifactsSHA256: strings.Repeat("a", 64),
		PreviousVersionID:       "11111111-1111-4111-8111-111111111111", OperationID: "mt-fixture",
		Tag: strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
		PreviousTag: strings.Repeat("b", 12), PreviousMessage: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
		TrafficPercent: 100, DeployAuthorized: false,
	}, PlanDigest: "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539"}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ operation, action, target, mutation string }{
		{MockTimerUpload, ActionStage, "ce6893f9de3ed4bb0c5f6c8d2752a0055a6165931bfd617dc19357664f196a18", "mt-fixture-upload"},
		{MockTimerActivate, ActionIssue, "fffef1fb3413556f14c86a3949b6ff362d92f311b508ac20f241e038bcc01fb9", "mt-fixture-activate"},
	} {
		got, err := ReviewMockTimerVersionPlan(raw, tc.operation)
		if err != nil || got.TargetDigest != tc.target || got.MutationID != tc.mutation ||
			got.ResourceDigest != "f2cf51f2ea7aa8e59c01c82bbc851ad37c4dc0318449cc14f1eafac446c53ce8" ||
			got.PlanDigest != p.PlanDigest || got.CanRegister || got.AuthorizesExecution {
			t.Fatalf("review mismatch: %+v %v", got, err)
		}
		action, mutating, err := ClassifyOperation("cloudflare", tc.operation)
		if err != nil || action != tc.action || !mutating {
			t.Fatalf("classify %q = (%q, %v, %v), want (%q, true)", tc.operation, action, mutating, err, tc.action)
		}
	}
	for _, bad := range []string{
		strings.Replace(string(raw), "\"deployAuthorized\":false", "\"deployAuthorized\":true", 1),
		strings.Replace(string(raw), "\"deployAuthorized\":false", "\"deployAuthorized\":false,\"deployAuthorized\":false", 1),
		strings.Replace(string(raw), "\"deployAuthorized\":false", "\"DeployAuthorized\":false", 1),
		strings.Replace(string(raw), "\"trafficPercent\":100", "\"trafficPercent\":50", 1),
	} {
		if _, err := ReviewMockTimerVersionPlan([]byte(bad), MockTimerUpload); err == nil {
			t.Fatal("invalid plan accepted")
		}
	}
}

func TestMockTimerTargetPinsAndR4RehearsalPlan(t *testing.T) {
	if MockTimerProductionTarget.WorkerName != "mocktimer-members-production" ||
		MockTimerProductionTarget.Origin != "https://mocktimer.kr" ||
		MockTimerProductionTarget.DatabaseID != "6532bb21-3675-4b0d-b1c3-14f072998c76" ||
		MockTimerProductionTarget.Entry != "workers/src/index.ts" {
		t.Fatalf("production target pin drifted: %+v", MockTimerProductionTarget)
	}
	if MockTimerR4RehearsalTarget.WorkerName != "mocktimer-r4-rehearsal" ||
		MockTimerR4RehearsalTarget.Origin != "https://mocktimer-r4-rehearsal.n7q4v8m2.workers.dev" ||
		MockTimerR4RehearsalTarget.DatabaseName != "mocktimer-r4-rehearsal" ||
		MockTimerR4RehearsalTarget.DatabaseID != "e84ea9e8-cd05-43f0-ba28-e00d928284d8" ||
		MockTimerR4RehearsalTarget.Entry != "workers/src/r4-rehearsal-entry.ts" {
		t.Fatalf("R4 target pin drifted: %+v", MockTimerR4RehearsalTarget)
	}
	for _, bad := range [][2]string{
		{MockTimerAccountID, "mocktimer-members-rehearsal"},
		{MockTimerAccountID, "mocktimer-r4-rehearsal "},
		{MockTimerAccountID, "MOCKTIMER-R4-REHEARSAL"},
		{strings.Repeat("0", 32), "mocktimer-r4-rehearsal"},
	} {
		if got, ok := ResolveMockTimerTarget(bad[0], bad[1]); ok || got != (MockTimerTarget{}) {
			t.Fatalf("unreviewed target accepted: %v -> %+v", bad, got)
		}
	}
	makeRaw := func(account, worker string) ([]byte, mockTimerVersionBody) {
		body := mockTimerVersionBody{
			Schema: "mocktimer-worker-version-plan/v1", AccountID: account, WorkerName: worker,
			Head: strings.Repeat("a", 40), Previous: strings.Repeat("b", 40),
			SourceFingerprint: strings.Repeat("c", 64), PreviousFingerprint: strings.Repeat("d", 64),
			ArtifactsSHA256: strings.Repeat("e", 64), ConfigSHA256: strings.Repeat("f", 64),
			PreviousArtifactsSHA256: strings.Repeat("a", 64),
			PreviousVersionID:       "11111111-1111-4111-8111-111111111111", OperationID: "mt-r4",
			Tag: strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
			PreviousTag: strings.Repeat("b", 12), PreviousMessage: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
			TrafficPercent: 100, DeployAuthorized: false,
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := json.Marshal(mockTimerVersionPlan{mockTimerVersionBody: body, PlanDigest: mockTimerHash(encoded)})
		if err != nil {
			t.Fatal(err)
		}
		return plan, body
	}
	raw, _ := makeRaw(MockTimerAccountID, MockTimerR4RehearsalWorkerName)
	up, err := ReviewMockTimerVersionPlan(raw, MockTimerUpload)
	if err != nil || up.Target != MockTimerR4RehearsalTarget || up.MutationID != "mt-r4-upload" ||
		up.TargetDigest != TargetDigest("cloudflare", MockTimerUpload, MockTimerAccountID+"/"+MockTimerR4RehearsalWorkerName) ||
		up.ResourceDigest != mockTimerHash([]byte(`{"provider":"cloudflare","account_id":"a3f7ae5cc3a22033fa53964e935c413a","resolved_worker_name":"mocktimer-r4-rehearsal","binding_name":"worker-artifact"}`)) ||
		up.ResourceDigest == "f2cf51f2ea7aa8e59c01c82bbc851ad37c4dc0318449cc14f1eafac446c53ce8" {
		t.Fatalf("R4 review mismatch: %+v %v", up, err)
	}
	ac, err := ReviewMockTimerVersionPlan(raw, MockTimerActivate)
	if err != nil || ac.Target != up.Target || ac.ResourceDigest != up.ResourceDigest || ac.TargetDigest == up.TargetDigest ||
		ac.MutationID != "mt-r4-activate" {
		t.Fatalf("R4 activation review mismatch: %+v %v", ac, err)
	}
	for _, bad := range [][2]string{
		{MockTimerAccountID, "mocktimer-members-rehearsal"},
		{strings.Repeat("0", 32), MockTimerR4RehearsalWorkerName},
	} {
		badRaw, _ := makeRaw(bad[0], bad[1])
		if _, err := ReviewMockTimerVersionPlan(badRaw, MockTimerUpload); err == nil {
			t.Fatalf("unreviewed plan target accepted: %v", bad)
		}
	}
}
