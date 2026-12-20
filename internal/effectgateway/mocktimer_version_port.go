package effectgateway

// Real Cloudflare MockTimer version port composition. This file only composes
// the existing pinned write primitives, the read-only provider observer and a
// host-owned verifier. It never synthesizes full artifact/config digests from
// provider annotations and it does not enroll a Product operation or open
// operating mode.

import (
	"context"
	"errors"
	"strings"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

var errMockTimerVersionPort = errors.New("MockTimer version port evidence unavailable")

// MockTimerVersionReadObserver is the read-only provider surface used by a
// real MockTimer version port. *cloudflare.VersionRESTObserver satisfies it.
type MockTimerVersionReadObserver interface {
	Observe(ctx context.Context, accountID, worker string) (cloudflare.DeploymentSnapshot, error)
	GetVersion(ctx context.Context, accountID, worker, versionID string) (cloudflare.VersionMetadata, error)
	ObserveMockTimerArtifact(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error)
}

var _ MockTimerVersionReadObserver = (*cloudflare.VersionRESTObserver)(nil)

// MockTimerVersionEvidenceVerifier is host-owned. Target is the single exact
// reviewed MockTimer target its protected original custody belongs to; the port
// refuses a verifier bound to any other target, including Production custody
// applied to an R4 rehearsal plan. VerifyVersion must return verified full
// artifact/config SHA-256 digests only when protected original custody proves
// the exact provider version; provider annotations or module digests alone are
// not sufficient. Returning verified=false leaves the version unbound.
type MockTimerVersionEvidenceVerifier interface {
	Target() hostbridge.MockTimerTarget
	VerifyVersion(ctx context.Context, metadata cloudflare.VersionMetadata, artifact cloudflare.WorkerArtifactEvidence) (artifactsSHA256, configSHA256 string, verified bool, err error)
}

// MockTimerVersionPortOptions are the host-owned pins and trusted dependencies
// for a real Cloudflare MockTimer version port. Env must contain only the
// allowlisted provider values and no ambient environment.
type MockTimerVersionPortOptions struct {
	Read           MockTimerVersionReadObserver
	Verify         MockTimerVersionEvidenceVerifier
	WranglerPath   string
	ConfigPath     string
	WorkDirectory  string
	Env            []string
	WranglerSHA256 string
}

// CloudflareMockTimerVersionPort composes the pinned Cloudflare write
// primitives, the read-only provider observer and a host-owned evidence
// verifier. Product-loader enrollment exists only through a host-supplied port
// option; the operational gateway and installed host wiring load it from a
// protected host configuration and exercise it through guarded IPC admission.
// The installed source test also verifies that a foreign local journal root is
// rejected by the existing guarded execution borrowed-lock identity check
// before any provider process starts.
type CloudflareMockTimerVersionPort struct {
	read           MockTimerVersionReadObserver
	verify         MockTimerVersionEvidenceVerifier
	wranglerPath   string
	configPath     string
	workDirectory  string
	env            []string
	wranglerSHA256 string
	previousID     string
	plan           hostbridge.MockTimerBindingReview
}

func NewCloudflareMockTimerVersionPort(plan []byte, opts MockTimerVersionPortOptions) (*CloudflareMockTimerVersionPort, error) {
	up, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
	if err != nil {
		return nil, err
	}
	ac, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerActivate)
	if err != nil || opts.Read == nil || opts.Verify == nil || opts.Verify.Target() != up.Target ||
		up.Target != ac.Target || up.PlanDigest != ac.PlanDigest || up.ResourceDigest != ac.ResourceDigest ||
		up.TargetDigest == ac.TargetDigest || up.PreviousVersionID != ac.PreviousVersionID ||
		up.ArtifactsSHA256 != ac.ArtifactsSHA256 || up.PreviousArtifactsSHA256 != ac.PreviousArtifactsSHA256 ||
		up.ConfigSHA256 != ac.ConfigSHA256 || up.Tag != ac.Tag || up.Message != ac.Message ||
		up.PreviousTag != ac.PreviousTag || up.PreviousMessage != ac.PreviousMessage ||
		up.CanRegister || up.AuthorizesExecution || ac.CanRegister || ac.AuthorizesExecution ||
		!journal.ValidDigest(up.ArtifactsSHA256) || !journal.ValidDigest(up.PreviousArtifactsSHA256) ||
		!journal.ValidDigest(up.ConfigSHA256) {
		return nil, ErrAdmissionRejected
	}
	return &CloudflareMockTimerVersionPort{
		read: opts.Read, verify: opts.Verify, wranglerPath: opts.WranglerPath,
		configPath: opts.ConfigPath, workDirectory: opts.WorkDirectory,
		env: append([]string(nil), opts.Env...), wranglerSHA256: opts.WranglerSHA256,
		previousID: up.PreviousVersionID, plan: up,
	}, nil
}

// Observe maps the exact provider deployment and version metadata into the
// Gateway snapshot. Only the pinned previous version and versions carrying the
// planned target tag are submitted to byte verification; all other versions
// retain their provider annotations but no synthesized digests. Verified
// digests are role-bound and the predecessor must satisfy the full annotation,
// digest and 100%-active identity policy enforced by the executor.
func (p *CloudflareMockTimerVersionPort) Observe(ctx context.Context) (MockTimerVersionSnapshot, error) {
	if p == nil || p.read == nil || p.verify == nil || ctx == nil || ctx.Err() != nil {
		return MockTimerVersionSnapshot{}, errMockTimerVersionPort
	}
	target := p.plan.Target
	snapshot, err := p.read.Observe(ctx, target.AccountID, target.WorkerName)
	if err != nil || snapshot.AccountID != target.AccountID || snapshot.Worker != target.WorkerName ||
		len(snapshot.Versions) != 1 || snapshot.Versions[0].Percentage != 100 ||
		len(snapshot.LatestVersionIDs) == 0 || len(snapshot.LatestVersionIDs) > 100 {
		return MockTimerVersionSnapshot{}, errMockTimerVersionPort
	}
	active := strings.ToLower(snapshot.Versions[0].VersionID)
	if !mockTimerVersionUUID.MatchString(active) {
		return MockTimerVersionSnapshot{}, errMockTimerVersionPort
	}
	seen := map[string]bool{}
	versions := make([]MockTimerVersionMetadata, 0, len(snapshot.LatestVersionIDs))
	for _, rawID := range snapshot.LatestVersionIDs {
		id := strings.ToLower(rawID)
		if !mockTimerVersionUUID.MatchString(id) || seen[id] {
			return MockTimerVersionSnapshot{}, errMockTimerVersionPort
		}
		seen[id] = true
		metadata, err := p.read.GetVersion(ctx, target.AccountID, target.WorkerName, id)
		if err != nil || metadata.ID != id {
			return MockTimerVersionSnapshot{}, errMockTimerVersionPort
		}
		version := MockTimerVersionMetadata{ID: id, Tag: metadata.Tag, Message: metadata.Message}
		if id == p.previousID || metadata.Tag == p.plan.Tag {
			artifact, err := p.read.ObserveMockTimerArtifact(ctx, target.WorkerName, id)
			if err != nil || artifact.AccountID != target.AccountID || artifact.Worker != target.WorkerName ||
				artifact.VersionID != id || artifact.Tag != metadata.Tag || artifact.Message != metadata.Message ||
				artifact.DeploymentID != snapshot.DeploymentID || artifact.ActiveVersionID != active ||
				!artifact.TagPresent || !artifact.MessagePresent || !journal.ValidDigest(artifact.ModuleInventorySHA256) {
				return MockTimerVersionSnapshot{}, errMockTimerVersionPort
			}
			artifacts, config, verified, err := p.verify.VerifyVersion(ctx, metadata, artifact)
			if err != nil {
				return MockTimerVersionSnapshot{}, errMockTimerVersionPort
			}
			if verified {
				if !journal.ValidDigest(artifacts) || !journal.ValidDigest(config) {
					return MockTimerVersionSnapshot{}, errMockTimerVersionPort
				}
				// A verified result is role-bound: the previous version must
				// return the plan's previous artifact digest and the candidate
				// tag must return the planned candidate digest. Never accept an
				// arbitrary host-verified digest for the observed role.
				roleMatched := false
				if id == p.previousID {
					roleMatched = true
					if artifacts != p.plan.PreviousArtifactsSHA256 || config != p.plan.ConfigSHA256 {
						return MockTimerVersionSnapshot{}, errMockTimerVersionPort
					}
				}
				if metadata.Tag == p.plan.Tag {
					roleMatched = true
					if artifacts != p.plan.ArtifactsSHA256 || config != p.plan.ConfigSHA256 {
						return MockTimerVersionSnapshot{}, errMockTimerVersionPort
					}
				}
				if !roleMatched {
					return MockTimerVersionSnapshot{}, errMockTimerVersionPort
				}
				version.ArtifactsSHA256, version.ConfigSHA256 = artifacts, config
			}
		}
		versions = append(versions, version)
	}
	if !seen[active] {
		return MockTimerVersionSnapshot{}, errMockTimerVersionPort
	}
	return MockTimerVersionSnapshot{
		AccountID: target.AccountID, WorkerName: target.WorkerName,
		DeploymentID: snapshot.DeploymentID, ActiveVersionID: active, TrafficPercent: 100, Versions: versions,
	}, nil
}

func (p *CloudflareMockTimerVersionPort) UploadInactive(ctx context.Context, guard func(context.Context) error) error {
	if p == nil {
		return ErrMockTimerVersionNotAttempted
	}
	request := cloudflare.WorkerVersionUploadRequest{
		WranglerPath: p.wranglerPath, ConfigPath: p.configPath, WorkDirectory: p.workDirectory,
		AccountID: p.plan.Target.AccountID, Worker: p.plan.Target.WorkerName,
		Tag: p.plan.Tag, Message: p.plan.Message, Env: append([]string(nil), p.env...),
	}
	return p.runPinnedWrite(ctx, guard, func(beforeStart func(context.Context) error) (cloudflare.WorkerVersionWriteResult, error) {
		return cloudflare.UploadPinnedWorkerVersion(ctx, request, p.wranglerSHA256, beforeStart)
	})
}

func (p *CloudflareMockTimerVersionPort) ActivateExact(ctx context.Context, versionID string, guard func(context.Context) error) error {
	if p == nil {
		return ErrMockTimerVersionNotAttempted
	}
	request := cloudflare.WorkerVersionDeployRequest{
		WranglerPath: p.wranglerPath, ConfigPath: p.configPath, WorkDirectory: p.workDirectory,
		AccountID: p.plan.Target.AccountID, Worker: p.plan.Target.WorkerName,
		VersionID: versionID, Env: append([]string(nil), p.env...),
	}
	return p.runPinnedWrite(ctx, guard, func(beforeStart func(context.Context) error) (cloudflare.WorkerVersionWriteResult, error) {
		return cloudflare.DeployPinnedWorkerVersion(ctx, request, p.wranglerSHA256, beforeStart)
	})
}

func (p *CloudflareMockTimerVersionPort) runPinnedWrite(ctx context.Context, guard func(context.Context) error,
	call func(func(context.Context) error) (cloudflare.WorkerVersionWriteResult, error)) error {
	if p == nil || ctx == nil || guard == nil || call == nil {
		return ErrMockTimerVersionNotAttempted
	}
	var guardErr error
	wrapped := func(guardCtx context.Context) error {
		guardErr = nil
		if err := guard(guardCtx); err != nil {
			guardErr = err
			return err
		}
		return nil
	}
	result, err := call(wrapped)
	if guardErr != nil {
		// Preserve the Gateway fence rejection so the executor records no effect.
		return guardErr
	}
	switch result.State {
	case cloudflare.VersionAcknowledgedUnverified:
		if err != nil {
			return errors.New("MockTimer version provider result inconsistent")
		}
		return nil
	case cloudflare.VersionNotAttempted:
		return ErrMockTimerVersionNotAttempted
	case cloudflare.VersionUnknownEffect:
		return errors.New("MockTimer version provider effect unknown; reconcile before retry")
	default:
		return errors.New("MockTimer version provider outcome unavailable")
	}
}
