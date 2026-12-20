package effectgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
)

// MockTimerVersionMetadata is supplied by an independently trusted observer.
// The hashes must refer to verified bytes/config, not merely remote annotations.
type MockTimerVersionMetadata struct {
	ID, Tag, Message, ArtifactsSHA256, ConfigSHA256 string
}

const mockTimerVersionAccount = hostbridge.MockTimerAccountID
const mockTimerVersionWorker = hostbridge.MockTimerProductionWorkerName

var mockTimerVersionUUID = regexp.MustCompile(`^[a-f0-9]{8}(-[a-f0-9]{4}){3}-[a-f0-9]{12}$`)

type MockTimerVersionSnapshot struct {
	AccountID, WorkerName         string
	DeploymentID, ActiveVersionID string
	TrafficPercent                int
	Versions                      []MockTimerVersionMetadata
}

// ErrMockTimerVersionNotAttempted lets a port report a pre-start refusal
// (invalid pin, denied mandatory guard or invalid local request) as no effect.
// Any other port error remains an unknown provider outcome.
var ErrMockTimerVersionNotAttempted = errors.New("mocktimer worker version effect not attempted")

// MockTimerVersionPort is host-owned, fixed to one Worker and one exact build.
// No arbitrary command, account, token or artifact path enters from a Request.
// The start guard is the Gateway's execution fence; the port must call it as
// the mandatory last host callback immediately before starting a provider
// process, and must not start the process when it returns an error.
// A real port is NOT enrolled by this source; current tests use fixture ports.
type MockTimerVersionPort interface {
	Observe(context.Context) (MockTimerVersionSnapshot, error)
	UploadInactive(context.Context, func(context.Context) error) error
	ActivateExact(context.Context, string, func(context.Context) error) error
}

// MockTimerVersionExecutor participates in Gateway.Submit's signed claim,
// authority, durable journal and execution fence. Non-operational only until
// real registry/observer enrollment and same-resource production fencing pass.
type MockTimerVersionExecutor struct {
	upload, activation           hostbridge.MockTimerBindingReview
	uploadGrant, activationGrant string
	port                         MockTimerVersionPort
}

func NewMockTimerVersionExecutor(plan []byte, uploadGrant, activationGrant string, port MockTimerVersionPort) (*MockTimerVersionExecutor, error) {
	up, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
	if err != nil {
		return nil, err
	}
	ac, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerActivate)
	if err != nil || port == nil || !journal.ValidDigest(uploadGrant) || !journal.ValidDigest(activationGrant) ||
		up.ResourceDigest != ac.ResourceDigest || up.TargetDigest == ac.TargetDigest || up.MutationID == ac.MutationID {
		return nil, ErrAdmissionRejected
	}
	return &MockTimerVersionExecutor{upload: up, activation: ac, uploadGrant: uploadGrant, activationGrant: activationGrant, port: port}, nil
}

func (e *MockTimerVersionExecutor) matches(req Request) bool {
	if e == nil || e.port == nil || req.Provider != "cloudflare" {
		return false
	}
	var expected hostbridge.MockTimerBindingReview
	var grant, action string
	switch req.Operation {
	case hostbridge.MockTimerUpload:
		expected, grant, action = e.upload, e.uploadGrant, hostbridge.ActionStage
	case hostbridge.MockTimerActivate:
		expected, grant, action = e.activation, e.activationGrant, hostbridge.ActionIssue
	default:
		return false
	}
	// Activation can never reuse the upload action or its secret-stage grant.
	if req.Action != action {
		return false
	}
	return req.MutationID == expected.MutationID && req.PlanDigest == expected.PlanDigest &&
		req.TargetDigest == expected.TargetDigest && req.GrantDigest == grant
}

func versionSnapshotValid(s MockTimerVersionSnapshot, p hostbridge.MockTimerBindingReview) bool {
	if s.AccountID != p.Target.AccountID || s.WorkerName != p.Target.WorkerName || s.TrafficPercent != 100 || len(s.Versions) == 0 || len(s.Versions) > 100 {
		return false
	}
	seen := map[string]bool{}
	for _, v := range s.Versions {
		if !mockTimerVersionUUID.MatchString(v.ID) || seen[v.ID] {
			return false
		}
		seen[v.ID] = true
	}
	return seen[s.ActiveVersionID]
}

func findVersion(s MockTimerVersionSnapshot, id string) (MockTimerVersionMetadata, bool) {
	for _, v := range s.Versions {
		if v.ID == id {
			return v, true
		}
	}
	return MockTimerVersionMetadata{}, false
}

func candidateMatches(v MockTimerVersionMetadata, p hostbridge.MockTimerBindingReview) bool {
	return v.ID != p.PreviousVersionID && v.Tag == p.Tag && v.Message == p.Message &&
		v.ArtifactsSHA256 == p.ArtifactsSHA256 && v.ConfigSHA256 == p.ConfigSHA256
}

// validMockTimerPredecessorPlan requires the plan to carry one full predecessor
// identity: exact version UUID, non-empty well-formed tag/message annotations,
// and protected artifact/config digests. Truncated or annotation-less
// predecessor identities are refused rather than synthesized.
func validMockTimerPredecessorPlan(p hostbridge.MockTimerBindingReview) bool {
	return mockTimerVersionUUID.MatchString(p.PreviousVersionID) &&
		mockTimerOriginalTag.MatchString(p.PreviousTag) &&
		mockTimerOriginalMessage.MatchString(p.PreviousMessage) &&
		journal.ValidDigest(p.PreviousArtifactsSHA256) && journal.ValidDigest(p.ConfigSHA256)
}

// previousMatches enforces the predecessor identity policy. The plan's exact
// previous version must be the sole active version at 100% traffic, carry the
// plan's non-empty tag and message annotations, and report artifact/config
// digests verified against protected original custody that equal the plan.
// There is no annotation-less, short-annotation or digest-synthesis fallback:
// a historic version such as R4 A 0513aa39-7cd4-4529-bcc9-bc4d5cbda60b without
// tag/message or complete original custody is refused.
func previousMatches(s MockTimerVersionSnapshot, p hostbridge.MockTimerBindingReview) bool {
	if !validMockTimerPredecessorPlan(p) {
		return false
	}
	v, ok := findVersion(s, p.PreviousVersionID)
	return versionSnapshotValid(s, p) && s.ActiveVersionID == p.PreviousVersionID && ok &&
		v.Tag != "" && v.Message != "" &&
		v.Tag == p.PreviousTag && v.Message == p.PreviousMessage &&
		v.ArtifactsSHA256 == p.PreviousArtifactsSHA256 && v.ConfigSHA256 == p.ConfigSHA256
}

func stageProof(p hostbridge.MockTimerBindingReview, v MockTimerVersionMetadata) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{"mocktimer-inactive-version/v1", p.PlanDigest,
		p.PreviousVersionID, v.ID, v.ArtifactsSHA256, v.ConfigSHA256}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func (e *MockTimerVersionExecutor) execute(ctx context.Context, req Request, store journal.Store,
	fence func(context.Context) error) (journal.Observation, bool, error) {
	if e == nil {
		return journal.Observation{}, false, fenceRejection("MOCKTIMER_REGISTRATION_MISMATCH")
	}
	return e.executeWithJournalTarget(ctx, req, store, fence, e.upload.TargetDigest, false)
}

func (e *MockTimerVersionExecutor) executeWithJournalTarget(ctx context.Context, req Request, store journal.Store,
	fence func(context.Context) error, stageJournalTarget string, allowObservedStage bool) (journal.Observation, bool, error) {
	no := func(code string) (journal.Observation, bool, error) {
		return journal.Observation{}, false, fenceRejection(code)
	}
	unknown := func() (journal.Observation, bool, error) {
		return journal.Observation{}, true, journal.ErrUnknownEffect
	}
	if !e.matches(req) || fence == nil {
		return no("MOCKTIMER_REGISTRATION_MISMATCH")
	}
	p := e.upload
	// All preparation runs inside the existing journal writer lock.
	before, err := e.port.Observe(ctx)
	if err != nil || !previousMatches(before, p) {
		return no("MOCKTIMER_PREVIOUS_UNVERIFIED")
	}
	if req.Operation == hostbridge.MockTimerUpload {
		for _, v := range before.Versions {
			if candidateMatches(v, p) {
				return no("MOCKTIMER_CANDIDATE_ALREADY_EXISTS")
			}
		}
		if len(before.Versions) >= 100 {
			return no("MOCKTIMER_VERSION_INVENTORY_FULL")
		}
		// The port invokes the execution fence as its mandatory last callback
		// immediately before starting the provider process. Verifying twice
		// would consume the one-shot execution claim before the process start.
		if err := e.port.UploadInactive(ctx, fence); err != nil {
			var rejection fenceRejection
			switch {
			case errors.Is(err, ErrMockTimerVersionNotAttempted):
				return no("MOCKTIMER_UPLOAD_NOT_ATTEMPTED")
			case errors.As(err, &rejection):
				return journal.Observation{}, false, err
			default:
				return unknown()
			}
		}
		after, err := e.port.Observe(ctx)
		v, verified := observedMockTimerStage(before, after, p)
		if err != nil || !verified {
			return unknown()
		}
		return journal.Observation{State: journal.Acknowledged, ProofDigest: stageProof(p, v)}, true, nil
	}
	// The activation is a new signed mutation. It must independently observe
	// the exact staged version and the original durable upload acknowledgement.
	stage, err := store.Status(p.MutationID)
	if err != nil || (stage.State != journal.Acknowledged && !(allowObservedStage && stage.State == journal.ObservedApplied)) || stage.PlanDigest != p.PlanDigest ||
		stage.TargetDigest != stageJournalTarget || stage.GrantDigest != e.uploadGrant {
		return no("MOCKTIMER_UPLOAD_NOT_ACKNOWLEDGED")
	}
	var candidates []MockTimerVersionMetadata
	for _, v := range before.Versions {
		if candidateMatches(v, p) {
			candidates = append(candidates, v)
		}
	}
	if len(candidates) != 1 || stage.ProofDigest != stageProof(p, candidates[0]) {
		return no("MOCKTIMER_STAGED_IDENTITY_UNVERIFIED")
	}
	v := candidates[0]
	// As with upload, only the port's mandatory pre-start guard consumes the
	// execution fence; the claim is one-shot in the guarded authority.
	if err := e.port.ActivateExact(ctx, v.ID, fence); err != nil {
		var rejection fenceRejection
		switch {
		case errors.Is(err, ErrMockTimerVersionNotAttempted):
			return no("MOCKTIMER_ACTIVATION_NOT_ATTEMPTED")
		case errors.As(err, &rejection):
			return journal.Observation{}, false, err
		default:
			return unknown()
		}
	}
	after, err := e.port.Observe(ctx)
	if err != nil || !versionSnapshotValid(after, p) || after.ActiveVersionID != v.ID {
		return unknown()
	}
	if observed, ok := findVersion(after, v.ID); !ok || observed != v {
		return unknown()
	}
	sum := sha256.Sum256([]byte("mocktimer-active-version/v1\x00" + p.PlanDigest + "\x00" + stage.ProofDigest))
	return journal.Observation{State: journal.Acknowledged, ProofDigest: hex.EncodeToString(sum[:])}, true, nil
}

// observedMockTimerStage requires exactly one new verified candidate and an
// unchanged predecessor and prior inventory.
func observedMockTimerStage(before, after MockTimerVersionSnapshot, p hostbridge.MockTimerBindingReview) (MockTimerVersionMetadata, bool) {
	var added MockTimerVersionMetadata
	if !previousMatches(after, p) || len(after.Versions) != len(before.Versions)+1 {
		return added, false
	}
	for _, v := range after.Versions {
		prior, ok := findVersion(before, v.ID)
		if !ok {
			if added.ID != "" || !candidateMatches(v, p) {
				return MockTimerVersionMetadata{}, false
			}
			added = v
		} else if prior != v {
			return MockTimerVersionMetadata{}, false
		}
	}
	return added, added.ID != ""
}
