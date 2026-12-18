package effectgateway

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/hostbridge"
)

func mockTimerEnrollmentTestRegs(t *testing.T) ([]byte, string, string, hostRegistry, RegisteredOperation, RegisteredOperation) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{
		"schema": "mocktimer-worker-version-plan/v1", "accountId": mockTimerVersionAccount,
		"workerName": mockTimerVersionWorker, "head": strings.Repeat("a", 40), "previous": strings.Repeat("b", 40),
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
	upGrant, acGrant := testGrant, strings.Repeat("4", 64)
	canonical := mockTimerVersionAccount + "/" + mockTimerVersionWorker
	makeReg := func(operation, operationID, mutationID, grant string) RegisteredOperation {
		review, err := hostbridge.ReviewMockTimerVersionPlan(raw, operation)
		if err != nil {
			t.Fatal(err)
		}
		return RegisteredOperation{
			Identity: hostbridge.Identity{
				GoalID: testGoal, OperationID: operationID, MutationID: mutationID,
				WriterGeneration: 7, WriterOwner: testOwner, WriterSession: testSess,
			},
			Provider: "cloudflare", ProviderOperation: operation, CanonicalTarget: canonical,
			ResourceDigest: review.ResourceDigest, PlanDigest: review.PlanDigest, GrantDigest: grant,
		}
	}
	up := makeReg(hostbridge.MockTimerUpload, "mt-upload-registration", "mt-fixture-upload", upGrant)
	ac := makeReg(hostbridge.MockTimerActivate, "mt-activate-registration", "mt-fixture-activate", acGrant)
	registry := hostRegistry{
		{testGoal, "mt-fixture-upload"}:   up,
		{testGoal, "mt-fixture-activate"}: ac,
	}
	return raw, upGrant, acGrant, registry, up, ac
}

func mockTimerEnrollmentAuthority(registry hostRegistry, admitter *hostbridge.LocalAdmitter) LocalAuthority {
	return LocalAuthority{Registry: registry, Admitter: admitter}
}

func TestMockTimerVersionEnrollmentMatchesPlanAndSharedResource(t *testing.T) {
	raw, upGrant, acGrant, registry, _, _ := mockTimerEnrollmentTestRegs(t)
	authority := mockTimerEnrollmentAuthority(registry, new(hostbridge.LocalAdmitter))
	got, err := ValidateMockTimerVersionEnrollment(raw, upGrant, acGrant, authority)
	if err != nil {
		t.Fatal(err)
	}
	if got.PlanDigest != "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539" ||
		got.ResourceDigest != "f2cf51f2ea7aa8e59c01c82bbc851ad37c4dc0318449cc14f1eafac446c53ce8" ||
		got.UploadTargetDigest != "ce6893f9de3ed4bb0c5f6c8d2752a0055a6165931bfd617dc19357664f196a18" ||
		got.ActivationTargetDigest != "fffef1fb3413556f14c86a3949b6ff362d92f311b508ac20f241e038bcc01fb9" ||
		got.UploadGrantDigest != upGrant || got.ActivationGrantDigest != acGrant ||
		got.GoalID != testGoal || got.WriterGeneration != 7 || got.WriterOwner != testOwner || got.WriterSession != testSess ||
		got.UploadOperationID != "mt-upload-registration" || got.ActivationOperationID != "mt-activate-registration" {
		t.Fatalf("unexpected enrollment review: %+v", got)
	}
	// One Grant document may authorize both operations; its digest is shared.
	sharedRegistry := make(hostRegistry, len(registry))
	for key, reg := range registry {
		reg.GrantDigest = upGrant
		sharedRegistry[key] = reg
	}
	shared, err := ValidateMockTimerVersionEnrollment(raw, upGrant, upGrant,
		mockTimerEnrollmentAuthority(sharedRegistry, new(hostbridge.LocalAdmitter)))
	if err != nil || shared.UploadGrantDigest != upGrant || shared.ActivationGrantDigest != upGrant ||
		shared.UploadMutationID != got.UploadMutationID || shared.ActivationMutationID != got.ActivationMutationID {
		t.Fatalf("shared Grant review rejected: %+v %v", shared, err)
	}
	// An unrelated registration on another resource is ignored.
	other := registry[registrationKey{testGoal, "mt-fixture-upload"}]
	other.Identity.MutationID = "unrelated"
	other.Identity.OperationID = "unrelated"
	other.ResourceDigest = strings.Repeat("1", 64)
	other.ProviderOperation = "create-account-token"
	other.CanonicalTarget = "account/target"
	registry[registrationKey{testGoal, "unrelated"}] = other
	if _, err := ValidateMockTimerVersionEnrollment(raw, upGrant, acGrant, mockTimerEnrollmentAuthority(registry, new(hostbridge.LocalAdmitter))); err != nil {
		t.Fatalf("unrelated registration rejected: %v", err)
	}
}

func TestMockTimerVersionEnrollmentRejectsUnsafeAuthorityConfig(t *testing.T) {
	raw, upGrant, acGrant, base, up, ac := mockTimerEnrollmentTestRegs(t)
	for name, tc := range map[string]struct {
		admitter   bool
		noRegistry bool
		registry   func(hostRegistry)
		upGrant    string
		acGrant    string
	}{
		"no registry":          {admitter: true, noRegistry: true},
		"no admitter":          {admitter: false, registry: func(hostRegistry) {}},
		"invalid upload grant": {admitter: true, registry: func(hostRegistry) {}, upGrant: "bad"},
		"missing activation":   {admitter: true, registry: func(r hostRegistry) { delete(r, registrationKey{testGoal, ac.Identity.MutationID}) }},
		"duplicate mutation": {admitter: true, registry: func(r hostRegistry) {
			copy := up
			copy.Identity.OperationID = "duplicate"
			r[registrationKey{testGoal, "other"}] = copy
		}},
		"extra same resource": {admitter: true, registry: func(r hostRegistry) {
			copy := up
			copy.Identity.MutationID = "extra"
			copy.Identity.OperationID = "extra"
			r[registrationKey{testGoal, "extra"}] = copy
		}},
		"extra same upload target": {admitter: true, registry: func(r hostRegistry) {
			copy := ac
			copy.Identity.MutationID = "extra"
			copy.Identity.OperationID = "extra"
			copy.ResourceDigest = strings.Repeat("2", 64)
			r[registrationKey{testGoal, "extra"}] = copy
		}},
		"other goal": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.Identity.GoalID = "other-goal"
			delete(r, key)
			r[registrationKey{"other-goal", ac.Identity.MutationID}] = changed
		}},
		"other generation": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.Identity.WriterGeneration = 8
			r[key] = changed
		}},
		"other owner": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.Identity.WriterOwner = "other"
			r[key] = changed
		}},
		"other session": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.Identity.WriterSession = "other"
			r[key] = changed
		}},
		"same operation id": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.Identity.OperationID = up.Identity.OperationID
			r[key] = changed
		}},
		"wrong canonical target": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, up.Identity.MutationID}
			changed := r[key]
			changed.CanonicalTarget = "mocktimer-r4-rehearsal"
			r[key] = changed
		}},
		"wrong provider operation": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, up.Identity.MutationID}
			changed := r[key]
			changed.ProviderOperation = hostbridge.MockTimerActivate
			r[key] = changed
		}},
		"wrong resource digest": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.ResourceDigest = strings.Repeat("3", 64)
			r[key] = changed
		}},
		"wrong plan digest": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, up.Identity.MutationID}
			changed := r[key]
			changed.PlanDigest = strings.Repeat("3", 64)
			r[key] = changed
		}},
		"wrong grant": {admitter: true, registry: func(r hostRegistry) {
			key := registrationKey{testGoal, ac.Identity.MutationID}
			changed := r[key]
			changed.GrantDigest = strings.Repeat("3", 64)
			r[key] = changed
		}},
	} {
		t.Run(name, func(t *testing.T) {
			registry := make(hostRegistry, len(base))
			for k, v := range base {
				registry[k] = v
			}
			if tc.registry != nil {
				tc.registry(registry)
			}
			var admitter *hostbridge.LocalAdmitter
			if tc.admitter {
				admitter = new(hostbridge.LocalAdmitter)
			}
			grant, otherGrant := upGrant, acGrant
			if tc.upGrant != "" {
				grant = tc.upGrant
			}
			if tc.acGrant != "" {
				otherGrant = tc.acGrant
			}
			authority := mockTimerEnrollmentAuthority(registry, admitter)
			if tc.noRegistry {
				authority.Registry = nil
			}
			if got, err := ValidateMockTimerVersionEnrollment(raw, grant, otherGrant, authority); err == nil {
				t.Fatalf("unsafe enrollment accepted: %+v", got)
			}
		})
	}
	// A malformed plan is refused before inspecting the registry.
	if _, err := ValidateMockTimerVersionEnrollment([]byte("{}"), upGrant, acGrant, mockTimerEnrollmentAuthority(base, new(hostbridge.LocalAdmitter))); err == nil {
		t.Fatal("malformed plan accepted")
	}
}
