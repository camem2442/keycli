package effectgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

func originalModules(seed string) []cloudflare.WorkerModuleEvidence {
	return []cloudflare.WorkerModuleEvidence{
		{Name: "index.js", ContentType: "application/javascript+module", Size: 123, SHA256: strings.Repeat(seed, 64)},
		{Name: "assets/worker.js", ContentType: "application/javascript+module", Size: 45, SHA256: strings.Repeat(seed, 64)},
	}
}

func originalInventoryDigest(modules []cloudflare.WorkerModuleEvidence) string {
	ordered := append([]cloudflare.WorkerModuleEvidence(nil), modules...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Name < ordered[j].Name })
	raw, _ := json.Marshal(ordered)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func originalArtifact(t *testing.T, metadata cloudflare.VersionMetadata, modules []cloudflare.WorkerModuleEvidence) cloudflare.WorkerArtifactEvidence {
	t.Helper()
	return cloudflare.WorkerArtifactEvidence{
		AccountID: mockTimerVersionAccount, Worker: mockTimerVersionWorker, VersionID: metadata.ID,
		DeploymentID: "99999999-9999-4999-8999-999999999999", ActiveVersionID: portPrevID,
		MainModule: "index.js", ModuleInventorySHA256: originalInventoryDigest(modules),
		Modules: modules, Tag: metadata.Tag, Message: metadata.Message,
		TagPresent: metadata.Tag != "", MessagePresent: metadata.Message != "",
	}
}

func planOriginals() []MockTimerVersionOriginal {
	previousModules := originalModules("1")
	candidateModules := originalModules("2")
	return []MockTimerVersionOriginal{
		{
			Target: hostbridge.MockTimerProductionTarget,
			Tag:    strings.Repeat("b", 12), Message: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
			MainModule: "index.js", Modules: previousModules,
			ArtifactsSHA256: strings.Repeat("a", 64), ConfigSHA256: strings.Repeat("f", 64),
		},
		{
			Target: hostbridge.MockTimerProductionTarget,
			Tag:    strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
			MainModule: "index.js", Modules: candidateModules,
			ArtifactsSHA256: strings.Repeat("e", 64), ConfigSHA256: strings.Repeat("f", 64),
		},
	}
}

func TestNewOriginalMockTimerVersionVerifierRejectsIncompleteOriginals(t *testing.T) {
	valid := planOriginals()
	if _, err := NewOriginalMockTimerVersionVerifier(nil); err == nil {
		t.Fatal("empty original set accepted")
	}
	mutations := map[string]func([]MockTimerVersionOriginal){
		"empty tag":        func(o []MockTimerVersionOriginal) { o[0].Tag = "" },
		"bad tag":          func(o []MockTimerVersionOriginal) { o[0].Tag = "XYZ" },
		"bad message":      func(o []MockTimerVersionOriginal) { o[0].Message = "different" },
		"bad artifacts":    func(o []MockTimerVersionOriginal) { o[0].ArtifactsSHA256 = "not-a-digest" },
		"bad config":       func(o []MockTimerVersionOriginal) { o[0].ConfigSHA256 = "not-a-digest" },
		"empty modules":    func(o []MockTimerVersionOriginal) { o[0].Modules = nil },
		"missing main":     func(o []MockTimerVersionOriginal) { o[0].MainModule = "missing.js" },
		"invalid module":   func(o []MockTimerVersionOriginal) { o[0].Modules[0].Name = "../escape.js" },
		"duplicate module": func(o []MockTimerVersionOriginal) { o[0].Modules[1].Name = o[0].Modules[0].Name },
		"duplicate pair":   func(o []MockTimerVersionOriginal) { o[1].Tag, o[1].Message = o[0].Tag, o[0].Message },
		"missing target":   func(o []MockTimerVersionOriginal) { o[0].Target = hostbridge.MockTimerTarget{} },
		"unknown target": func(o []MockTimerVersionOriginal) {
			o[0].Target = hostbridge.MockTimerTarget{AccountID: mockTimerVersionAccount, WorkerName: "unreviewed-worker"}
		},
		"aliased target": func(o []MockTimerVersionOriginal) {
			o[0].Target.Origin = "https://alias.invalid"
		},
		"mixed targets": func(o []MockTimerVersionOriginal) {
			o[1].Target = hostbridge.MockTimerR4RehearsalTarget
		},
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			originals := append([]MockTimerVersionOriginal(nil), valid...)
			originals[0].Modules = append([]cloudflare.WorkerModuleEvidence(nil), valid[0].Modules...)
			mutate(originals)
			if _, err := NewOriginalMockTimerVersionVerifier(originals); err == nil {
				t.Fatal("invalid original accepted")
			}
		})
	}
	if _, err := NewOriginalMockTimerVersionVerifier(valid); err != nil {
		t.Fatal(err)
	}
}

func TestOriginalMockTimerVersionVerifierBindsReviewedTarget(t *testing.T) {
	verifier, err := NewOriginalMockTimerVersionVerifier(planOriginals())
	if err != nil {
		t.Fatal(err)
	}
	if verifier.Target() != hostbridge.MockTimerProductionTarget {
		t.Fatalf("unexpected verifier target: %+v", verifier.Target())
	}
	metadata := cloudflare.VersionMetadata{ID: portCandidateID,
		Tag: strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12)}
	for name, mutate := range map[string]func(*cloudflare.WorkerArtifactEvidence){
		"worker":  func(a *cloudflare.WorkerArtifactEvidence) { a.Worker = hostbridge.MockTimerR4RehearsalWorkerName },
		"account": func(a *cloudflare.WorkerArtifactEvidence) { a.AccountID = strings.Repeat("f", 32) },
	} {
		t.Run(name, func(t *testing.T) {
			artifact := originalArtifact(t, metadata, originalModules("2"))
			mutate(&artifact)
			if _, _, verified, err := verifier.VerifyVersion(context.Background(), metadata, artifact); err == nil || verified {
				t.Fatalf("cross-target artifact accepted: verified=%t err=%v", verified, err)
			}
		})
	}
	r4Originals := planOriginals()
	for i := range r4Originals {
		r4Originals[i].Target = hostbridge.MockTimerR4RehearsalTarget
	}
	r4Verifier, err := NewOriginalMockTimerVersionVerifier(r4Originals)
	if err != nil || r4Verifier.Target() != hostbridge.MockTimerR4RehearsalTarget {
		t.Fatalf("R4-bound verifier rejected: %+v %v", r4Verifier, err)
	}
	r4Artifact := originalArtifact(t, metadata, originalModules("2"))
	r4Artifact.Worker = hostbridge.MockTimerR4RehearsalWorkerName
	if _, _, verified, err := r4Verifier.VerifyVersion(context.Background(), metadata, r4Artifact); err != nil || !verified {
		t.Fatalf("R4-bound verifier did not verify R4 artifact: verified=%t err=%v", verified, err)
	}
	if _, _, verified, err := r4Verifier.VerifyVersion(context.Background(), metadata, originalArtifact(t, metadata, originalModules("2"))); err == nil || verified {
		t.Fatalf("Production artifact accepted by R4-bound verifier: verified=%t err=%v", verified, err)
	}
}

func TestOriginalMockTimerVersionVerifierBindsRoleOriginals(t *testing.T) {
	verifier, err := NewOriginalMockTimerVersionVerifier(planOriginals())
	if err != nil {
		t.Fatal(err)
	}
	previousMetadata := cloudflare.VersionMetadata{ID: portPrevID,
		Tag: strings.Repeat("b", 12), Message: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12)}
	candidateMetadata := cloudflare.VersionMetadata{ID: portCandidateID,
		Tag: strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12)}
	for name, tc := range map[string]struct {
		metadata cloudflare.VersionMetadata
		artifact cloudflare.WorkerArtifactEvidence
		want     string
	}{
		"previous":  {previousMetadata, originalArtifact(t, previousMetadata, originalModules("1")), strings.Repeat("a", 64)},
		"candidate": {candidateMetadata, originalArtifact(t, candidateMetadata, originalModules("2")), strings.Repeat("e", 64)},
	} {
		t.Run(name, func(t *testing.T) {
			artifacts, config, verified, err := verifier.VerifyVersion(context.Background(), tc.metadata, tc.artifact)
			if err != nil || !verified || artifacts != tc.want || config != strings.Repeat("f", 64) {
				t.Fatalf("verified=%t artifacts=%q config=%q err=%v", verified, artifacts, config, err)
			}
		})
	}

	unknown := candidateMetadata
	unknown.Tag = strings.Repeat("9", 12)
	unknown.Message = strings.Repeat("8", 12) + " artifacts:" + strings.Repeat("7", 12)
	artifacts, config, verified, err := verifier.VerifyVersion(context.Background(), unknown,
		originalArtifact(t, unknown, originalModules("2")))
	if err != nil || verified || artifacts != "" || config != "" {
		t.Fatalf("unknown original must stay unbound: %q %q %t %v", artifacts, config, verified, err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, verified, err := verifier.VerifyVersion(ctx, candidateMetadata,
		originalArtifact(t, candidateMetadata, originalModules("2"))); err == nil || verified {
		t.Fatal("canceled context verified")
	}
}

func TestOriginalMockTimerVersionVerifierFailsClosedOnEvidenceMismatch(t *testing.T) {
	verifier, err := NewOriginalMockTimerVersionVerifier(planOriginals())
	if err != nil {
		t.Fatal(err)
	}
	metadata := cloudflare.VersionMetadata{ID: portCandidateID,
		Tag: strings.Repeat("a", 12), Message: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12)}
	validArtifact := originalArtifact(t, metadata, originalModules("2"))
	cases := map[string]func(*cloudflare.VersionMetadata, *cloudflare.WorkerArtifactEvidence){
		"malformed version id": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			m.ID, a.VersionID = "not-a-uuid", "not-a-uuid"
		},
		"metadata artifact id": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) { a.VersionID = portPrevID },
		"tag presence":         func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) { a.TagPresent = false },
		"message presence":     func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) { a.MessagePresent = false },
		"empty metadata tag":   func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) { m.Tag, a.Tag = "", "" },
		"empty metadata message": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			m.Message, a.Message = "", ""
		},
		"artifact tag mismatch": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			a.Tag = strings.Repeat("b", 12)
		},
		"artifact message": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			a.Message = strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12)
		},
		"wrong main module": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			a.MainModule = "assets/worker.js"
		},
		"module bytes mismatch": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			a.Modules = originalModules("3")
			a.ModuleInventorySHA256 = originalInventoryDigest(a.Modules)
		},
		"module inventory stale": func(m *cloudflare.VersionMetadata, a *cloudflare.WorkerArtifactEvidence) {
			a.ModuleInventorySHA256 = strings.Repeat("0", 64)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			metadata, artifact := metadata, validArtifact
			artifact.Modules = append([]cloudflare.WorkerModuleEvidence(nil), validArtifact.Modules...)
			mutate(&metadata, &artifact)
			if _, _, verified, err := verifier.VerifyVersion(context.Background(), metadata, artifact); err == nil || verified {
				t.Fatalf("mismatch accepted: verified=%t err=%v", verified, err)
			}
		})
	}
}

func TestCloudflareMockTimerVersionPortWithOriginalVerifier(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	verifier, err := NewOriginalMockTimerVersionVerifier(planOriginals())
	if err != nil {
		t.Fatal(err)
	}
	env.options.Verify = verifier
	env.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
		metadata, err := env.read.GetVersion(ctx, mockTimerVersionAccount, worker, versionID)
		if err != nil {
			return cloudflare.WorkerArtifactEvidence{}, err
		}
		snapshot, err := env.read.Observe(ctx, mockTimerVersionAccount, worker)
		if err != nil || len(snapshot.Versions) != 1 {
			return cloudflare.WorkerArtifactEvidence{}, errors.New("deployment unavailable")
		}
		seed := "1"
		if versionID == portCandidateID {
			seed = "2"
		}
		artifact := originalArtifact(t, metadata, originalModules(seed))
		artifact.DeploymentID = snapshot.DeploymentID
		artifact.ActiveVersionID = strings.ToLower(snapshot.Versions[0].VersionID)
		return artifact, nil
	}
	port := env.port(t)
	snapshot, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	previous, ok := findVersion(snapshot, portPrevID)
	if !ok || previous.ArtifactsSHA256 != strings.Repeat("a", 64) || previous.ConfigSHA256 != strings.Repeat("f", 64) {
		t.Fatalf("previous not bound from protected original: %+v", previous)
	}
	if err := os.WriteFile(env.uploadMarker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	afterUpload, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	candidate, ok := findVersion(afterUpload, portCandidateID)
	if !ok || candidate.ArtifactsSHA256 != strings.Repeat("e", 64) || candidate.ConfigSHA256 != strings.Repeat("f", 64) {
		t.Fatalf("candidate not bound from protected original: %+v", candidate)
	}
}

func TestCloudflareMockTimerVersionPortRejectsOriginalMismatch(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	verifier, err := NewOriginalMockTimerVersionVerifier(planOriginals())
	if err != nil {
		t.Fatal(err)
	}
	env.options.Verify = verifier
	env.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
		metadata, err := env.read.GetVersion(ctx, mockTimerVersionAccount, worker, versionID)
		if err != nil {
			return cloudflare.WorkerArtifactEvidence{}, err
		}
		snapshot, err := env.read.Observe(ctx, mockTimerVersionAccount, worker)
		if err != nil || len(snapshot.Versions) != 1 {
			return cloudflare.WorkerArtifactEvidence{}, errors.New("deployment unavailable")
		}
		artifact := originalArtifact(t, metadata, originalModules("3"))
		artifact.DeploymentID = snapshot.DeploymentID
		artifact.ActiveVersionID = strings.ToLower(snapshot.Versions[0].VersionID)
		return artifact, nil
	}
	port := env.port(t)
	if _, err := port.Observe(context.Background()); err == nil {
		t.Fatal("mismatched provider modules accepted against protected original")
	}
}

func TestCloudflareMockTimerVersionPortBindsVerifiedDigestsToPlanRole(t *testing.T) {
	for name, mutate := range map[string]func(*mockTimerPortEnv){
		"artifacts": func(e *mockTimerPortEnv) { e.verify.previousArtifacts = strings.Repeat("1", 64) },
		"config":    func(e *mockTimerPortEnv) { e.verify.cfg = strings.Repeat("1", 64) },
	} {
		t.Run("previous "+name, func(t *testing.T) {
			env := newMockTimerPortEnv(t, "exit 0", "exit 0")
			mutate(env)
			if _, err := env.port(t).Observe(context.Background()); err == nil {
				t.Fatal("arbitrary verified digest accepted for previous role")
			}
		})
	}
	t.Run("candidate artifacts", func(t *testing.T) {
		env := newMockTimerPortEnv(t, "exit 0", "exit 0")
		if err := os.WriteFile(env.uploadMarker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		env.verify.candidateArtifacts = strings.Repeat("1", 64)
		if _, err := env.port(t).Observe(context.Background()); err == nil {
			t.Fatal("arbitrary verified digest accepted for candidate role")
		}
	})
	t.Run("candidate config", func(t *testing.T) {
		env := newMockTimerPortEnv(t, "exit 0", "exit 0")
		if err := os.WriteFile(env.uploadMarker, nil, 0600); err != nil {
			t.Fatal(err)
		}
		env.options.Verify = candidateConfigMismatchVerifier{}
		if _, err := env.port(t).Observe(context.Background()); err == nil {
			t.Fatal("mismatched verified config accepted for candidate role")
		}
	})
}

type candidateConfigMismatchVerifier struct{}

func (candidateConfigMismatchVerifier) Target() hostbridge.MockTimerTarget {
	return hostbridge.MockTimerProductionTarget
}

func (candidateConfigMismatchVerifier) VerifyVersion(_ context.Context,
	metadata cloudflare.VersionMetadata, artifact cloudflare.WorkerArtifactEvidence) (string, string, bool, error) {
	if metadata.ID == portCandidateID {
		return strings.Repeat("e", 64), strings.Repeat("1", 64), true, nil
	}
	return strings.Repeat("a", 64), strings.Repeat("f", 64), true, nil
}
