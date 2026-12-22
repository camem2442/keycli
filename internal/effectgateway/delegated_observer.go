package effectgateway

import (
	"context"
	"time"

	"github.com/camem2442/keycli/internal/target/cloudflare"
)

// The installed owner supplies one protected reader, separate from the writer.
// A candidate cannot supply a target, raw response or proof through this API.
type ReleaseReader interface {
	MockTimerVersionReadObserver
	ObserveMockTimerProduction(context.Context) (cloudflare.MockTimerDeployment, error)
}

var _ ReleaseReader = (*cloudflare.VersionRESTObserver)(nil)

type DelegatedRelease struct {
	*WorkerReleaseHost
	read ReleaseReader
}

// Bind the same fixed reader to the product and the execution fence. Reuse the
// existing original-custody verifier without enrolling a legacy writer.
func NewDelegatedRelease(opts WorkerReleaseHostOptions, read ReleaseReader, verify MockTimerVersionEvidenceVerifier) (*DelegatedRelease, error) {
	if read == nil || verify == nil || opts.Observe != nil {
		return nil, errDelegatedRelease
	}
	port := &CloudflareMockTimerVersionPort{read: read, verify: verify}
	// Reconfirm the active deployment after the potentially long metadata
	// and original-custody reads. A redeployment of the same version is drift.
	opts.Observe = func(ctx context.Context) (MockTimerVersionSnapshot, error) {
		s, err := port.Observe(ctx)
		if err != nil {
			return MockTimerVersionSnapshot{}, errDelegatedRelease
		}
		d, err := read.ObserveMockTimerProduction(ctx)
		if err != nil || d.AccountID != s.AccountID || d.WorkerName != s.WorkerName || d.DeploymentID != s.DeploymentID ||
			d.ActiveVersionID != s.ActiveVersionID || d.TrafficPercent != 100 {
			return MockTimerVersionSnapshot{}, errDelegatedRelease
		}
		return s, nil
	}
	h, err := newWorkerReleaseHost(opts)
	if err != nil || verify.Target() != h.up.Target {
		return nil, errDelegatedRelease
	}
	port.plan = h.up
	port.previousID = h.up.PreviousVersionID
	return &DelegatedRelease{WorkerReleaseHost: h, read: read}, nil
}

// DeploymentObservationPurpose is the fixed non-secret projection a caller may
// ask the protected observer to reauthenticate. It cannot select a target,
// version or credential.
type DeploymentObservationPurpose struct {
	Operation       string `json:"operation"`
	Worker          string `json:"worker"`
	Head            string `json:"head"`
	Previous        string `json:"previous"`
	ActiveVersionID string `json:"activeVersionId"`
	DeploymentID    string `json:"deploymentId"`
}

func (h *DelegatedRelease) ObserveDeployment(ctx context.Context) (cloudflare.MockTimerDeployment, error) {
	d, err := h.read.ObserveMockTimerProduction(ctx)
	if err != nil || d.AccountID != h.up.Target.AccountID || d.WorkerName != h.opts.Worker ||
		d.DeploymentID != h.opts.PreviousDeploymentID || d.ActiveVersionID != h.up.PreviousVersionID || d.TrafficPercent != 100 {
		return cloudflare.MockTimerDeployment{}, errDelegatedRelease
	}
	return d, nil
}

// ObserveDeploymentFor accepts only the exact purpose derived from the pinned
// plan and deployment identity, then performs the same fixed provider read.
func (h *DelegatedRelease) ObserveDeploymentFor(ctx context.Context, purpose DeploymentObservationPurpose) (cloudflare.MockTimerDeployment, error) {
	if h == nil || h.WorkerReleaseHost == nil ||
		purpose.Operation != "observe-production" || purpose.Worker != h.opts.Worker ||
		purpose.Head != h.up.SourceRevision || purpose.Previous != h.up.PreviousRevision ||
		purpose.ActiveVersionID != h.up.PreviousVersionID || purpose.DeploymentID != h.opts.PreviousDeploymentID {
		return cloudflare.MockTimerDeployment{}, errDelegatedRelease
	}
	return h.ObserveDeployment(ctx)
}

type releaseVersion struct {
	ID              string `json:"id"`
	Tag             string `json:"tag"`
	Message         string `json:"message"`
	ArtifactsSHA256 string `json:"artifactsSha256,omitempty"`
	ConfigSHA256    string `json:"configSha256,omitempty"`
}
type releaseTraffic struct {
	ID         string `json:"id"`
	Percentage int    `json:"percentage"`
}
type ReleaseInventory struct {
	AccountID     string                `json:"accountId"`
	WorkerName    string                `json:"workerName"`
	DeploymentID  string                `json:"deploymentId"`
	ObservedAt    time.Time             `json:"observedAt"`
	Versions      []releaseVersion      `json:"versions"`
	Active        []releaseTraffic      `json:"active"`
	UploadReceipt *ReleaseUploadCustody `json:"uploadReceipt,omitempty"`
}

// A single snapshot joins independent provider metadata, verified retained
// bytes and journal custody. Never re-label local digests as provider evidence.
func (h *WorkerReleaseHost) ObserveWorkerVersions(ctx context.Context, q ReleaseUploadLookup) (ReleaseInventory, error) {
	if ctx == nil || ctx.Err() != nil || q.Head != h.up.SourceRevision || q.SubjectSHA256 != h.opts.SubjectSHA256 ||
		q.PlanDigest != h.up.PlanDigest || (q.VersionID != "" && !mockTimerVersionUUID.MatchString(q.VersionID)) {
		return ReleaseInventory{}, errDelegatedRelease
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	started := time.Now().UTC()
	s, err := h.opts.Observe(ctx)
	if err != nil || !versionSnapshotValid(s, h.up) || !mockTimerVersionUUID.MatchString(s.DeploymentID) || len(s.Versions) >= 100 {
		return ReleaseInventory{}, errDelegatedRelease
	}
	out := ReleaseInventory{AccountID: s.AccountID, WorkerName: s.WorkerName, DeploymentID: s.DeploymentID, ObservedAt: started,
		Active: []releaseTraffic{{ID: s.ActiveVersionID, Percentage: s.TrafficPercent}}}
	if s.ActiveVersionID == h.up.PreviousVersionID {
		if s.DeploymentID != h.opts.PreviousDeploymentID || !previousMatches(s, h.up) {
			return ReleaseInventory{}, errDelegatedRelease
		}
	} else if s.ActiveVersionID != q.VersionID || s.DeploymentID == h.opts.PreviousDeploymentID {
		return ReleaseInventory{}, errDelegatedRelease
	}
	for _, v := range s.Versions {
		out.Versions = append(out.Versions, releaseVersion{v.ID, v.Tag, v.Message, v.ArtifactsSHA256, v.ConfigSHA256})
	}
	if q.VersionID != "" {
		receipt, err := h.uploadCustody(ctx, q.VersionID, s)
		if err != nil {
			return ReleaseInventory{}, errDelegatedRelease
		}
		out.UploadReceipt = &receipt
	}
	if ctx.Err() != nil {
		return ReleaseInventory{}, errDelegatedRelease
	}
	return out, nil
}
