package effectgateway

// Host-owned registration check for the MockTimer worker version path. This
// validates an already loaded LocalAuthority registry against one exact plan;
// it does not register an operation, open the Product loader or authorize
// execution.

import (
	"errors"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
)

var ErrMockTimerVersionEnrollmentInvalid = errors.New("invalid MockTimer version authority enrollment")

// MockTimerVersionEnrollmentReview describes the exact host registrations
// found for one plan. It is a review result, not a RegisteredOperation, grant
// or execution decision.
type MockTimerVersionEnrollmentReview struct {
	PlanDigest                 string
	ResourceDigest             string
	UploadMutationID           string
	ActivationMutationID       string
	UploadOperationID          string
	ActivationOperationID      string
	UploadTargetDigest         string
	ActivationTargetDigest     string
	UploadGrantDigest          string
	ActivationGrantDigest      string
	GoalID                     string
	WriterGeneration           int64
	WriterOwner, WriterSession string
}

// ValidateMockTimerVersionEnrollment checks that the loaded LocalAuthority
// registry contains exactly one upload and one activation registration for
// this plan, that both share the single Worker resource with distinct targets
// and mutation identities, and that no other registration targets that Worker
// resource or either version target. It never authorizes or mutates state.
func ValidateMockTimerVersionEnrollment(plan []byte, uploadGrant, activationGrant string, authority LocalAuthority) (MockTimerVersionEnrollmentReview, error) {
	var result MockTimerVersionEnrollmentReview
	up, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerUpload)
	if err != nil {
		return result, err
	}
	ac, err := hostbridge.ReviewMockTimerVersionPlan(plan, hostbridge.MockTimerActivate)
	if err != nil {
		return result, err
	}
	if authority.Registry == nil || authority.Admitter == nil ||
		!journal.ValidDigest(uploadGrant) || !journal.ValidDigest(activationGrant) ||
		uploadGrant == activationGrant ||
		up.PlanDigest != ac.PlanDigest || up.ResourceDigest != ac.ResourceDigest ||
		up.TargetDigest == ac.TargetDigest || up.MutationID == ac.MutationID ||
		up.CanRegister || up.AuthorizesExecution || ac.CanRegister || ac.AuthorizesExecution {
		return result, ErrMockTimerVersionEnrollmentInvalid
	}
	registrations := authority.RegisteredOperations()
	if len(registrations) == 0 {
		return result, ErrMockTimerVersionEnrollmentInvalid
	}
	uploadIndex, activationIndex := -1, -1
	for i, reg := range registrations {
		if reg.Identity.MutationID == up.MutationID {
			if uploadIndex >= 0 {
				return result, ErrMockTimerVersionEnrollmentInvalid
			}
			uploadIndex = i
		}
		if reg.Identity.MutationID == ac.MutationID {
			if activationIndex >= 0 {
				return result, ErrMockTimerVersionEnrollmentInvalid
			}
			activationIndex = i
		}
	}
	if uploadIndex < 0 || activationIndex < 0 || uploadIndex == activationIndex {
		return result, ErrMockTimerVersionEnrollmentInvalid
	}
	upload, activation := registrations[uploadIndex], registrations[activationIndex]
	canonicalTarget := mockTimerVersionAccount + "/" + mockTimerVersionWorker
	for i, reg := range registrations {
		target := reg.Binding().TargetDigest
		if reg.ResourceDigest == up.ResourceDigest || target == up.TargetDigest || target == ac.TargetDigest {
			if i != uploadIndex && i != activationIndex {
				return result, ErrMockTimerVersionEnrollmentInvalid
			}
		}
	}
	if !validMockTimerRegistration(upload, up, uploadGrant, hostbridge.MockTimerUpload, canonicalTarget) ||
		!validMockTimerRegistration(activation, ac, activationGrant, hostbridge.MockTimerActivate, canonicalTarget) ||
		upload.Identity.GoalID != activation.Identity.GoalID ||
		upload.Identity.WriterGeneration != activation.Identity.WriterGeneration ||
		upload.Identity.WriterOwner != activation.Identity.WriterOwner ||
		upload.Identity.WriterSession != activation.Identity.WriterSession ||
		upload.Identity.OperationID == activation.Identity.OperationID ||
		upload.ResourceDigest != activation.ResourceDigest ||
		upload.Binding().TargetDigest == activation.Binding().TargetDigest {
		return result, ErrMockTimerVersionEnrollmentInvalid
	}
	return MockTimerVersionEnrollmentReview{
		PlanDigest: up.PlanDigest, ResourceDigest: upload.ResourceDigest,
		UploadMutationID: upload.Identity.MutationID, ActivationMutationID: activation.Identity.MutationID,
		UploadOperationID: upload.Identity.OperationID, ActivationOperationID: activation.Identity.OperationID,
		UploadTargetDigest: upload.Binding().TargetDigest, ActivationTargetDigest: activation.Binding().TargetDigest,
		UploadGrantDigest: upload.GrantDigest, ActivationGrantDigest: activation.GrantDigest,
		GoalID: upload.Identity.GoalID, WriterGeneration: upload.Identity.WriterGeneration,
		WriterOwner: upload.Identity.WriterOwner, WriterSession: upload.Identity.WriterSession,
	}, nil
}

func validMockTimerRegistration(reg RegisteredOperation, review hostbridge.MockTimerBindingReview, grant, operation, canonicalTarget string) bool {
	binding := reg.Binding()
	return reg.Provider == "cloudflare" && reg.ProviderOperation == operation &&
		reg.CanonicalTarget == canonicalTarget &&
		reg.ResourceDigest == review.ResourceDigest && reg.PlanDigest == review.PlanDigest &&
		reg.GrantDigest == grant && binding.Valid() &&
		reg.Identity.MutationID == review.MutationID &&
		reg.Identity.OperationID != "" &&
		binding.Provider == "cloudflare" && binding.TargetDigest == review.TargetDigest &&
		binding.ResourceDigest == review.ResourceDigest && binding.PlanDigest == review.PlanDigest &&
		binding.GrantDigest == grant
}
