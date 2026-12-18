package cloudflare

import (
	"errors"
	"strings"
	"testing"
)

func TestD1RuntimeReleaseResourceAndTargets(t *testing.T) {
	t.Parallel()

	accountID := strings.Repeat("a", 32)
	previewDB := "11111111-1111-4111-8111-111111111111"
	prodDB := "22222222-2222-4222-8222-222222222222"

	if _, err := NewPreviewD1RuntimeReleaseResource(accountID, previewDB, previewDB); !errors.Is(err, ErrD1ProductionCollision) {
		t.Fatalf("expected ErrD1ProductionCollision, got %v", err)
	}

	res, err := NewPreviewD1RuntimeReleaseResource(accountID, previewDB, prodDB)
	if err != nil {
		t.Fatalf("NewPreviewD1RuntimeReleaseResource error = %v", err)
	}

	resDigest, err := res.ResourceDigest()
	if err != nil || len(resDigest) != 64 {
		t.Fatalf("ResourceDigest() = (%q, %v)", resDigest, err)
	}

	storeTarget, err := res.TargetDigest(D1StoreRuntimeReleaseOperation)
	if err != nil || len(storeTarget) != 64 {
		t.Fatalf("TargetDigest(store) = (%q, %v)", storeTarget, err)
	}
	activateTarget, err := res.TargetDigest(D1ActivateRuntimeReleaseOperation)
	if err != nil || len(activateTarget) != 64 {
		t.Fatalf("TargetDigest(activate) = (%q, %v)", activateTarget, err)
	}
	if storeTarget == activateTarget || storeTarget == resDigest || activateTarget == resDigest {
		t.Fatalf("expected distinct digests: res=%s store=%s activate=%s", resDigest, storeTarget, activateTarget)
	}
	// Cross-language parity with workspace-infra keycli_gateway_authority.
	if resDigest != "835165d37c99b733e3e8a4e94422dc3c5e1508390a38af955648b585ae4cf6fd" ||
		storeTarget != "bf0d4b806fef210e062d8fe030f63bd8d6e074f03e8f53d89fbe141cf2baf323" ||
		activateTarget != "47949c9a098fe797c4f2fd97ffc10eb8bf7c7a70df0b09f03ce7b6f338e5fef3" {
		t.Fatalf("digest parity mismatch: res=%s store=%s activate=%s", resDigest, storeTarget, activateTarget)
	}

	badEnv := res
	badEnv.Environment = "production"
	if err := badEnv.Validate(); !errors.Is(err, ErrD1ResourceInvalid) {
		t.Fatalf("expected ErrD1ResourceInvalid for production env, got %v", err)
	}
}

func TestD1FenceProjectionValidation(t *testing.T) {
	t.Parallel()

	hex64 := strings.Repeat("b", 64)
	valid := D1FenceProjection{
		ResourceRef:    "preview-d1-personal-analytics",
		RequestID:      "req-1",
		Generation:     1,
		Fence:          "fence-1",
		GrantID:        "grant-1",
		ClaimID:        "claim-1",
		JournalID:      "journal-1",
		SubjectSHA256:  hex64,
		ApprovalSHA256: hex64,
		Revision:       "rev-1",
		PayloadSHA256:  hex64,
		ValidFromMs:    1000,
		ExpiresAtMs:    5000,
		DeadlineMs:     4000,
		Effect:         "activate",
		EventID:        "evt-1",
		Reason:         "PILOT",
	}
	if err := valid.Validate(2000); err != nil {
		t.Fatalf("valid projection failed: %v", err)
	}

	// Expired deadline must fail closed.
	if err := valid.Validate(4000); !errors.Is(err, ErrD1ProjectionInvalid) {
		t.Fatalf("expected ErrD1ProjectionInvalid at deadline, got %v", err)
	}

	// Store-revision cannot carry event_id.
	badStore := valid
	badStore.Effect = "store-revision"
	if err := badStore.Validate(2000); !errors.Is(err, ErrD1ProjectionInvalid) {
		t.Fatalf("expected ErrD1ProjectionInvalid for store-revision with event_id, got %v", err)
	}
}
