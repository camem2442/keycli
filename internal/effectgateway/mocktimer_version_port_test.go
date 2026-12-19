package effectgateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

const (
	portPrevID      = "11111111-1111-4111-8111-111111111111"
	portCandidateID = "22222222-2222-4222-8222-222222222222"
	portUnrelatedID = "44444444-4444-4444-8444-444444444444"
)

type mockTimerTestPlanBody struct {
	Schema                  string `json:"schema"`
	AccountID               string `json:"accountId"`
	WorkerName              string `json:"workerName"`
	Head                    string `json:"head"`
	Previous                string `json:"previous"`
	SourceFingerprint       string `json:"sourceFingerprint"`
	PreviousFingerprint     string `json:"previousFingerprint"`
	ArtifactsSHA256         string `json:"artifactsSha256"`
	ConfigSHA256            string `json:"configSha256"`
	PreviousArtifactsSHA256 string `json:"previousArtifactsSha256"`
	PreviousVersionID       string `json:"previousVersionId"`
	OperationID             string `json:"operationId"`
	Tag                     string `json:"tag"`
	Message                 string `json:"message"`
	PreviousTag             string `json:"previousTag"`
	PreviousMessage         string `json:"previousMessage"`
	TrafficPercent          int    `json:"trafficPercent"`
	DeployAuthorized        bool   `json:"deployAuthorized"`
}

func mockTimerPortPlanForWorker(t *testing.T, worker string) []byte {
	t.Helper()
	return mockTimerPortPlanFor(t, worker, portPrevID)
}

func mockTimerPortPlanFor(t *testing.T, worker, previousID string) []byte {
	t.Helper()
	body := mockTimerTestPlanBody{
		Schema: "mocktimer-worker-version-plan/v1", AccountID: mockTimerVersionAccount,
		WorkerName: worker, Head: strings.Repeat("a", 40), Previous: strings.Repeat("b", 40),
		SourceFingerprint: strings.Repeat("c", 64), PreviousFingerprint: strings.Repeat("d", 64),
		ArtifactsSHA256: strings.Repeat("e", 64), ConfigSHA256: strings.Repeat("f", 64),
		PreviousArtifactsSHA256: strings.Repeat("a", 64), PreviousVersionID: previousID,
		OperationID: "mt-fixture", Tag: strings.Repeat("a", 12),
		Message:         strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
		PreviousTag:     strings.Repeat("b", 12),
		PreviousMessage: strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
		TrafficPercent:  100, DeployAuthorized: false,
	}
	encodedBody, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(encodedBody)
	plan, err := json.Marshal(struct {
		mockTimerTestPlanBody
		PlanDigest string `json:"planDigest"`
	}{mockTimerTestPlanBody: body, PlanDigest: fmt.Sprintf("%x", sum)})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

func mockTimerPortPlan(t *testing.T) []byte {
	t.Helper()
	raw := mockTimerPortPlanForWorker(t, mockTimerVersionWorker)
	if !strings.Contains(string(raw), "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539") {
		t.Fatal("production plan digest changed")
	}
	return raw
}

type fakeMockTimerRead struct {
	worker                         string
	root                           string
	uploadMarker, deployMarker     string
	previousID, candidateID        string
	unrelatedID                    string
	previousTag, previousMessage   string
	candidateTag, candidateMessage string
	artifactCalls                  []string
	observeOverride                func(context.Context, string, string) (cloudflare.DeploymentSnapshot, error)
	getOverride                    func(context.Context, string, string, string) (cloudflare.VersionMetadata, error)
	artifactOverride               func(context.Context, string, string) (cloudflare.WorkerArtifactEvidence, error)
}

func (f *fakeMockTimerRead) expectedWorker() string {
	if f.worker != "" {
		return f.worker
	}
	return mockTimerVersionWorker
}

func (f *fakeMockTimerRead) Observe(ctx context.Context, accountID, worker string) (cloudflare.DeploymentSnapshot, error) {
	if f.observeOverride != nil {
		return f.observeOverride(ctx, accountID, worker)
	}
	if accountID != mockTimerVersionAccount || worker != f.expectedWorker() {
		return cloudflare.DeploymentSnapshot{}, errors.New("unexpected target")
	}
	active := f.previousID
	latest := []string{f.unrelatedID, f.previousID}
	if _, err := os.Stat(f.uploadMarker); err == nil {
		latest = append(latest, f.candidateID)
	}
	if _, err := os.Stat(f.deployMarker); err == nil {
		active = f.candidateID
	}
	return cloudflare.DeploymentSnapshot{
		AccountID: accountID, Worker: worker, DeploymentID: "99999999-9999-4999-8999-999999999999",
		Versions:         []cloudflare.VersionPercentage{{VersionID: active, Percentage: 100}},
		LatestVersionIDs: latest,
	}, nil
}

func (f *fakeMockTimerRead) GetVersion(ctx context.Context, accountID, worker, versionID string) (cloudflare.VersionMetadata, error) {
	if f.getOverride != nil {
		return f.getOverride(ctx, accountID, worker, versionID)
	}
	if accountID != mockTimerVersionAccount || worker != f.expectedWorker() {
		return cloudflare.VersionMetadata{}, errors.New("unexpected target")
	}
	switch versionID {
	case f.previousID:
		return cloudflare.VersionMetadata{ID: versionID, Tag: f.previousTag, Message: f.previousMessage,
			BindingNames: []string{"API_TOKEN"}}, nil
	case f.candidateID:
		return cloudflare.VersionMetadata{ID: versionID, Tag: f.candidateTag, Message: f.candidateMessage}, nil
	case f.unrelatedID:
		return cloudflare.VersionMetadata{ID: versionID, Tag: strings.Repeat("0", 12), Message: "other-version"}, nil
	default:
		return cloudflare.VersionMetadata{}, errors.New("unknown version")
	}
}

func (f *fakeMockTimerRead) validArtifact(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
	metadata, err := f.GetVersion(ctx, mockTimerVersionAccount, worker, versionID)
	if err != nil {
		return cloudflare.WorkerArtifactEvidence{}, err
	}
	snapshot, err := f.Observe(ctx, mockTimerVersionAccount, worker)
	if err != nil || len(snapshot.Versions) != 1 {
		return cloudflare.WorkerArtifactEvidence{}, errors.New("deployment unavailable")
	}
	return cloudflare.WorkerArtifactEvidence{
		AccountID: mockTimerVersionAccount, Worker: worker, VersionID: versionID,
		DeploymentID: snapshot.DeploymentID, ActiveVersionID: strings.ToLower(snapshot.Versions[0].VersionID),
		MainModule: "index.js", ModuleInventorySHA256: strings.Repeat("9", 64),
		Tag: metadata.Tag, Message: metadata.Message,
		TagPresent: metadata.Tag != "", MessagePresent: metadata.Message != "",
	}, nil
}

func (f *fakeMockTimerRead) ObserveMockTimerArtifact(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
	if f.artifactOverride != nil {
		return f.artifactOverride(ctx, worker, versionID)
	}
	f.artifactCalls = append(f.artifactCalls, versionID)
	return f.validArtifact(ctx, worker, versionID)
}

type fakeMockTimerVerifier struct {
	target                                     hostbridge.MockTimerTarget
	previousID, candidateID                    string
	previousArtifacts, candidateArtifacts, cfg string
	calls                                      []string
	fail                                       bool
	badDigest                                  bool
	unverified                                 bool
}

func (f *fakeMockTimerVerifier) Target() hostbridge.MockTimerTarget { return f.target }

func (f *fakeMockTimerVerifier) VerifyVersion(_ context.Context, metadata cloudflare.VersionMetadata, artifact cloudflare.WorkerArtifactEvidence) (string, string, bool, error) {
	f.calls = append(f.calls, metadata.ID)
	if f.fail {
		return "", "", false, errors.New("verification unavailable")
	}
	if f.unverified {
		return "", "", false, nil
	}
	switch metadata.ID {
	case f.previousID:
		if artifact.VersionID != f.previousID || artifact.Tag != metadata.Tag || artifact.Message != metadata.Message {
			return "", "", false, errors.New("artifact metadata mismatch")
		}
		if f.badDigest {
			return "not-a-digest", f.cfg, true, nil
		}
		return f.previousArtifacts, f.cfg, true, nil
	case f.candidateID:
		if artifact.VersionID != f.candidateID || artifact.Tag != metadata.Tag || artifact.Message != metadata.Message {
			return "", "", false, errors.New("artifact metadata mismatch")
		}
		return f.candidateArtifacts, f.cfg, true, nil
	default:
		return "", "", false, errors.New("unexpected verification target")
	}
}

type mockTimerPortEnv struct {
	root                       string
	options                    MockTimerVersionPortOptions
	read                       *fakeMockTimerRead
	verify                     *fakeMockTimerVerifier
	uploadMarker, deployMarker string
	argvPath                   string
}

func newMockTimerPortEnv(t *testing.T, uploadBody, deployBody string) *mockTimerPortEnv {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	uploadMarker := filepath.Join(root, "uploaded")
	deployMarker := filepath.Join(root, "deployed")
	argvPath := filepath.Join(root, "argv.txt")
	exe := filepath.Join(root, "wrangler")
	script := "#!/bin/sh\n" +
		"if [ \"$1\" = \"versions\" ] && [ \"$2\" = \"upload\" ]; then\n" +
		"  printf '%s\\n' \"$@\" > '" + argvPath + "'\n" +
		"  : > '" + uploadMarker + "'\n" +
		"  " + uploadBody + "\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"versions\" ] && [ \"$2\" = \"deploy\" ]; then\n" +
		"  printf '%s\\n' \"$@\" > '" + argvPath + "'\n" +
		"  : > '" + deployMarker + "'\n" +
		"  " + deployBody + "\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 9\n"
	if err := os.WriteFile(exe, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(root, "wrangler.json")
	if err := os.WriteFile(config, []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(exe)
	if err != nil {
		t.Fatal(err)
	}
	pin := fmt.Sprintf("%x", sha256.Sum256(raw))
	env := []string{
		"PATH=/usr/bin:/bin",
		"CLOUDFLARE_ACCOUNT_ID=" + mockTimerVersionAccount,
		"CLOUDFLARE_API_TOKEN=synthetic-token",
	}
	read := &fakeMockTimerRead{
		root: root, uploadMarker: uploadMarker, deployMarker: deployMarker,
		previousID: portPrevID, candidateID: portCandidateID, unrelatedID: portUnrelatedID,
		previousTag:      strings.Repeat("b", 12),
		previousMessage:  strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
		candidateTag:     strings.Repeat("a", 12),
		candidateMessage: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
	}
	verify := &fakeMockTimerVerifier{
		target:            hostbridge.MockTimerProductionTarget,
		previousID:        portPrevID,
		candidateID:       portCandidateID,
		previousArtifacts: strings.Repeat("a", 64), candidateArtifacts: strings.Repeat("e", 64),
		cfg: strings.Repeat("f", 64),
	}
	return &mockTimerPortEnv{
		root: root, uploadMarker: uploadMarker, deployMarker: deployMarker, argvPath: argvPath,
		read: read, verify: verify,
		options: MockTimerVersionPortOptions{
			Read: read, Verify: verify, WranglerPath: exe, ConfigPath: config,
			WorkDirectory: root, Env: env, WranglerSHA256: pin,
		},
	}
}

func (e *mockTimerPortEnv) port(t *testing.T) *CloudflareMockTimerVersionPort {
	t.Helper()
	port, err := NewCloudflareMockTimerVersionPort(mockTimerPortPlan(t), e.options)
	if err != nil {
		t.Fatal(err)
	}
	return port
}

func TestCloudflareMockTimerVersionPortConstructorRequiresPinsAndTrustedInputs(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	raw := mockTimerPortPlan(t)
	if _, err := NewCloudflareMockTimerVersionPort([]byte("{}"), env.options); err == nil {
		t.Fatal("invalid plan accepted")
	}
	for name, mutate := range map[string]func(*MockTimerVersionPortOptions){
		"nil read":   func(o *MockTimerVersionPortOptions) { o.Read = nil },
		"nil verify": func(o *MockTimerVersionPortOptions) { o.Verify = nil },
	} {
		t.Run(name, func(t *testing.T) {
			options := env.options
			mutate(&options)
			if _, err := NewCloudflareMockTimerVersionPort(raw, options); err == nil {
				t.Fatal("incomplete options accepted")
			}
		})
	}
	if _, err := NewCloudflareMockTimerVersionPort(raw, env.options); err != nil {
		t.Fatal(err)
	}
}

func TestCloudflareMockTimerVersionPortObserveBindsVerifiedMetadataOnly(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	port := env.port(t)
	raw := mockTimerPortPlan(t)
	review, err := hostbridge.ReviewMockTimerVersionPlan(raw, hostbridge.MockTimerUpload)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.AccountID != mockTimerVersionAccount || snapshot.WorkerName != mockTimerVersionWorker ||
		snapshot.ActiveVersionID != portPrevID || snapshot.TrafficPercent != 100 || len(snapshot.Versions) != 2 ||
		!versionSnapshotValid(snapshot, review) || !previousMatches(snapshot, review) {
		t.Fatalf("unexpected snapshot: %+v", snapshot)
	}
	unrelated, ok := findVersion(snapshot, portUnrelatedID)
	if !ok || unrelated.Tag != strings.Repeat("0", 12) || unrelated.ArtifactsSHA256 != "" || unrelated.ConfigSHA256 != "" {
		t.Fatalf("unrelated version gained synthesized digests: %+v", unrelated)
	}
	if strings.Join(env.verify.calls, ",") != portPrevID || strings.Join(env.read.artifactCalls, ",") != portPrevID {
		t.Fatalf("unexpected verification calls: %v %v", env.verify.calls, env.read.artifactCalls)
	}

	env.verify.calls = nil
	env.read.artifactCalls = nil
	if err := os.WriteFile(env.uploadMarker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	afterUpload, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	candidate, ok := findVersion(afterUpload, portCandidateID)
	if !ok || !candidateMatches(candidate, review) || len(afterUpload.Versions) != 3 {
		t.Fatalf("candidate not bound after upload: %+v", candidate)
	}
	if strings.Join(env.verify.calls, ",") != strings.Join([]string{portPrevID, portCandidateID}, ",") {
		t.Fatalf("unexpected verification calls: %v", env.verify.calls)
	}
	if err := os.WriteFile(env.deployMarker, nil, 0600); err != nil {
		t.Fatal(err)
	}
	afterDeploy, err := port.Observe(context.Background())
	if err != nil || afterDeploy.ActiveVersionID != portCandidateID || !versionSnapshotValid(afterDeploy, review) {
		t.Fatalf("unexpected active snapshot: %+v %v", afterDeploy, err)
	}
}

func TestCloudflareMockTimerVersionPortPinsR4RehearsalTarget(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	env.read.worker = hostbridge.MockTimerR4RehearsalWorkerName
	raw := mockTimerPortPlanForWorker(t, hostbridge.MockTimerR4RehearsalWorkerName)
	review, err := hostbridge.ReviewMockTimerVersionPlan(raw, hostbridge.MockTimerUpload)
	if err != nil {
		t.Fatal(err)
	}
	if review.Target != hostbridge.MockTimerR4RehearsalTarget ||
		review.Target.WorkerName != hostbridge.MockTimerR4RehearsalWorkerName ||
		review.Target.Origin != "https://mocktimer-r4-rehearsal.n7q4v8m2.workers.dev" ||
		review.Target.DatabaseID != "e84ea9e8-cd05-43f0-ba28-e00d928284d8" ||
		review.Target.Entry != "workers/src/r4-rehearsal-entry.ts" {
		t.Fatalf("unexpected R4 target review: %+v", review)
	}
	if _, err := NewCloudflareMockTimerVersionPort(raw, env.options); err == nil {
		t.Fatal("Production-bound verifier accepted for R4 rehearsal plan")
	}
	env.verify.target = hostbridge.MockTimerR4RehearsalTarget
	port, err := NewCloudflareMockTimerVersionPort(raw, env.options)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.AccountID != mockTimerVersionAccount || snapshot.WorkerName != hostbridge.MockTimerR4RehearsalWorkerName ||
		!versionSnapshotValid(snapshot, review) || !previousMatches(snapshot, review) {
		t.Fatalf("unexpected R4 snapshot: %+v", snapshot)
	}
	if err := port.UploadInactive(context.Background(), func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	argv, err := os.ReadFile(env.argvPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(argv), "--tag\n"+review.Tag+"\n") {
		t.Fatalf("unexpected R4 upload argv: %q", argv)
	}
}

func TestMockTimerPredecessorIdentityPolicyRejectsFallbacks(t *testing.T) {
	raw := mockTimerPortPlanForWorker(t, mockTimerVersionWorker)
	review, err := hostbridge.ReviewMockTimerVersionPlan(raw, hostbridge.MockTimerUpload)
	if err != nil {
		t.Fatal(err)
	}
	valid := MockTimerVersionSnapshot{
		AccountID: mockTimerVersionAccount, WorkerName: mockTimerVersionWorker,
		ActiveVersionID: portPrevID, TrafficPercent: 100,
		Versions: []MockTimerVersionMetadata{{
			ID: portPrevID, Tag: review.PreviousTag, Message: review.PreviousMessage,
			ArtifactsSHA256: review.PreviousArtifactsSHA256, ConfigSHA256: review.ConfigSHA256,
		}},
	}
	if !previousMatches(valid, review) {
		t.Fatal("complete predecessor identity refused")
	}
	cases := map[string]func(*hostbridge.MockTimerBindingReview, *MockTimerVersionSnapshot){
		"empty plan predecessor tag": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			p.PreviousTag = ""
		},
		"short plan predecessor message": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			p.PreviousMessage = "short"
		},
		"missing plan predecessor digest": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			p.PreviousArtifactsSHA256 = ""
		},
		"missing plan config digest": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			p.ConfigSHA256 = ""
		},
		"annotationless provider predecessor": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			s.Versions[0].Tag, s.Versions[0].Message = "", ""
		},
		"annotation mismatch": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			s.Versions[0].Tag = strings.Repeat("9", 12)
		},
		"unverified predecessor digest": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			s.Versions[0].ArtifactsSHA256 = ""
		},
		"wrong active predecessor": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			s.Versions[0].ID = portUnrelatedID
		},
		"split traffic": func(p *hostbridge.MockTimerBindingReview, s *MockTimerVersionSnapshot) {
			s.TrafficPercent = 99
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			p := review
			s := valid
			s.Versions = append([]MockTimerVersionMetadata(nil), valid.Versions...)
			mutate(&p, &s)
			if previousMatches(s, p) {
				t.Fatal("incomplete predecessor identity accepted")
			}
		})
	}
}

func TestCloudflareMockTimerVersionPortRefusesAnnotationlessHistoricR4Predecessor(t *testing.T) {
	const historicR4 = "0513aa39-7cd4-4529-bcc9-bc4d5cbda60b"
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	env.read.worker = hostbridge.MockTimerR4RehearsalWorkerName
	env.read.previousID = historicR4
	env.read.previousTag, env.read.previousMessage = "", ""
	env.verify.target = hostbridge.MockTimerR4RehearsalTarget
	env.verify.previousID = historicR4
	raw := mockTimerPortPlanFor(t, hostbridge.MockTimerR4RehearsalWorkerName, historicR4)
	port, err := NewCloudflareMockTimerVersionPort(raw, env.options)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := port.Observe(context.Background()); err == nil {
		t.Fatal("annotationless historic R4 predecessor accepted without fallback refusal")
	}
}

func TestCloudflareMockTimerVersionPortObserveFailsClosed(t *testing.T) {
	cases := map[string]func(*mockTimerPortEnv){
		"wrong worker": func(e *mockTimerPortEnv) {
			e.read.observeOverride = func(context.Context, string, string) (cloudflare.DeploymentSnapshot, error) {
				return cloudflare.DeploymentSnapshot{AccountID: mockTimerVersionAccount, Worker: "mocktimer-r4-rehearsal",
					Versions:         []cloudflare.VersionPercentage{{VersionID: portPrevID, Percentage: 100}},
					LatestVersionIDs: []string{portPrevID}}, nil
			}
		},
		"mixed traffic": func(e *mockTimerPortEnv) {
			e.read.observeOverride = func(context.Context, string, string) (cloudflare.DeploymentSnapshot, error) {
				return cloudflare.DeploymentSnapshot{AccountID: mockTimerVersionAccount, Worker: mockTimerVersionWorker,
					Versions: []cloudflare.VersionPercentage{{VersionID: portPrevID, Percentage: 50},
						{VersionID: portCandidateID, Percentage: 50}},
					LatestVersionIDs: []string{portPrevID, portCandidateID}}, nil
			}
		},
		"active missing from inventory": func(e *mockTimerPortEnv) {
			e.read.observeOverride = func(context.Context, string, string) (cloudflare.DeploymentSnapshot, error) {
				return cloudflare.DeploymentSnapshot{AccountID: mockTimerVersionAccount, Worker: mockTimerVersionWorker,
					Versions:         []cloudflare.VersionPercentage{{VersionID: portPrevID, Percentage: 100}},
					LatestVersionIDs: []string{portUnrelatedID}}, nil
			}
		},
		"version identity mismatch": func(e *mockTimerPortEnv) {
			e.read.getOverride = func(context.Context, string, string, string) (cloudflare.VersionMetadata, error) {
				return cloudflare.VersionMetadata{ID: portCandidateID, Tag: strings.Repeat("b", 12)}, nil
			}
		},
		"artifact annotation mismatch": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(_ context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				return cloudflare.WorkerArtifactEvidence{AccountID: mockTimerVersionAccount, Worker: worker,
					VersionID: versionID, Tag: strings.Repeat("b", 12), Message: "different"}, nil
			}
		},
		"artifact deployment drift": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.DeploymentID = "55555555-5555-4555-8555-555555555555"
				return artifact, err
			}
		},
		"artifact active drift": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.ActiveVersionID = portCandidateID
				return artifact, err
			}
		},
		"artifact account mismatch": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.AccountID = strings.Repeat("f", 32)
				return artifact, err
			}
		},
		"artifact worker mismatch": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.Worker = "mocktimer-r4-rehearsal"
				return artifact, err
			}
		},
		"artifact annotations absent": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.TagPresent, artifact.MessagePresent = false, false
				return artifact, err
			}
		},
		"artifact module digest malformed": func(e *mockTimerPortEnv) {
			e.read.artifactOverride = func(ctx context.Context, worker, versionID string) (cloudflare.WorkerArtifactEvidence, error) {
				artifact, err := e.read.validArtifact(ctx, worker, versionID)
				artifact.ModuleInventorySHA256 = "not-a-digest"
				return artifact, err
			}
		},
		"verifier failure":          func(e *mockTimerPortEnv) { e.verify.fail = true },
		"malformed verified digest": func(e *mockTimerPortEnv) { e.verify.badDigest = true },
	}
	for name, prepare := range cases {
		t.Run(name, func(t *testing.T) {
			env := newMockTimerPortEnv(t, "exit 0", "exit 0")
			prepare(env)
			port := env.port(t)
			if _, err := port.Observe(context.Background()); err == nil {
				t.Fatal("invalid provider evidence accepted")
			}
		})
	}
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	env.verify.unverified = true
	port := env.port(t)
	snapshot, err := port.Observe(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := findVersion(snapshot, portPrevID); !ok || v.ArtifactsSHA256 != "" || v.ConfigSHA256 != "" {
		t.Fatalf("unverified version gained digests: %+v", v)
	}
}

func TestCloudflareMockTimerVersionPortPinnedWriteGuard(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	port := env.port(t)
	guardCalls := 0
	err := port.UploadInactive(context.Background(), func(ctx context.Context) error {
		guardCalls++
		if _, hasDeadline := ctx.Deadline(); !hasDeadline {
			t.Fatal("start guard context is not bounded")
		}
		if _, statErr := os.Stat(env.uploadMarker); !os.IsNotExist(statErr) {
			t.Fatal("upload process started before guard")
		}
		return nil
	})
	if err != nil || guardCalls != 1 {
		t.Fatalf("upload: guards=%d err=%v", guardCalls, err)
	}
	argv, err := os.ReadFile(env.argvPath)
	if err != nil {
		t.Fatal(err)
	}
	review, err := hostbridge.ReviewMockTimerVersionPlan(mockTimerPortPlan(t), hostbridge.MockTimerUpload)
	if err != nil {
		t.Fatal(err)
	}
	wantUpload := strings.Join([]string{"versions", "upload", "--config", env.options.ConfigPath,
		"--tag", review.Tag, "--message", review.Message}, "\n") + "\n"
	if string(argv) != wantUpload {
		t.Fatalf("upload argv mismatch: %q", argv)
	}
	guardCalls = 0
	if err := port.ActivateExact(context.Background(), portCandidateID, func(ctx context.Context) error {
		guardCalls++
		if _, statErr := os.Stat(env.deployMarker); !os.IsNotExist(statErr) {
			t.Fatal("deploy process started before guard")
		}
		return nil
	}); err != nil || guardCalls != 1 {
		t.Fatalf("deploy: guards=%d err=%v", guardCalls, err)
	}
	argv, err = os.ReadFile(env.argvPath)
	if err != nil {
		t.Fatal(err)
	}
	wantDeploy := strings.Join([]string{"versions", "deploy", portCandidateID + "@100%", "--yes", "--config", env.options.ConfigPath}, "\n") + "\n"
	if string(argv) != wantDeploy {
		t.Fatalf("deploy argv mismatch: %q", argv)
	}
}

func TestCloudflareMockTimerVersionPortGuardAndOutcomeMapping(t *testing.T) {
	sentinel := errors.New("guard unavailable")
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	port := env.port(t)
	if err := port.UploadInactive(context.Background(), func(context.Context) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("guard error lost: %v", err)
	}
	if _, err := os.Stat(env.uploadMarker); !os.IsNotExist(err) {
		t.Fatal("process started after denied guard")
	}
	var rejection fenceRejection
	if err := port.UploadInactive(context.Background(), func(context.Context) error { return fenceRejection("DENIED") }); !errors.As(err, &rejection) || rejection != "DENIED" {
		t.Fatalf("fence rejection lost: %v", err)
	}
	if err := port.ActivateExact(context.Background(), portCandidateID, func(context.Context) error { return sentinel }); !errors.Is(err, sentinel) {
		t.Fatalf("deploy guard error lost: %v", err)
	}

	bad := newMockTimerPortEnv(t, "exit 0", "exit 0")
	bad.options.ConfigPath = filepath.Join(bad.root, "missing.json")
	badPort := bad.port(t)
	guardCalls := 0
	if err := badPort.UploadInactive(context.Background(), func(context.Context) error { guardCalls++; return nil }); !errors.Is(err, ErrMockTimerVersionNotAttempted) || guardCalls != 0 {
		t.Fatalf("invalid pin did not map to no attempt: %v guards=%d", err, guardCalls)
	}

	unknown := newMockTimerPortEnv(t, "exit 1", "exit 0")
	unknownPort := unknown.port(t)
	if err := unknownPort.UploadInactive(context.Background(), func(context.Context) error { return nil }); err == nil || errors.Is(err, ErrMockTimerVersionNotAttempted) {
		t.Fatalf("failed provider process must be unknown effect: %v", err)
	}
	unknownDeploy := newMockTimerPortEnv(t, "exit 0", "exit 1")
	unknownDeployPort := unknownDeploy.port(t)
	if err := unknownDeployPort.ActivateExact(context.Background(), portCandidateID, func(context.Context) error { return nil }); err == nil || errors.Is(err, ErrMockTimerVersionNotAttempted) {
		t.Fatalf("failed deploy process must be unknown effect: %v", err)
	}
}

func TestCloudflareMockTimerVersionPortThroughRealGateway(t *testing.T) {
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	raw := mockTimerPortPlan(t)
	port := env.port(t)
	executor, err := NewMockTimerVersionExecutor(raw, testGrant, strings.Repeat("4", 64), port)
	if err != nil {
		t.Fatal(err)
	}
	h := newHarness(t)
	h.gw.Provider = nil
	h.gw.MockTimerVersions = executor
	request := func(operation string, binding hostbridge.MockTimerBindingReview, grant string) Request {
		q := testRequest()
		if operation == hostbridge.MockTimerUpload {
			q.Action = hostbridge.ActionStage
		} else {
			q.Action = hostbridge.ActionIssue
		}
		q.Operation = operation
		q.MutationID = binding.MutationID
		q.TargetDigest = binding.TargetDigest
		q.PlanDigest = binding.PlanDigest
		q.GrantDigest = grant
		return q
	}
	upload := request(hostbridge.MockTimerUpload, executor.upload, executor.uploadGrant)
	activate := request(hostbridge.MockTimerActivate, executor.activation, executor.activationGrant)
	receipt, err := h.gw.Submit(context.Background(), Sign(upload, []byte(testKey)))
	if err != nil || receipt.Status != StatusApplied || receipt.ProviderCalls != 1 {
		t.Fatalf("upload: %+v %v", receipt, err)
	}
	if _, err := os.Stat(env.deployMarker); !os.IsNotExist(err) {
		t.Fatal("upload activated traffic")
	}
	receipt, err = h.gw.Submit(context.Background(), Sign(activate, []byte(testKey)))
	if err != nil || receipt.Status != StatusApplied || receipt.ProviderCalls != 1 {
		t.Fatalf("activate: %+v %v", receipt, err)
	}
	if _, err := os.Stat(env.deployMarker); err != nil {
		t.Fatalf("deploy marker missing: %v", err)
	}
}
