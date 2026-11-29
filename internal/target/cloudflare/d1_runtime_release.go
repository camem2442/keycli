package cloudflare

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"

	"github.com/camem2442/keycli/internal/hostbridge"
)

const (
	D1StoreRuntimeReleaseOperation    = "store-runtime-release-revision"
	D1ActivateRuntimeReleaseOperation = "activate-runtime-release-revision"
	d1PreviewEnvironment              = "preview"
	d1PersonalAnalyticsFeature        = "personal-analytics"
	d1RuntimeReleaseSchema            = "runtime-release-v1"
	d1ApprovalSubjectSchema           = "runtime-release-approval-subject-v1"
	d1Capability                      = "personal-progress-v1"
)

var (
	ErrD1ResourceInvalid        = errors.New("invalid cloudflare d1 runtime release resource")
	ErrD1ProductionCollision    = errors.New("preview d1 database collides with production database")
	ErrD1ProjectionInvalid      = errors.New("invalid cloudflare d1 fence projection")
	ErrD1OperationNotRegistered = errors.New("d1 runtime release operation is not registered")

	d1AccountRe  = regexp.MustCompile(`^[a-f0-9]{32}$`)
	d1UUIDRe     = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	d1Hex64Re    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	d1SafeIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)
	d1EffectsSet = map[string]struct{}{
		"store-revision": {},
		"activate":       {},
	}
	d1ReasonsSet = map[string]struct{}{
		"PILOT":         {},
		"EMERGENCY_OFF": {},
		"RECOVERY":      {},
	}
)

// D1RuntimeReleaseResource binds a Preview-only Cloudflare D1 database for
// MockTimer runtime release disclosure without sharing production authority.
type D1RuntimeReleaseResource struct {
	Provider    string `json:"provider"`
	AccountID   string `json:"account_id"`
	DatabaseID  string `json:"database_id"`
	Environment string `json:"environment"`
	Feature     string `json:"feature"`
}

// NewPreviewD1RuntimeReleaseResource validates Preview vs Production separation
// and returns the canonical Preview D1 resource descriptor.
func NewPreviewD1RuntimeReleaseResource(accountID, previewDBID, productionDBID string) (D1RuntimeReleaseResource, error) {
	if !d1AccountRe.MatchString(accountID) || !d1UUIDRe.MatchString(previewDBID) || !d1UUIDRe.MatchString(productionDBID) {
		return D1RuntimeReleaseResource{}, ErrD1ResourceInvalid
	}
	if previewDBID == productionDBID {
		return D1RuntimeReleaseResource{}, ErrD1ProductionCollision
	}
	return D1RuntimeReleaseResource{
		Provider:    "cloudflare",
		AccountID:   accountID,
		DatabaseID:  previewDBID,
		Environment: d1PreviewEnvironment,
		Feature:     d1PersonalAnalyticsFeature,
	}, nil
}

// Validate checks that the resource is strictly scoped to Preview personal-analytics.
func (r D1RuntimeReleaseResource) Validate() error {
	if r.Provider != "cloudflare" ||
		!d1AccountRe.MatchString(r.AccountID) ||
		!d1UUIDRe.MatchString(r.DatabaseID) ||
		r.Environment != d1PreviewEnvironment ||
		r.Feature != d1PersonalAnalyticsFeature {
		return ErrD1ResourceInvalid
	}
	return nil
}

// ResourceDigest returns the canonical SHA-256 hex digest matching
// workspace-infra's keycli_gateway_authority._resource_digest.
func (r D1RuntimeReleaseResource) ResourceDigest() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	// Sorted-key compact JSON matches Python json.dumps(..., sort_keys=True, separators=(",", ":")).
	encoded, err := json.Marshal(struct {
		AccountID   string `json:"account_id"`
		DatabaseID  string `json:"database_id"`
		Environment string `json:"environment"`
		Feature     string `json:"feature"`
		Provider    string `json:"provider"`
	}{
		AccountID:   r.AccountID,
		DatabaseID:  r.DatabaseID,
		Environment: r.Environment,
		Feature:     r.Feature,
		Provider:    r.Provider,
	})
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(encoded)
	return hex.EncodeToString(sum[:]), nil
}

// CanonicalTarget returns the canonical target string shared with workspace-infra.
func (r D1RuntimeReleaseResource) CanonicalTarget() (string, error) {
	if err := r.Validate(); err != nil {
		return "", err
	}
	return strings.Join([]string{r.AccountID, r.DatabaseID, r.Environment, r.Feature}, "/"), nil
}

// TargetDigest computes the operation-specific hostbridge TargetDigest.
func (r D1RuntimeReleaseResource) TargetDigest(operation string) (string, error) {
	if operation != D1StoreRuntimeReleaseOperation && operation != D1ActivateRuntimeReleaseOperation {
		return "", ErrD1OperationNotRegistered
	}
	if _, mutating, err := hostbridge.ClassifyOperation("cloudflare", operation); err != nil || !mutating {
		return "", ErrD1OperationNotRegistered
	}
	target, err := r.CanonicalTarget()
	if err != nil {
		return "", err
	}
	return hostbridge.TargetDigest("cloudflare", operation, target), nil
}

// D1FenceProjection represents an already-admitted Grant/Claim/Journal projection
// ready to be written into runtime_release_effect_fence and
// runtime_release_effect_reservation. It never issues authority on its own.
type D1FenceProjection struct {
	ResourceRef           string
	RequestID             string
	Generation            int64
	Fence                 string
	GrantID               string
	ClaimID               string
	JournalID             string
	SubjectSHA256         string
	ApprovalSHA256        string
	ExpectedEventID       string
	ExpectedPayloadSHA256 string
	Revision              string
	PayloadSHA256         string
	ValidFromMs           int64
	ExpiresAtMs           int64
	DeadlineMs            int64
	Effect                string
	EventID               string
	Reason                string
	RecoveryEventID       string
}

// Validate checks every invariant enforced by runtime-release-effect-fence-v1.sql
// before any D1 write is attempted.
func (p D1FenceProjection) Validate(nowMs int64) error {
	if !d1SafeIDRe.MatchString(p.ResourceRef) ||
		!d1SafeIDRe.MatchString(p.RequestID) ||
		p.Generation <= 0 ||
		!d1SafeIDRe.MatchString(p.Fence) ||
		!d1SafeIDRe.MatchString(p.GrantID) ||
		!d1SafeIDRe.MatchString(p.ClaimID) ||
		!d1SafeIDRe.MatchString(p.JournalID) ||
		!d1Hex64Re.MatchString(p.SubjectSHA256) ||
		!d1Hex64Re.MatchString(p.ApprovalSHA256) ||
		!d1SafeIDRe.MatchString(p.Revision) ||
		!d1Hex64Re.MatchString(p.PayloadSHA256) {
		return ErrD1ProjectionInvalid
	}
	if _, ok := d1EffectsSet[p.Effect]; !ok {
		return ErrD1ProjectionInvalid
	}
	if _, ok := d1ReasonsSet[p.Reason]; !ok {
		return ErrD1ProjectionInvalid
	}
	if p.ValidFromMs <= 0 || p.ExpiresAtMs <= p.ValidFromMs || p.DeadlineMs <= 0 || p.DeadlineMs > p.ExpiresAtMs || nowMs >= p.DeadlineMs {
		return ErrD1ProjectionInvalid
	}
	if (p.ExpectedEventID == "") != (p.ExpectedPayloadSHA256 == "") {
		return ErrD1ProjectionInvalid
	}
	if p.ExpectedEventID != "" && (!d1SafeIDRe.MatchString(p.ExpectedEventID) || !d1Hex64Re.MatchString(p.ExpectedPayloadSHA256)) {
		return ErrD1ProjectionInvalid
	}
	switch p.Effect {
	case "store-revision":
		if p.EventID != "" {
			return ErrD1ProjectionInvalid
		}
	case "activate":
		if !d1SafeIDRe.MatchString(p.EventID) || p.EventID == p.RequestID || p.EventID == p.ExpectedEventID {
			return ErrD1ProjectionInvalid
		}
	}
	if p.Reason == "RECOVERY" {
		if p.Effect != "activate" || !d1SafeIDRe.MatchString(p.RecoveryEventID) || p.RecoveryEventID == p.ExpectedEventID || p.RecoveryEventID == p.EventID {
			return ErrD1ProjectionInvalid
		}
	} else if p.RecoveryEventID != "" {
		return ErrD1ProjectionInvalid
	}
	return nil
}
