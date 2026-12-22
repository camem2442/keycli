package providers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
)

func delegatedHostTempDir(t *testing.T, prefix string) string {
	t.Helper()
	base := os.TempDir()
	if runtime.GOOS == "darwin" {
		base = "/private/tmp"
	}
	dir, err := os.MkdirTemp(base, prefix)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func delegatedTestHex(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func writeDelegatedTestFile(t *testing.T, path, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func writeDelegatedTestTree(t *testing.T, root string, files map[string]string) {
	t.Helper()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]bool{root: true}
	for name, content := range files {
		parts := strings.Split(name, "/")
		for i := 1; i < len(parts); i++ {
			dir := filepath.Join(root, filepath.Join(parts[:i]...))
			if !dirs[dir] {
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				dirs[dir] = true
			}
		}
		writeDelegatedTestFile(t, filepath.Join(root, filepath.FromSlash(name)), content, 0o600)
	}
}

type delegatedHostFixture struct {
	dir        string
	configPath string
	config     map[string]any
	plan       []byte
	workerID   string
	groupID    string
	subject    string
}

const delegatedTestConfigRaw = `{"name":"mocktimer-members-production","account_id":"a3f7ae5cc3a22033fa53964e935c413a","main":"workers/src/index.ts","compatibility_date":"2025-01-03","compatibility_flags":["nodejs_compat"],"workers_dev":false,"triggers":{"crons":["5 15 * * *","10 0 * * *"]},"services":[{"binding":"LEGACY_SHARES","service":"mocktimer-legacy-shares"}],"assets":{"directory":"./dist","binding":"ASSETS","html_handling":"none","not_found_handling":"404-page","run_worker_first":true},"observability":{"enabled":false,"logs":{"enabled":false,"invocation_logs":false}},"vars":{"ENVIRONMENT":"production","CLERK_JWT_KEY":"-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A\n-----END PUBLIC KEY-----\n","LEGACY_ROUTING":"on"},"d1_databases":[{"binding":"DB","database_name":"mocktimer-members-db","database_id":"6532bb21-3675-4b0d-b1c3-14f072998c76","migrations_dir":"workers/migrations-members"}]}`

func newDelegatedHostFixture(t *testing.T) *delegatedHostFixture {
	t.Helper()
	base := delegatedHostTempDir(t, "relhost-")
	dir := filepath.Join(base, "host")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	journalRoot := filepath.Join(dir, "journal")
	coordinatorRoot := filepath.Join(dir, "coordinator")
	moduleRoot := filepath.Join(dir, "modules")
	assetRoot := filepath.Join(dir, "dist")
	for _, root := range []string{journalRoot, coordinatorRoot} {
		if err := os.Mkdir(root, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	revision := strings.Repeat("a", 40)
	fingerprint := strings.Repeat("c", 64)
	subject := strings.Repeat("f", 64)
	workerID := "3edd0e2ad86c43aa9a258cf9c897b3e9"
	groupID := "7e79ec33834341f28dd431ab73884400"
	modules := map[string]string{
		"index.js":         "export default {fetch(){return new Response('ok')}}",
		"assets/worker.js": "export const worker = 1;",
	}
	assets := map[string]string{
		".assetsignore":     "# comment\n_redirects\n_headers\n*.map\n",
		"_headers":          "/assets/*\n  Cache-Control: public\n",
		"_redirects":        "/old /new 301\n",
		"index.html":        "<!doctype html><title>MockTimer</title>",
		"assets/app.js":     "console.log('app')",
		"assets/app.js.map": "{}",
	}
	writeDelegatedTestTree(t, moduleRoot, modules)
	writeDelegatedTestTree(t, assetRoot, assets)

	var moduleEntries []map[string]any
	moduleNames := make([]string, 0, len(modules))
	for name := range modules {
		moduleNames = append(moduleNames, name)
	}
	// Sort for deterministic manifest order.
	for i := 0; i < len(moduleNames); i++ {
		for j := i + 1; j < len(moduleNames); j++ {
			if moduleNames[j] < moduleNames[i] {
				moduleNames[i], moduleNames[j] = moduleNames[j], moduleNames[i]
			}
		}
	}
	for _, name := range moduleNames {
		content := modules[name]
		moduleEntries = append(moduleEntries, map[string]any{
			"name": name, "content_type": "application/javascript+module",
			"size": len(content), "sha256": delegatedTestHex([]byte(content)),
		})
	}
	fileNames := make([]string, 0, len(assets))
	for name := range assets {
		fileNames = append(fileNames, name)
	}
	for i := 0; i < len(fileNames); i++ {
		for j := i + 1; j < len(fileNames); j++ {
			if fileNames[j] < fileNames[i] {
				fileNames[i], fileNames[j] = fileNames[j], fileNames[i]
			}
		}
	}
	var filesDigest strings.Builder
	filesDigest.WriteByte('{')
	filesRaw := make(map[string]string, len(fileNames))
	for i, name := range fileNames {
		if i > 0 {
			filesDigest.WriteByte(',')
		}
		digest := delegatedTestHex([]byte(assets[name]))
		filesRaw[name] = digest
		filesDigest.WriteString(fmt.Sprintf("%q:%q", name, digest))
	}
	filesDigest.WriteByte('}')
	artifacts := delegatedTestHex([]byte(filesDigest.String()))
	configDigest := delegatedTestHex([]byte(delegatedTestConfigRaw))
	profile := strings.Repeat("9", 64)
	filesJSON, err := json.Marshal(filesRaw)
	if err != nil {
		t.Fatal(err)
	}
	receiptRaw := fmt.Sprintf(`{"kind":"members-production-build-v1","sourceRevision":%q,"sourceFingerprint":%q,"sourceDirty":false,"profileSha256":%q,"configSha256":%q,"artifactsSha256":%q,"files":%s}`,
		revision, fingerprint, profile, configDigest, artifacts, filesJSON)
	receiptSHA := delegatedTestHex([]byte(receiptRaw))
	manifestRaw, err := json.Marshal(map[string]any{
		"v": 1, "account_id": hostbridge.MockTimerAccountID, "worker_name": hostbridge.MockTimerProductionWorkerName,
		"source_revision": revision, "build_receipt_sha256": receiptSHA,
		"profile_sha256": profile, "config_sha256": configDigest, "artifacts_sha256": artifacts,
		"main_module": "index.js", "modules": moduleEntries,
	})
	if err != nil {
		t.Fatal(err)
	}
	configFile := filepath.Join(dir, "wrangler.json")
	receiptFile := filepath.Join(dir, "receipt.json")
	manifestFile := filepath.Join(dir, "modules.json")
	custodyFile := filepath.Join(dir, "custody.json")
	writeDelegatedTestFile(t, configFile, delegatedTestConfigRaw, 0o600)
	writeDelegatedTestFile(t, receiptFile, receiptRaw, 0o600)
	writeDelegatedTestFile(t, manifestFile, string(manifestRaw), 0o600)
	custodyRaw, err := json.Marshal(map[string]any{"v": 1, "originals": []map[string]any{{
		"receipt_file": receiptFile, "receipt_sha256": receiptSHA,
		"config_file": configFile, "config_sha256": configDigest, "config_root": base,
		"module_manifest_file": manifestFile, "module_manifest_sha256": delegatedTestHex(manifestRaw),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	writeDelegatedTestFile(t, custodyFile, string(custodyRaw), 0o600)
	previousRevision := strings.Repeat("b", 40)
	previousFingerprint := strings.Repeat("d", 64)
	previousArtifacts := strings.Repeat("e", 64)
	planBody := fmt.Sprintf(`{"schema":"mocktimer-worker-version-plan/v1","accountId":"%s","workerName":"%s","head":"%s","previous":"%s","sourceFingerprint":"%s","previousFingerprint":"%s","artifactsSha256":"%s","configSha256":"%s","previousArtifactsSha256":"%s","previousVersionId":"11111111-1111-4111-8111-111111111111","operationId":"web-%s","tag":"%s","message":"%s","previousTag":"%s","previousMessage":"%s","trafficPercent":100,"deployAuthorized":false}`,
		hostbridge.MockTimerAccountID, hostbridge.MockTimerProductionWorkerName, revision, previousRevision,
		fingerprint, previousFingerprint, artifacts, configDigest, previousArtifacts, subject[:48],
		revision[:12], fingerprint[:12]+" artifacts:"+artifacts[:12],
		previousRevision[:12], previousFingerprint[:12]+" artifacts:"+previousArtifacts[:12])
	plan := []byte(strings.TrimSuffix(planBody, "}") + `,"planDigest":"` + delegatedTestHex([]byte(planBody)) + `"}`)
	planFile := filepath.Join(dir, "plan.json")
	writeDelegatedTestFile(t, planFile, string(plan), 0o600)
	expectedPlan, err := effectgateway.ExpectedWorkerReleaseCredentialPlan(plan, workerID, groupID)
	if err != nil {
		t.Fatal(err)
	}
	planJSON, err := json.Marshal(expectedPlan)
	if err != nil {
		t.Fatal(err)
	}
	shapeRaw, err := json.Marshal(map[string]any{
		"v": 1, "kind": "keycli-delegated-release-provider-shape/v1",
		"plan": expectedPlan, "planSha256": delegatedTestHex(planJSON), "accepted": true,
	})
	if err != nil {
		t.Fatal(err)
	}
	shapeFile := filepath.Join(dir, "shape.json")
	writeDelegatedTestFile(t, shapeFile, string(shapeRaw), 0o600)
	readToken := filepath.Join(dir, "read-token")
	issueToken := filepath.Join(dir, "issue-token")
	revokeToken := filepath.Join(dir, "revoke-token")
	writeDelegatedTestFile(t, readToken, "synthetic-read-token\n", 0o600)
	writeDelegatedTestFile(t, issueToken, "synthetic-issue-token\n", 0o600)
	writeDelegatedTestFile(t, revokeToken, "synthetic-revoke-token\n", 0o600)
	socketPath := filepath.Join(dir, "release.sock")
	config := map[string]any{
		"v": 1, "socket_path": socketPath, "socket_uid": uint32(os.Geteuid()),
		"plan_file": planFile, "subject_sha256": subject, "holder": "release-host:test",
		"previous_deployment_id": "99999999-9999-4999-8999-999999999999",
		"worker":                 hostbridge.MockTimerProductionWorkerName, "worker_id": workerID,
		"permission_group_id": groupID, "journal_root": journalRoot, "coordinator_root": coordinatorRoot,
		"custody_file": custodyFile, "module_root": moduleRoot, "asset_root": assetRoot,
		"read_token_file": readToken, "issue_token_file": issueToken, "revoke_token_file": revokeToken,
		"provider_shape_receipt_file": shapeFile, "inherit_secrets": []string{"CLERK_SECRET_KEY"},
	}
	configPath := filepath.Join(dir, "host.json")
	raw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	writeDelegatedTestFile(t, configPath, string(raw), 0o600)
	return &delegatedHostFixture{dir: dir, configPath: configPath, config: config, plan: plan,
		workerID: workerID, groupID: groupID, subject: subject}
}

func writeDelegatedHostConfig(t *testing.T, f *delegatedHostFixture, value map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(f.dir, fmt.Sprintf("mutated-%d.json", len(raw)))
	writeDelegatedTestFile(t, path, string(raw), 0o600)
	return path
}

func TestLoadDelegatedReleaseHostBuildsEnrolledOwner(t *testing.T) {
	f := newDelegatedHostFixture(t)
	host, err := LoadDelegatedReleaseHost(f.configPath)
	if err != nil || host == nil || host.Release == nil || host.SocketPath == "" ||
		host.SocketUID != uint32(os.Geteuid()) {
		t.Fatalf("load: host=%+v err=%v", host, err)
	}
	expectedPlan, err := effectgateway.ExpectedWorkerReleaseCredentialPlan(f.plan, f.workerID, f.groupID)
	if err != nil {
		t.Fatal(err)
	}
	inspection, err := host.Release.InspectCredentialOwner(context.Background(), f.subject, expectedPlan)
	if err != nil || !inspection.IssueAndRevokeEnrolled || !inspection.JournalRecoveryEnrolled ||
		!inspection.UploadJournalEnrolled || !inspection.ActivationJournalEnrolled ||
		!inspection.StagedVersionReadbackEnrolled || inspection.ProductionWriteTokenRead {
		t.Fatalf("inspection: %+v err=%v", inspection, err)
	}
}

func TestLoadDelegatedReleaseHostRejectsUnsafeOrUnboundConfig(t *testing.T) {
	f := newDelegatedHostFixture(t)
	clone := func() map[string]any {
		out := make(map[string]any, len(f.config))
		for k, v := range f.config {
			out[k] = v
		}
		return out
	}
	mutate := func(name string, change func(map[string]any)) {
		t.Run(name, func(t *testing.T) {
			value := clone()
			change(value)
			if _, err := LoadDelegatedReleaseHost(writeDelegatedHostConfig(t, f, value)); err == nil {
				t.Fatalf("accepted %s", name)
			} else if strings.Contains(err.Error(), f.dir) {
				t.Fatalf("error leaked a path: %v", err)
			}
		})
	}
	mutate("wrong-version", func(v map[string]any) { v["v"] = 2 })
	mutate("unknown-field", func(v map[string]any) { v["unexpected"] = true })
	mutate("relative-socket", func(v map[string]any) { v["socket_path"] = "release.sock" })
	mutate("wrong-socket-uid", func(v map[string]any) { v["socket_uid"] = uint32(os.Geteuid()) + 1 })
	mutate("bad-subject", func(v map[string]any) { v["subject_sha256"] = strings.Repeat("0", 63) })
	mutate("long-holder", func(v map[string]any) { v["holder"] = strings.Repeat("a", 101) })
	mutate("bad-worker", func(v map[string]any) { v["worker"] = hostbridge.MockTimerR4RehearsalWorkerName })
	mutate("bad-worker-id", func(v map[string]any) { v["worker_id"] = "bad" })
	mutate("same-roots", func(v map[string]any) { v["coordinator_root"] = v["journal_root"] })
	mutate("nested-roots", func(v map[string]any) {
		v["coordinator_root"] = filepath.Join(v["journal_root"].(string), "coordinator")
	})
	mutate("same-read-issue-token", func(v map[string]any) { v["issue_token_file"] = v["read_token_file"] })
	mutate("missing-token", func(v map[string]any) { v["revoke_token_file"] = filepath.Join(f.dir, "missing") })
	mutate("relative-plan", func(v map[string]any) { v["plan_file"] = "plan.json" })
	mutate("null-secrets", func(v map[string]any) { v["inherit_secrets"] = nil })
	mutate("bad-secret-name", func(v map[string]any) { v["inherit_secrets"] = []any{"bad-name"} })
	mutate("colliding-secret", func(v map[string]any) { v["inherit_secrets"] = []any{"ENVIRONMENT"} })
	mutate("shape-not-accepted", func(v map[string]any) {
		raw, err := os.ReadFile(v["provider_shape_receipt_file"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var shape map[string]any
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatal(err)
		}
		shape["accepted"] = false
		path := filepath.Join(f.dir, "shape-rejected.json")
		encoded, _ := json.Marshal(shape)
		writeDelegatedTestFile(t, path, string(encoded), 0o600)
		v["provider_shape_receipt_file"] = path
	})
	mutate("shape-plan-mismatch", func(v map[string]any) {
		raw, err := os.ReadFile(v["provider_shape_receipt_file"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var shape map[string]any
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatal(err)
		}
		shape["plan"].(map[string]any)["permissionGroupId"] = strings.Repeat("1", 32)
		path := filepath.Join(f.dir, "shape-mismatch.json")
		encoded, _ := json.Marshal(shape)
		writeDelegatedTestFile(t, path, string(encoded), 0o600)
		v["provider_shape_receipt_file"] = path
	})
	mutate("shape-digest-mismatch", func(v map[string]any) {
		raw, err := os.ReadFile(v["provider_shape_receipt_file"].(string))
		if err != nil {
			t.Fatal(err)
		}
		var shape map[string]any
		if err := json.Unmarshal(raw, &shape); err != nil {
			t.Fatal(err)
		}
		shape["planSha256"] = strings.Repeat("0", 64)
		path := filepath.Join(f.dir, "shape-digest.json")
		encoded, _ := json.Marshal(shape)
		writeDelegatedTestFile(t, path, string(encoded), 0o600)
		v["provider_shape_receipt_file"] = path
	})
	// The host config itself must be owner-only.
	value := clone()
	path := writeDelegatedHostConfig(t, f, value)
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadDelegatedReleaseHost(path); err == nil {
		t.Fatal("accepted group-readable host config")
	}
}
