package providers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/rotation"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

type stubD1Executor struct {
	calls int
	proof string
	err   error
}

func (s *stubD1Executor) CommitD1Projection(_ context.Context, _ cloudflare.D1RuntimeReleaseResource, _ cloudflare.D1FenceProjection) (string, error) {
	s.calls++
	return s.proof, s.err
}

func testD1Setup(t *testing.T, action, effect string) (CloudflareD1RuntimeRelease, effectgateway.Request, *stubD1Executor) {
	t.Helper()
	account := strings.Repeat("a", 32)
	res, err := cloudflare.NewPreviewD1RuntimeReleaseResource(
		account,
		"11111111-1111-4111-8111-111111111111",
		"22222222-2222-4222-8222-222222222222",
	)
	if err != nil {
		t.Fatalf("NewPreviewD1RuntimeReleaseResource error = %v", err)
	}
	op := cloudflare.D1StoreRuntimeReleaseOperation
	eventID := ""
	if action == hostbridge.ActionIssue {
		op = cloudflare.D1ActivateRuntimeReleaseOperation
		eventID = "evt-1"
	}
	targetDigest, err := res.TargetDigest(op)
	if err != nil {
		t.Fatalf("TargetDigest error = %v", err)
	}
	hex64 := strings.Repeat("b", 64)
	exec := &stubD1Executor{proof: strings.Repeat("c", 64)}
	old := rotation.Generation{Alias: "preview-d1", Kind: rotation.StaticServiceKey, Provider: "cloudflare", Target: "preview-d1-personal-analytics", Number: 1}
	next := old
	next.Number++
	plan, err := rotation.NewPreparationPlan(old, next, []rotation.Consumer{{ID: "runner", Required: true}})
	if err != nil {
		t.Fatalf("NewPreparationPlan error = %v", err)
	}
	proj := cloudflare.D1FenceProjection{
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
		Effect:         effect,
		EventID:        eventID,
		Reason:         "PILOT",
	}
	cfg := CloudflareD1RuntimeRelease{
		Plan:       plan,
		MutationID: "mut-d1-1",
		Resource:   res,
		Projection: proj,
		Executor:   exec,
		Authorize: func(context.Context, string, rotation.PreparationPlan) (rotation.PreparationGrant, error) {
			return rotation.PreparationGrant{
				PlanDigest:  plan.ID,
				GrantDigest: strings.Repeat("a", 64),
				ExpiresAt:   time.Now().Add(time.Minute),
			}, nil
		},
		Clock: func() time.Time { return time.UnixMilli(2000) },
	}
	req := effectgateway.Request{
		Provider:     "cloudflare",
		Action:       action,
		MutationID:   "mut-d1-1",
		PlanDigest:   plan.ID,
		TargetDigest: targetDigest,
	}
	return cfg, req, exec
}

func TestCloudflareD1RuntimeReleaseGateway(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	// Happy path: activate (ActionIssue).
	cfg, req, exec := testD1Setup(t, hostbridge.ActionIssue, "activate")
	act, err := cfg.ResolveD1RuntimeRelease(ctx, req)
	if err != nil {
		t.Fatalf("ResolveD1RuntimeRelease(issue) error = %v", err)
	}
	obs, err := act.Execute(ctx, func(context.Context) error { return nil })
	if err != nil || obs.State != journal.Acknowledged || exec.calls != 1 {
		t.Fatalf("Execute(issue) = (%+v, %v), calls=%d", obs, err, exec.calls)
	}

	// Mismatched effect/action must be rejected before execution.
	cfgBadEffect, reqBadEffect, execBad := testD1Setup(t, hostbridge.ActionStage, "activate")
	if _, err := cfgBadEffect.ResolveD1RuntimeRelease(ctx, reqBadEffect); !errors.Is(err, effectgateway.ErrAdmissionRejected) || execBad.calls != 0 {
		t.Fatalf("expected ErrAdmissionRejected for mismatched effect, got %v (calls=%d)", err, execBad.calls)
	}

	// Fence failure must prevent executor call.
	cfgFence, reqFence, execFence := testD1Setup(t, hostbridge.ActionStage, "store-revision")
	actFence, err := cfgFence.ResolveD1RuntimeRelease(ctx, reqFence)
	if err != nil {
		t.Fatalf("ResolveD1RuntimeRelease(stage) error = %v", err)
	}
	fenceErr := errors.New("fenced")
	if _, err := actFence.Execute(ctx, func(context.Context) error { return fenceErr }); !errors.Is(err, fenceErr) || execFence.calls != 0 {
		t.Fatalf("expected fenceErr on fence failure, got %v (calls=%d)", err, execFence.calls)
	}

	// Executor failure after fence entry must surface ErrUnknownEffect for reconciliation.
	cfgErr, reqErr, execErr := testD1Setup(t, hostbridge.ActionIssue, "activate")
	execErr.err = errors.New("d1 write timeout")
	actErr, err := cfgErr.ResolveD1RuntimeRelease(ctx, reqErr)
	if err != nil {
		t.Fatalf("ResolveD1RuntimeRelease error = %v", err)
	}
	if _, err := actErr.Execute(ctx, func(context.Context) error { return nil }); !errors.Is(err, journal.ErrUnknownEffect) || execErr.calls != 1 {
		t.Fatalf("expected journal.ErrUnknownEffect, got %v (calls=%d)", err, execErr.calls)
	}
}
