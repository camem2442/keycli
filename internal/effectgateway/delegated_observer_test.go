//go:build darwin || linux

package effectgateway

import (
	"context"
	"errors"
	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
	"testing"
	"time"
)

type fixedReleaseReader struct {
	*fakeMockTimerRead
	deployment cloudflare.MockTimerDeployment
}

func (r *fixedReleaseReader) ObserveMockTimerProduction(context.Context) (cloudflare.MockTimerDeployment, error) {
	return r.deployment, nil
}

func TestDelegatedReleaseFixedObserver(t *testing.T) {
	h, _ := newWorkerReleaseFixture(t)
	opts := h.opts
	opts.Observe = nil
	opts.PreviousDeploymentID = "99999999-9999-4999-8999-999999999999"
	ctx := context.Background()
	r := &fixedReleaseReader{fakeMockTimerRead: &fakeMockTimerRead{previousID: h.up.PreviousVersionID, previousTag: h.up.PreviousTag,
		previousMessage: h.up.PreviousMessage, unrelatedID: portUnrelatedID},
		deployment: cloudflare.MockTimerDeployment{AccountID: h.up.Target.AccountID, WorkerName: opts.Worker,
			DeploymentID: opts.PreviousDeploymentID, ActiveVersionID: h.up.PreviousVersionID, TrafficPercent: 100, ObservedAt: time.Now()}}
	v := &fakeMockTimerVerifier{target: h.up.Target, previousID: h.up.PreviousVersionID, previousArtifacts: h.up.PreviousArtifactsSHA256, cfg: h.up.ConfigSHA256}
	release, err := NewDelegatedRelease(opts, r, v)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := release.ObserveDeployment(ctx); err != nil {
		t.Fatal(err)
	}
	q := ReleaseUploadLookup{Head: h.up.SourceRevision, SubjectSHA256: opts.SubjectSHA256, PlanDigest: h.up.PlanDigest}
	got, err := release.ObserveWorkerVersions(ctx, q)
	if err != nil || got.UploadReceipt != nil || got.DeploymentID != opts.PreviousDeploymentID || len(got.Active) != 1 || got.Active[0].ID != h.up.PreviousVersionID {
		t.Fatalf("baseline: %+v %v", got, err)
	}
	r.deployment.DeploymentID = portUnrelatedID
	if _, err := release.ObserveDeployment(ctx); err == nil {
		t.Fatal("same version under a different deployment accepted")
	}
	if _, err := release.ObserveWorkerVersions(ctx, q); err == nil {
		t.Fatal("deployment drift during inventory admitted")
	}
	r.deployment.DeploymentID = opts.PreviousDeploymentID
	v.unverified = true
	if _, err := release.ObserveWorkerVersions(ctx, q); err == nil {
		t.Fatal("labels alone admitted predecessor")
	}
	v.unverified = false
	q.VersionID = portCandidateID
	if _, err := release.ObserveWorkerVersions(ctx, q); err == nil {
		t.Fatal("missing custody admitted")
	}
}

func TestDelegatedReleaseRechecksCredentialAndDeployment(t *testing.T) {
	for _, scenario := range []string{"policy", "deployment", "recovery"} {
		t.Run(scenario, func(t *testing.T) {
			h, f := newWorkerReleaseFixture(t)
			ctx := context.Background()
			if _, err := h.Issue(ctx, time.Now().Add(10*time.Minute)); err != nil {
				t.Fatal(err)
			}
			up := releaseReservation(t, h, hostbridge.MockTimerUpload, "")
			switch scenario {
			case "policy":
				h.opts.ProviderShapeAccepted = func(context.Context, WorkerReleaseCredentialPlan) error { return errors.New("withdrawn") }
			case "deployment":
				f.snapshot.DeploymentID = portUnrelatedID
			case "recovery":
				f.loseUpload = true
			}
			if _, err := h.ConsumeReservedVersionEffect(ctx, up); err == nil {
				t.Fatal("unexpected success")
			}
			if scenario != "recovery" {
				if len(f.calls) != 0 || len(f.consumed) != 0 {
					t.Fatal("drift reached dispatch")
				}
				return
			}
			restart, err := newWorkerReleaseHost(h.opts)
			if err != nil {
				t.Fatal(err)
			}
			result, err := restart.RecoverVersionEffect(ctx, up.ReleaseEffectBinding)
			if err != nil || result.State != "POSTACT" || len(f.calls) != 1 {
				t.Fatalf("recovery: %+v %v", result, err)
			}
			q := ReleaseUploadLookup{Head: h.up.SourceRevision, SubjectSHA256: h.opts.SubjectSHA256, PlanDigest: h.up.PlanDigest, VersionID: portCandidateID}
			got, err := restart.ObserveWorkerVersions(ctx, q)
			if err != nil || got.UploadReceipt == nil || got.UploadReceipt.JournalID != up.JournalID || got.UploadReceipt.VersionID != q.VersionID {
				t.Fatalf("receipt: %+v %v", got, err)
			}
			bad := up.ReleaseEffectBinding
			bad.Holder = "foreign"
			if _, err := restart.RecoverVersionEffect(ctx, bad); err == nil {
				t.Fatal("foreign holder accepted")
			}
		})
	}
}
