package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
)

type fixtureMockTimerVersionPort struct{}

func (*fixtureMockTimerVersionPort) Observe(context.Context) (effectgateway.MockTimerVersionSnapshot, error) {
	return effectgateway.MockTimerVersionSnapshot{}, errors.New("fixture port observe not expected")
}

func (*fixtureMockTimerVersionPort) UploadInactive(context.Context, func(context.Context) error) error {
	return errors.New("fixture port upload not expected")
}

func (*fixtureMockTimerVersionPort) ActivateExact(context.Context, string, func(context.Context) error) error {
	return errors.New("fixture port activate not expected")
}

type mockTimerProductFixture struct {
	dir, plan, planPath, productPath string
	authority                        effectgateway.LocalAuthority
	upload, activate, uploadGrant    string
}

func newMockTimerProductFixture(t *testing.T) *mockTimerProductFixture {
	t.Helper()
	tempBase, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp(tempBase, "kc")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	socket := func(name string) string {
		path := filepath.Join(dir, name)
		listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = listener.Close() })
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	admit, guarded := socket("a.sock"), socket("g.sock")
	raw, err := json.Marshal(map[string]any{
		"schema": "mocktimer-worker-version-plan/v1", "accountId": "a3f7ae5cc3a22033fa53964e935c413a",
		"workerName": "mocktimer-members-production", "head": strings.Repeat("a", 40), "previous": strings.Repeat("b", 40),
		"sourceFingerprint": strings.Repeat("c", 64), "previousFingerprint": strings.Repeat("d", 64),
		"artifactsSha256": strings.Repeat("e", 64), "configSha256": strings.Repeat("f", 64),
		"previousArtifactsSha256": strings.Repeat("a", 64), "previousVersionId": "11111111-1111-4111-8111-111111111111",
		"operationId": "mt-fixture", "tag": strings.Repeat("a", 12),
		"message":         strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
		"previousTag":     strings.Repeat("b", 12),
		"previousMessage": strings.Repeat("d", 12) + " artifacts:" + strings.Repeat("a", 12),
		"trafficPercent":  100, "deployAuthorized": false,
		"planDigest": "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539",
	})
	if err != nil {
		t.Fatal(err)
	}
	planPath := filepath.Join(dir, "plan.json")
	if err := os.WriteFile(planPath, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	up, err := hostbridge.ReviewMockTimerVersionPlan(raw, hostbridge.MockTimerUpload)
	if err != nil {
		t.Fatal(err)
	}
	ac, err := hostbridge.ReviewMockTimerVersionPlan(raw, hostbridge.MockTimerActivate)
	if err != nil {
		t.Fatal(err)
	}
	uploadGrant, activationGrant := strings.Repeat("c", 64), strings.Repeat("d", 64)
	canonical := "a3f7ae5cc3a22033fa53964e935c413a/mocktimer-members-production"
	registration := func(operation, mutation, providerOperation, grant string) map[string]any {
		return map[string]any{
			"goal_id": "goal", "mutation_id": mutation, "operation": operation,
			"writer_generation": 1, "owner": "owner", "session": "session",
			"provider": "cloudflare", "provider_operation": providerOperation,
			"canonical_target": canonical, "resource_digest": up.ResourceDigest,
			"plan_digest": up.PlanDigest, "grant_digest": grant,
		}
	}
	authorityPath := filepath.Join(dir, "authority.json")
	authorityRaw, err := json.Marshal(map[string]any{
		"v": 1, "socket_path": admit, "socket_uid": os.Geteuid(),
		"registrations": []any{
			registration("upload-worker-artifact", up.MutationID, hostbridge.MockTimerUpload, uploadGrant),
			registration("activate-worker-artifact", ac.MutationID, hostbridge.MockTimerActivate, activationGrant),
		},
		"guarded_execution": map[string]any{
			"socket_path": guarded, "socket_uid": os.Geteuid(), "socket_pid": os.Getpid(),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(authorityPath, authorityRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	authority, err := effectgateway.LoadLocalAuthority(authorityPath)
	if err != nil {
		t.Fatal(err)
	}
	product := map[string]any{
		"v": 1,
		"operations": []any{
			map[string]any{"goal_id": "goal", "mutation_id": up.MutationID},
			map[string]any{"goal_id": "goal", "mutation_id": ac.MutationID},
		},
		"mocktimer_version": map[string]any{
			"plan_file": planPath, "upload_grant_digest": uploadGrant,
			"activation_grant_digest": activationGrant,
		},
	}
	productRaw, err := json.Marshal(product)
	if err != nil {
		t.Fatal(err)
	}
	productPath := filepath.Join(dir, "product.json")
	if err := os.WriteFile(productPath, productRaw, 0o600); err != nil {
		t.Fatal(err)
	}
	return &mockTimerProductFixture{
		dir: dir, plan: string(raw), planPath: planPath, productPath: productPath,
		authority: authority, upload: up.MutationID, activate: ac.MutationID, uploadGrant: uploadGrant,
	}
}

func (f *mockTimerProductFixture) productConfig() map[string]any {
	return map[string]any{
		"v": 1,
		"operations": []any{
			map[string]any{"goal_id": "goal", "mutation_id": f.upload},
			map[string]any{"goal_id": "goal", "mutation_id": f.activate},
		},
		"mocktimer_version": map[string]any{
			"plan_file": f.planPath, "upload_grant_digest": f.uploadGrant,
			"activation_grant_digest": strings.Repeat("d", 64),
		},
	}
}

func writeProductConfig(t *testing.T, dir string, value any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "product-"+strings.NewReplacer("/", "_", " ", "_").Replace(t.Name())+".json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func fixturePortFactory() ProductOption {
	return WithMockTimerVersionPort(func([]byte) (effectgateway.MockTimerVersionPort, error) {
		return &fixtureMockTimerVersionPort{}, nil
	})
}

func TestLoadProductEnrollsMockTimerVersionsWithHostPort(t *testing.T) {
	f := newMockTimerProductFixture(t)
	var supplied []byte
	factory := func(plan []byte) (effectgateway.MockTimerVersionPort, error) {
		supplied = append([]byte(nil), plan...)
		return &fixtureMockTimerVersionPort{}, nil
	}
	product, err := loadProduct(f.productPath, f.authority, WithMockTimerVersionPort(factory))
	if err != nil {
		t.Fatal(err)
	}
	if product.MockTimerVersions() == nil || string(supplied) != f.plan {
		t.Fatal("mocktimer executor not enrolled from host port")
	}
	review, ok := product.MockTimerVersionReview()
	if !ok || review.UploadMutationID != f.upload || review.ActivationMutationID != f.activate ||
		review.GoalID != "goal" || review.WriterOwner != "owner" || review.WriterSession != "session" ||
		review.PlanDigest != "171818d52b56a8d91ae3ddabe01a5f13dc1edf91aa02e3119ef3f669e337d539" {
		t.Fatalf("unexpected enrollment review: %+v ok=%t", review, ok)
	}
	if _, err := product.ResolveRotation(context.Background(), effectgateway.Request{
		GoalID: "goal", MutationID: f.upload,
	}); !errors.Is(err, effectgateway.ErrAdmissionRejected) {
		t.Fatalf("mocktimer operation resolved as rotation: %v", err)
	}
}

func TestLoadProductMockTimerEnrollmentFailsClosed(t *testing.T) {
	f := newMockTimerProductFixture(t)
	configWith := func(mutate func(map[string]any)) map[string]any {
		value := f.productConfig()
		mutate(value)
		return value
	}
	cases := map[string]struct {
		config  map[string]any
		options []ProductOption
	}{
		"missing host port": {config: f.productConfig()},
		"missing config section": {
			config:  configWith(func(c map[string]any) { delete(c, "mocktimer_version") }),
			options: []ProductOption{fixturePortFactory()},
		},
		"rotation field mixed in": {
			config:  configWith(func(c map[string]any) { c["issuer_file"] = "/nonexistent" }),
			options: []ProductOption{fixturePortFactory()},
		},
		"extra mocktimer field": {
			config: configWith(func(c map[string]any) {
				c["mocktimer_version"].(map[string]any)["unexpected"] = "value"
			}),
			options: []ProductOption{fixturePortFactory()},
		},
		"wrong grant digest": {
			config: configWith(func(c map[string]any) {
				c["mocktimer_version"].(map[string]any)["activation_grant_digest"] = strings.Repeat("9", 64)
			}),
			options: []ProductOption{fixturePortFactory()},
		},
		"operation has extra field": {
			config: configWith(func(c map[string]any) {
				c["operations"] = []any{
					map[string]any{"goal_id": "goal", "mutation_id": f.upload, "extra": "x"},
					map[string]any{"goal_id": "goal", "mutation_id": f.activate},
				}
			}),
			options: []ProductOption{fixturePortFactory()},
		},
		"operations duplicate mutation": {
			config: configWith(func(c map[string]any) {
				op := map[string]any{"goal_id": "goal", "mutation_id": f.upload}
				c["operations"] = []any{op, op}
			}),
			options: []ProductOption{fixturePortFactory()},
		},
		"host factory error": {
			config: f.productConfig(),
			options: []ProductOption{WithMockTimerVersionPort(func([]byte) (effectgateway.MockTimerVersionPort, error) {
				return nil, errors.New("unavailable")
			})},
		},
		"host factory nil port": {
			config: f.productConfig(),
			options: []ProductOption{WithMockTimerVersionPort(func([]byte) (effectgateway.MockTimerVersionPort, error) {
				return nil, nil
			})},
		},
		"nil option": {config: f.productConfig(), options: []ProductOption{nil}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			path := writeProductConfig(t, f.dir, tc.config)
			if _, err := loadProduct(path, f.authority, tc.options...); err == nil {
				t.Fatal("invalid mocktimer product enrollment accepted")
			}
		})
	}
	if _, err := loadProduct(f.productPath, f.authority, fixturePortFactory()); err != nil {
		t.Fatal(err)
	}
}
