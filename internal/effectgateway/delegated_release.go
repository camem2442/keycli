package effectgateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/rotation/provideridentity"
	"github.com/camem2442/keycli/internal/rotation/providerlifecycle"
)

const delegatedReleaseLifetime = 15 * time.Minute

var errDelegatedRelease = errors.New("delegated Worker release authority or evidence unavailable")
var releaseJournalID = regexp.MustCompile(`^[A-Za-z0-9._:-]{3,160}$`)

// WorkerReleaseCredentialPlan is metadata only. The immutable script ID and
// Individual Workers permission group are pinned by the owning host.
type WorkerReleaseCredentialPlan struct {
	Mode               string   `json:"mode"`
	AccountID          string   `json:"accountId"`
	Worker             string   `json:"worker"`
	WorkerID           string   `json:"workerId"`
	PermissionGroupID  string   `json:"permissionGroupId"`
	ResourceType       string   `json:"resourceType"`
	MaxLifetimeSeconds int      `json:"maxLifetimeSeconds"`
	MaxUploads         int      `json:"maxUploads"`
	MaxActivations     int      `json:"maxActivations"`
	Operations         []string `json:"operations"`
	TrafficPercent     int      `json:"trafficPercent"`
}

type ReleaseCredentialReceipt struct {
	SubjectSHA256 string                      `json:"subjectSha256"`
	VerifiedPlan  WorkerReleaseCredentialPlan `json:"verifiedPlan"`
	ExpiresAt     int64                       `json:"expiresAt"`
}

type ReleaseRevocationReceipt struct {
	SubjectSHA256    string `json:"subjectSha256"`
	VerifiedInactive bool   `json:"verifiedInactive"`
}

// WorkerReleaseIdentity is the independent provider read role.
type WorkerReleaseIdentity interface {
	VerifyIndividualWorkersGroup(context.Context, string, string) error
	VerifyWorkerScriptTag(context.Context, string, string, string) error
	VerifyIssuedWorkerToken(context.Context, string, string, string, string, string, time.Time) error
}

var _ WorkerReleaseIdentity = provideridentity.Reader{}

type WorkerReleaseLifecycle interface {
	IssueCloudflareWorkerToken(context.Context, providerlifecycle.HostAuthorize, string, string, string, string, time.Time, string, providerlifecycle.SecretSink) (providerlifecycle.Receipt, error)
	DeleteCloudflareAccountToken(context.Context, providerlifecycle.HostAuthorize, string, string) (providerlifecycle.Receipt, error)
}

var _ WorkerReleaseLifecycle = providerlifecycle.Client{}

// WorkerReleaseWrite is an in-process, trusted provider port for one fixed
// Worker. The port must use BeforeSend synchronously at its last boundary
// before each single attempt. It must not retain the token or export it to a
// child process. No command or caller-supplied data enters this port.
type WorkerReleaseWrite interface {
	UploadInactive(context.Context, []byte, func(context.Context) error) error
	ActivateExact(context.Context, []byte, string, func(context.Context) error) error
}

// ReleaseEffectBinding is the exact operation identity the coordinator must
// authenticate. The coordinator atomically consumes a still-current reservation
// under the same dispatch; a read-only Check is insufficient for execution.
type ReleaseEffectBinding struct {
	SubjectSHA256  string `json:"subjectSha256"`
	Head           string `json:"head"`
	Holder         string `json:"holder"`
	Operation      string `json:"operation"`
	PlanDigest     string `json:"planDigest"`
	MutationID     string `json:"mutationId"`
	ResourceDigest string `json:"resourceDigest"`
	TargetDigest   string `json:"targetDigest"`
	VersionID      string `json:"versionId,omitempty"`
}

type ReleaseReservation struct {
	ReleaseEffectBinding
	JournalID  string    `json:"journalId"`
	ObservedAt time.Time `json:"observedAt"`
	ExpiresAt  int64     `json:"expiresAt"`
}

type WorkerReleaseCoordinator interface {
	Check(context.Context, ReleaseEffectBinding) (ReleaseReservation, error)
	Consume(context.Context, ReleaseReservation) error
	CheckRecovery(context.Context, ReleaseReservation) error
}

// WorkerReleaseHostOptions are supplied only by the protected Go owner. The
// subject and version plan come from the same authenticated original binding.
// Observer must verify the original artifact and config bytes against custody.
// Issuer, Revoker, and their authority callbacks come from separate roles.
// FindIssuedToken returns an ID only when independent metadata uniquely binds
// its original name, resource, group and expiry. VerifyInactive is a positive
// proof of inactivity for that exact account/token ID. An opaque provider
// refusal or unavailable list is not proof of either assertion.
type WorkerReleaseHostOptions struct {
	JournalRoot, SubjectSHA256, Holder string
	VersionPlan                        []byte
	PreviousDeploymentID               string
	Worker, WorkerID, PermissionGroup  string
	Issuer, Revoker                    WorkerReleaseLifecycle
	AuthorizeIssue, AuthorizeRevoke    providerlifecycle.HostAuthorize
	ProviderShapeAccepted              func(context.Context, WorkerReleaseCredentialPlan) error
	Identity                           WorkerReleaseIdentity
	FindIssuedToken                    func(context.Context, WorkerReleaseCredentialPlan, string, time.Time) (string, error)
	VerifyInactive                     func(context.Context, string, string) error
	Observe                            func(context.Context) (MockTimerVersionSnapshot, error)
	Write                              WorkerReleaseWrite
	Coordinator                        WorkerReleaseCoordinator
}

type WorkerReleaseHost struct {
	opts           WorkerReleaseHostOptions
	store          journal.Store
	up, activation hostbridge.MockTimerBindingReview
	mu             sync.Mutex
	value          []byte // Issued once in this Go process. Never durable.
	issuedID       string
	expiry         time.Time
	eraseTimer     *time.Timer
}

func newWorkerReleaseHost(opts WorkerReleaseHostOptions) (*WorkerReleaseHost, error) {
	up, err := hostbridge.ReviewMockTimerVersionPlan(opts.VersionPlan, hostbridge.MockTimerUpload)
	if err != nil {
		return nil, errDelegatedRelease
	}
	activation, err := hostbridge.ReviewMockTimerVersionPlan(opts.VersionPlan, hostbridge.MockTimerActivate)
	if err != nil || !journal.ValidDigest(opts.SubjectSHA256) ||
		up.MutationID != "web-"+opts.SubjectSHA256[:48]+"-upload" ||
		!mockTimerVersionUUID.MatchString(opts.PreviousDeploymentID) || up.Target != hostbridge.MockTimerProductionTarget || up.Target.WorkerName != opts.Worker || !validIssueTokenID(opts.WorkerID) ||
		!validIssueTokenID(opts.PermissionGroup) || !releaseJournalID.MatchString(opts.Holder) ||
		opts.Issuer == nil || opts.Revoker == nil || opts.AuthorizeIssue == nil || opts.AuthorizeRevoke == nil ||
		opts.Identity == nil || opts.ProviderShapeAccepted == nil || opts.FindIssuedToken == nil ||
		opts.VerifyInactive == nil || opts.Observe == nil || opts.Write == nil || opts.Coordinator == nil ||
		PrepareOperationalJournal(opts.JournalRoot) != nil {
		return nil, errDelegatedRelease
	}
	opts.VersionPlan = bytes.Clone(opts.VersionPlan)
	return &WorkerReleaseHost{opts: opts, up: up, activation: activation, store: journal.Store{Root: opts.JournalRoot}}, nil
}

// ExpectedWorkerReleaseCredentialPlan projects the fixed credential metadata
// for one pinned production version plan and host Worker/permission-group pins.
// It performs no provider access and grants no authority.
func ExpectedWorkerReleaseCredentialPlan(plan []byte, workerID, permissionGroup string) (WorkerReleaseCredentialPlan, error) {
	up, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
	if err != nil || up.Target != hostbridge.MockTimerProductionTarget ||
		!validIssueTokenID(workerID) || !validIssueTokenID(permissionGroup) {
		return WorkerReleaseCredentialPlan{}, errDelegatedRelease
	}
	return WorkerReleaseCredentialPlan{
		Mode: "issue-use-revoke", AccountID: up.Target.AccountID, Worker: up.Target.WorkerName,
		WorkerID: workerID, PermissionGroupID: permissionGroup,
		ResourceType: "com.cloudflare.edge.worker.script", MaxLifetimeSeconds: int(delegatedReleaseLifetime.Seconds()),
		MaxUploads: 1, MaxActivations: 1,
		Operations:     []string{hostbridge.MockTimerUpload, hostbridge.MockTimerActivate},
		TrafficPercent: 100,
	}, nil
}

func (h *WorkerReleaseHost) credentialPlan() WorkerReleaseCredentialPlan {
	return WorkerReleaseCredentialPlan{
		Mode: "issue-use-revoke", AccountID: h.up.Target.AccountID, Worker: h.up.Target.WorkerName,
		WorkerID: h.opts.WorkerID, PermissionGroupID: h.opts.PermissionGroup,
		ResourceType: "com.cloudflare.edge.worker.script", MaxLifetimeSeconds: int(delegatedReleaseLifetime.Seconds()),
		MaxUploads: 1, MaxActivations: 1, Operations: []string{hostbridge.MockTimerUpload, hostbridge.MockTimerActivate},
		TrafficPercent: 100,
	}
}

type ReleaseCredentialInspection struct {
	SubjectSHA256                 string `json:"subjectSha256"`
	IssueAndRevokeEnrolled        bool   `json:"issueAndRevokeEnrolled"`
	JournalRecoveryEnrolled       bool   `json:"journalRecoveryEnrolled"`
	UploadJournalEnrolled         bool   `json:"uploadJournalEnrolled"`
	ActivationJournalEnrolled     bool   `json:"activationJournalEnrolled"`
	StagedVersionReadbackEnrolled bool   `json:"stagedVersionReadbackEnrolled"`
	ProductionWriteTokenRead      bool   `json:"productionWriteTokenRead"`
}

// InspectCredentialOwner describes this authenticated Go instance's configured
// dependencies. Acceptance of the exact provider shape is required independently
// of the compile-time composition. This method grants no execution authority.
func (h *WorkerReleaseHost) InspectCredentialOwner(ctx context.Context, subjectSHA256 string, plan WorkerReleaseCredentialPlan) (ReleaseCredentialInspection, error) {
	spec := h.credentialPlan()
	if ctx == nil || ctx.Err() != nil || subjectSHA256 != h.opts.SubjectSHA256 ||
		!reflect.DeepEqual(spec, plan) || h.opts.ProviderShapeAccepted(ctx, spec) != nil {
		return ReleaseCredentialInspection{}, errDelegatedRelease
	}
	return ReleaseCredentialInspection{SubjectSHA256: subjectSHA256, IssueAndRevokeEnrolled: true,
		JournalRecoveryEnrolled: true, UploadJournalEnrolled: true, ActivationJournalEnrolled: true,
		StagedVersionReadbackEnrolled: true}, nil
}

func (h *WorkerReleaseHost) credentialIntent(kind string) journal.Intent {
	return journal.Intent{
		OperationID:  "credential-" + kind + "-" + h.opts.SubjectSHA256,
		TargetDigest: sha256Hex([]byte("worker-release-" + kind + "\x00" + h.up.ResourceDigest)),
		PlanDigest:   h.up.PlanDigest,
		GrantDigest:  sha256Hex([]byte("worker-release-" + kind + "\x00" + h.opts.SubjectSHA256)),
	}
}

func (h *WorkerReleaseHost) tokenName() string { return "kc-rot-web-" + h.opts.SubjectSHA256 }
func (h *WorkerReleaseHost) issuePath() string {
	return h.credentialIntent("issue").OperationID + ".metadata"
}

type issuedReleaseID struct {
	ID        string    `json:"token_id"`
	ExpiresAt time.Time `json:"expires_at"`
}

type releaseSink func(context.Context, string, string, []byte) error

func (s releaseSink) Store(ctx context.Context, operation, id string, value []byte) error {
	return s(ctx, operation, id, value)
}

func (releaseSink) Lookup(context.Context, string) (string, bool, error) {
	return "", false, errDelegatedRelease
}

func (h *WorkerReleaseHost) Issue(ctx context.Context, requestedExpiry time.Time) (ReleaseCredentialReceipt, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	spec := h.credentialPlan()
	now := time.Now()
	expiry := requestedExpiry.UTC().Truncate(time.Second)
	if ctx == nil || ctx.Err() != nil || expiry.Before(now.Add(5*time.Minute)) ||
		requestedExpiry.After(now.Add(delegatedReleaseLifetime)) ||
		h.opts.ProviderShapeAccepted(ctx, spec) != nil ||
		h.opts.Identity.VerifyIndividualWorkersGroup(ctx, spec.AccountID, spec.PermissionGroupID) != nil ||
		h.opts.Identity.VerifyWorkerScriptTag(ctx, spec.AccountID, spec.Worker, spec.WorkerID) != nil {
		return ReleaseCredentialReceipt{}, errDelegatedRelease
	}

	upload, _ := h.binding(hostbridge.MockTimerUpload, "")
	activation, _ := h.binding(hostbridge.MockTimerActivate, "")
	up, upErr := h.CheckVersionAuthority(ctx, upload)
	active, activeErr := h.CheckVersionAuthority(ctx, activation)
	if upErr != nil || activeErr != nil || up.JournalID == active.JournalID {
		return ReleaseCredentialReceipt{}, errDelegatedRelease
	}

	var value []byte
	var tokenID string
	defer func() { clear(value) }()
	intent := h.credentialIntent("issue")
	_, err := h.store.DispatchChecked(intent, func() error {
		if _, err := h.store.Status(h.credentialIntent("revoke").OperationID); !errors.Is(err, journal.ErrNotFound) {
			return errDelegatedRelease
		}
		// Preserve the original deadline before dispatch. Admission proved
		// there is no previous issue record, so an orphan can be replaced.
		deadline, _ := expiry.MarshalJSON()
		return writeDelegatedReleaseMetadata(h.opts.JournalRoot, h.issuePath()+".deadline", deadline, true)
	}, func() (journal.Observation, error) {
		sink := releaseSink(func(ctx context.Context, operation, id string, token []byte) error {
			if ctx.Err() != nil || operation != intent.OperationID || !validIssueTokenID(id) ||
				tokenID != "" || len(token) < 1 || len(token) > issuedValueLimit {
				return errDelegatedRelease
			}
			metadata, _ := json.Marshal(issuedReleaseID{ID: id, ExpiresAt: expiry})
			if writeDelegatedReleaseMetadata(h.opts.JournalRoot, h.issuePath(), metadata, false) != nil {
				return errDelegatedRelease
			}
			tokenID, value = id, bytes.Clone(token)
			return nil
		})
		_, issueErr := h.opts.Issuer.IssueCloudflareWorkerToken(ctx, h.opts.AuthorizeIssue, spec.AccountID, spec.WorkerID,
			h.tokenName(), spec.PermissionGroupID, expiry, intent.OperationID, sink)
		if issueErr != nil || !validIssueTokenID(tokenID) ||
			h.opts.Identity.VerifyIssuedWorkerToken(ctx, spec.AccountID, tokenID, h.tokenName(), spec.PermissionGroupID, spec.WorkerID, expiry) != nil {
			return journal.Observation{}, errDelegatedRelease
		}
		return releaseProof(journal.Acknowledged, intent.OperationID, tokenID), nil
	})
	if err != nil {
		return ReleaseCredentialReceipt{}, errDelegatedRelease
	}
	h.value, h.issuedID, h.expiry = bytes.Clone(value), tokenID, expiry
	h.eraseTimer = time.AfterFunc(time.Until(expiry), func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.eraseValue()
	})
	return ReleaseCredentialReceipt{SubjectSHA256: h.opts.SubjectSHA256, VerifiedPlan: h.credentialPlan(), ExpiresAt: expiry.UnixMilli()}, nil
}

func releaseProof(state journal.State, parts ...string) journal.Observation {
	return journal.Observation{State: state, ProofDigest: sha256Hex([]byte(strings.Join(parts, "\x00")))}
}

func (h *WorkerReleaseHost) tokenID(ctx context.Context) (string, error) {
	var expiry time.Time
	deadline, err := ReadPrivateFile(filepath.Join(h.opts.JournalRoot, h.issuePath()+".deadline"), 64)
	if err != nil || json.Unmarshal(deadline, &expiry) != nil || expiry.IsZero() {
		return "", errDelegatedRelease
	}
	raw, err := ReadPrivateFile(filepath.Join(h.opts.JournalRoot, h.issuePath()), 256)
	if err == nil {
		var evidence issuedReleaseID
		if json.Unmarshal(raw, &evidence) != nil || !validIssueTokenID(evidence.ID) || !evidence.ExpiresAt.Equal(expiry) {
			return "", errDelegatedRelease
		}
		return evidence.ID, nil
	}
	id, err := h.opts.FindIssuedToken(ctx, h.credentialPlan(), h.tokenName(), expiry)
	if err != nil || !validIssueTokenID(id) {
		return "", errDelegatedRelease
	}
	return id, nil
}

// verifyCurrentCredential runs under the owner mutex and journal before
// consuming the version fence. Keep the independent read role separate from
// the issued Worker write credential.
func (h *WorkerReleaseHost) verifyCurrentCredential(ctx context.Context) error {
	spec := h.credentialPlan()
	if ctx.Err() != nil || len(h.value) == 0 || !validIssueTokenID(h.issuedID) || !h.expiry.After(time.Now()) ||
		h.opts.ProviderShapeAccepted(ctx, spec) != nil ||
		h.opts.Identity.VerifyIndividualWorkersGroup(ctx, spec.AccountID, spec.PermissionGroupID) != nil ||
		h.opts.Identity.VerifyWorkerScriptTag(ctx, spec.AccountID, spec.Worker, spec.WorkerID) != nil ||
		h.opts.Identity.VerifyIssuedWorkerToken(ctx, spec.AccountID, h.issuedID, h.tokenName(), spec.PermissionGroupID, spec.WorkerID, h.expiry) != nil {
		return errDelegatedRelease
	}
	return nil
}

func (h *WorkerReleaseHost) eraseValue() {
	if h.eraseTimer != nil {
		h.eraseTimer.Stop()
	}
	clear(h.value)
	h.value = nil
	h.issuedID = ""
}

func (h *WorkerReleaseHost) Revoke(ctx context.Context) (ReleaseRevocationReceipt, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.eraseValue()

	if ctx == nil || ctx.Err() != nil {
		return ReleaseRevocationReceipt{}, errDelegatedRelease
	}
	issue := h.credentialIntent("issue")
	revoke := h.credentialIntent("revoke")
	path := filepath.Join(h.opts.JournalRoot, revoke.OperationID+".metadata")
	verify := func(state journal.State, id string) (journal.Observation, error) {
		if h.opts.VerifyInactive(ctx, h.up.Target.AccountID, id) != nil {
			return journal.Observation{}, errDelegatedRelease
		}
		return releaseProof(state, revoke.OperationID, id), nil
	}
	neverIssued := releaseProof(journal.ObservedNoEffect, revoke.OperationID, "issuance-not-dispatched")
	issueNotDispatched := releaseProof(journal.ObservedNoEffect, issue.OperationID, "issuance-not-dispatched")
	lookupIssued := func() (string, error) {
		record, err := h.store.Status(issue.OperationID)
		if errors.Is(err, journal.ErrNotFound) {
			return "", nil
		}
		if err != nil || record.Intent != issue {
			return "", errDelegatedRelease
		}
		if record.State == journal.IntentWritten ||
			(record.State == journal.ObservedNoEffect && record.ProofDigest == issueNotDispatched.ProofDigest) {
			return "", nil
		}
		return h.tokenID(ctx)
	}
	var id string
	record, err := h.store.DispatchChecked(revoke, func() error {
		var err error
		id, err = lookupIssued()
		return err
	}, func() (journal.Observation, error) {
		if id == "" {
			// This journal tombstone prevents any later issuance for this
			// subject. A concurrent issuer cannot pass the same writer lock.
			return neverIssued, nil
		}
		if writeDelegatedReleaseMetadata(h.opts.JournalRoot, filepath.Base(path), []byte(id), false) != nil {
			return journal.Observation{}, errDelegatedRelease
		}
		if observed, err := verify(journal.ObservedNoEffect, id); err == nil {
			return observed, nil
		}
		if _, err := h.opts.Revoker.DeleteCloudflareAccountToken(ctx, h.opts.AuthorizeRevoke, h.up.Target.AccountID, id); err != nil {
			return journal.Observation{}, errDelegatedRelease
		}
		return verify(journal.Acknowledged, id)
	})
	readID := func() (string, error) {
		raw, err := ReadPrivateFile(path, issuedTokenIDSize)
		if err == nil && validIssueTokenID(string(raw)) {
			return string(raw), nil
		}
		// A crash before publishing the revoker checkpoint permits observing
		// the original issue identity only. Never dispatch a replacement DELETE.
		return lookupIssued()
	}
	if errors.Is(err, journal.ErrDuplicate) {
		record, err = h.store.Reconcile(revoke, func(prior journal.Record) (journal.Observation, error) {
			id, err := readID()
			if err != nil {
				return journal.Observation{}, journal.ErrUnknownEffect
			}
			if id == "" {
				return neverIssued, nil
			}
			if prior.State == journal.IntentWritten {
				return verify(journal.ObservedNoEffect, id)
			}
			return verify(journal.ObservedApplied, id)
		})
	}
	if err != nil || (record.State != journal.Acknowledged && record.State != journal.ObservedApplied && record.State != journal.ObservedNoEffect) {
		return ReleaseRevocationReceipt{}, errDelegatedRelease
	}
	_, err = h.store.Reconcile(issue, func(prior journal.Record) (journal.Observation, error) {
		if prior.State == journal.IntentWritten && record.ProofDigest == neverIssued.ProofDigest {
			return issueNotDispatched, nil
		}
		// Closing an ambiguous issuance requires independently observed
		// inactivity bound to that original exact token ID.
		id, err := readID()
		if err != nil || id == "" || h.opts.VerifyInactive(ctx, h.up.Target.AccountID, id) != nil {
			return journal.Observation{}, errDelegatedRelease
		}
		return releaseProof(journal.ObservedApplied, issue.OperationID, id), nil
	})
	if err != nil && !(errors.Is(err, journal.ErrNotFound) && record.ProofDigest == neverIssued.ProofDigest) {
		return ReleaseRevocationReceipt{}, errDelegatedRelease
	}
	return ReleaseRevocationReceipt{SubjectSHA256: h.opts.SubjectSHA256, VerifiedInactive: true}, nil
}

// ReleaseCredentialRequest is the private product's non-secret envelope. The
// host pins the subject and plan independently, including during cleanup.
type ReleaseCredentialRequest struct {
	SubjectSHA256 string                      `json:"subjectSha256"`
	Head          string                      `json:"head"`
	Plan          WorkerReleaseCredentialPlan `json:"plan"`
	ExpiresAt     int64                       `json:"expiresAt"`
}

func (h *WorkerReleaseHost) matchesCredentialRequest(q ReleaseCredentialRequest) bool {
	return q.SubjectSHA256 == h.opts.SubjectSHA256 && q.Head == h.up.SourceRevision && reflect.DeepEqual(q.Plan, h.credentialPlan())
}

func (h *WorkerReleaseHost) IssueReleaseCredential(ctx context.Context, q ReleaseCredentialRequest) (ReleaseCredentialReceipt, error) {
	if !h.matchesCredentialRequest(q) {
		return ReleaseCredentialReceipt{}, errDelegatedRelease
	}
	return h.Issue(ctx, time.UnixMilli(q.ExpiresAt))
}

func (h *WorkerReleaseHost) RevokeReleaseCredential(ctx context.Context, q ReleaseCredentialRequest) (ReleaseRevocationReceipt, error) {
	if !h.matchesCredentialRequest(q) {
		return ReleaseRevocationReceipt{}, errDelegatedRelease
	}
	// Expiry is deliberately not an admission condition for cleanup.
	return h.Revoke(ctx)
}
