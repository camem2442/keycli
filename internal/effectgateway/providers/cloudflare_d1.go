package providers

import (
	"context"
	"regexp"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/rotation"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

var d1ReceiptDigestRe = regexp.MustCompile(`^[a-f0-9]{64}$`)

// D1ProjectionExecutor commits an already-admitted Preview D1 fence projection
// and returns the 64-hex receipt proof digest. Implementations must not mint
// authority or bypass hostbridge fencing.
type D1ProjectionExecutor interface {
	CommitD1Projection(ctx context.Context, resource cloudflare.D1RuntimeReleaseResource, projection cloudflare.D1FenceProjection) (proofDigest string, err error)
}

// CloudflareD1RuntimeRelease binds a Preview-only D1 resource, an admitted
// fence projection, and a host-authorized rotation plan to EffectGateway.
type CloudflareD1RuntimeRelease struct {
	Plan       rotation.PreparationPlan
	MutationID string
	Resource   cloudflare.D1RuntimeReleaseResource
	Projection cloudflare.D1FenceProjection
	Executor   D1ProjectionExecutor
	Authorize  rotation.AuthorizePreparation
	Clock      func() time.Time
}

func (c CloudflareD1RuntimeRelease) nowMs() int64 {
	if c.Clock != nil {
		return c.Clock().UnixMilli()
	}
	return time.Now().UnixMilli()
}

// ResolveD1RuntimeRelease validates the EffectGateway request against the
// Preview D1 resource and projection, then returns a fenced rotation action.
func (c CloudflareD1RuntimeRelease) ResolveD1RuntimeRelease(ctx context.Context, req effectgateway.Request) (effectgateway.RotationAction, error) {
	if req.Provider != "cloudflare" || c.Plan.Old.Provider != "cloudflare" ||
		req.PlanDigest != c.Plan.ID || c.MutationID != req.MutationID ||
		c.Executor == nil || c.Authorize == nil {
		return nil, effectgateway.ErrAdmissionRejected
	}
	if err := c.Resource.Validate(); err != nil {
		return nil, effectgateway.ErrAdmissionRejected
	}

	var operation, expectedEffect string
	switch req.Action {
	case hostbridge.ActionStage:
		operation = cloudflare.D1StoreRuntimeReleaseOperation
		expectedEffect = "store-revision"
	case hostbridge.ActionIssue:
		operation = cloudflare.D1ActivateRuntimeReleaseOperation
		expectedEffect = "activate"
	default:
		return nil, effectgateway.ErrAdmissionRejected
	}

	if c.Projection.Effect != expectedEffect {
		return nil, effectgateway.ErrAdmissionRejected
	}
	if err := c.Projection.Validate(c.nowMs()); err != nil {
		return nil, effectgateway.ErrAdmissionRejected
	}

	expectedTarget, err := c.Resource.TargetDigest(operation)
	if err != nil || req.TargetDigest != expectedTarget {
		return nil, effectgateway.ErrAdmissionRejected
	}

	return rotation.NewPrepareActionWithFence(ctx, req.MutationID, c.Plan, c.Authorize,
		func(ctx context.Context, _ rotation.PreparationPlan, fence func(context.Context) error) (journal.Observation, error) {
			if err := c.Projection.Validate(c.nowMs()); err != nil {
				return journal.Observation{}, rotation.ErrActionNotCurrent
			}
			if err := fence(ctx); err != nil {
				return journal.Observation{}, rotation.ErrActionNotCurrent
			}
			proofDigest, err := c.Executor.CommitD1Projection(ctx, c.Resource, c.Projection)
			if err != nil || !d1ReceiptDigestRe.MatchString(proofDigest) {
				return journal.Observation{}, journal.ErrUnknownEffect
			}
			return journal.Observation{State: journal.Acknowledged, ProofDigest: proofDigest}, nil
		})
}
