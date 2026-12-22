package effectgateway

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

// releaseTestTempDir returns a short owner-only base for Unix socket paths.
// macOS needs /private/tmp because /var/folders ancestors are shared; Linux
// uses the platform temp directory.
func releaseTestTempDir(t *testing.T, prefix string) string {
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

type releaseWriterFixture struct {
	dir           string
	custodyFile   string
	moduleRoot    string
	assetRoot     string
	plan          []byte
	workerID      string
	modules       map[string][]byte
	assets        map[string][]byte
	originalFiles map[string]string
}

func releaseWriterConfigRaw(root, revision string) string {
	return fmt.Sprintf(`{
  "name": "mocktimer-members-production",
  "account_id": "a3f7ae5cc3a22033fa53964e935c413a",
  "main": %q,
  "compatibility_date": "2025-01-03",
  "compatibility_flags": ["nodejs_compat"],
  "workers_dev": false,
  "triggers": {"crons": ["5 15 * * *", "10 0 * * *"]},
  "services": [{"binding": "LEGACY_SHARES", "service": "mocktimer-legacy-shares"}],
  "assets": {"directory": "./dist", "binding": "ASSETS", "html_handling": "none", "not_found_handling": "404-page", "run_worker_first": true},
  "observability": {"enabled": false, "logs": {"enabled": false, "invocation_logs": false}},
  "vars": {"ENVIRONMENT": "production", "CLERK_JWT_KEY": "-----BEGIN PUBLIC KEY-----\nMIIBIjANBgkqhkiG9w0BAQEFAAOCAQ8A\n-----END PUBLIC KEY-----\n", "LEGACY_ROUTING": "on"},
  "d1_databases": [
    {"binding": "DB", "database_name": "mocktimer-members-db", "database_id": "6532bb21-3675-4b0d-b1c3-14f072998c76", "migrations_dir": %q},
    {"binding": "NOTICES_DB", "database_name": "mocktimer-notices-db", "database_id": "11111111-1111-4111-8111-111111111111", "migrations_dir": %q}
  ]
}`, filepath.Join(root, "workers/src/index.ts"), filepath.Join(root, "workers/migrations-members"), filepath.Join(root, "workers/migrations-notices"))
}

func writeProtectedReleaseTree(t *testing.T, root string, files map[string][]byte) {
	t.Helper()
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(root, 0o700); err != nil {
		t.Fatal(err)
	}
	dirs := map[string]bool{root: true}
	for name := range files {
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
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.WriteFile(p, files[name], 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func newReleaseWriterFixture(t *testing.T) *releaseWriterFixture {
	t.Helper()
	base := releaseTestTempDir(t, "relwriter-")
	root := filepath.Join(base, "checkout")
	revision := strings.Repeat("a", 40)
	fingerprint := strings.Repeat("c", 64)
	modules := map[string][]byte{
		"index.js":         []byte("export default {fetch(){return new Response('ok')}}"),
		"assets/worker.js": []byte("export const worker = 1;"),
	}
	assets := map[string][]byte{
		".assetsignore":     []byte("# comment\n_redirects\n_headers\n*.map\n*.log\n.env*\n"),
		"_headers":          []byte("/assets/*\n  Cache-Control: public, max-age=31536000, immutable\n"),
		"_redirects":        []byte("/old /new 301\n"),
		"_routes.json":      []byte(`{"version":1,"include":["/*"],"exclude":["/assets/*"]}`),
		"index.html":        []byte("<!doctype html><title>MockTimer</title>"),
		"404.html":          []byte("<!doctype html><title>Not found</title>"),
		"assets/app.js":     []byte("console.log('app')"),
		"assets/app.js.map": []byte(`{"version":3}`),
		".env.local":        []byte("SECRET=must-not-upload"),
		"fonts/a.woff2":     []byte("font-bytes"),
	}
	moduleList := make([]cloudflare.WorkerModuleEvidence, 0, len(modules))
	names := make([]string, 0, len(modules))
	for name := range modules {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		content := modules[name]
		sum := sha256.Sum256(content)
		moduleList = append(moduleList, cloudflare.WorkerModuleEvidence{
			Name: name, ContentType: "application/javascript+module",
			Size: len(content), SHA256: hex.EncodeToString(sum[:]),
		})
	}
	assetNames := make([]string, 0, len(assets))
	for name := range assets {
		assetNames = append(assetNames, name)
	}
	sort.Strings(assetNames)
	pairs := make([]string, 0, len(assetNames)*2)
	originalFiles := make(map[string]string, len(assetNames))
	for _, name := range assetNames {
		sum := sha256.Sum256(assets[name])
		digest := hex.EncodeToString(sum[:])
		pairs = append(pairs, name, digest)
		originalFiles[name] = digest
	}
	artifacts := custodyFilesDigest(pairs...)
	configRaw := releaseWriterConfigRaw(root, revision)
	configDigest, err := mockTimerDeployConfigSHA256([]byte(configRaw), root)
	if err != nil {
		t.Fatal(err)
	}
	receiptRaw := custodyReceiptRaw(revision, fingerprint, artifacts, configDigest, custodyFilesRaw(pairs...))
	receiptSHA := sha256Hex([]byte(receiptRaw))
	manifestRaw, err := custodyManifestRaw("index.js", moduleList, receiptSHA, revision, strings.Repeat("9", 64), configDigest, artifacts)
	if err != nil {
		t.Fatal(err)
	}
	receiptFile := filepath.Join(base, "receipt.json")
	configFile := filepath.Join(base, "wrangler.json")
	manifestFile := filepath.Join(base, "modules.json")
	custodyFile := filepath.Join(base, "custody.json")
	writeCustodyTestFile(t, receiptFile, receiptRaw, 0o600)
	writeCustodyTestFile(t, configFile, configRaw, 0o600)
	writeCustodyTestFile(t, manifestFile, manifestRaw, 0o600)
	custodyRaw, err := json.Marshal(map[string]any{"v": 1, "originals": []map[string]any{{
		"receipt_file": receiptFile, "receipt_sha256": receiptSHA,
		"config_file": configFile, "config_sha256": sha256Hex([]byte(configRaw)), "config_root": root,
		"module_manifest_file": manifestFile, "module_manifest_sha256": sha256Hex([]byte(manifestRaw)),
	}}})
	if err != nil {
		t.Fatal(err)
	}
	writeCustodyTestFile(t, custodyFile, string(custodyRaw), 0o600)
	moduleRoot := filepath.Join(base, "modules")
	assetRoot := filepath.Join(base, "dist")
	writeProtectedReleaseTree(t, moduleRoot, modules)
	writeProtectedReleaseTree(t, assetRoot, assets)
	subject := strings.Repeat("f", 64)
	previousRevision := strings.Repeat("b", 40)
	previousFingerprint := strings.Repeat("d", 64)
	planBody := fmt.Sprintf(`{"schema":"mocktimer-worker-version-plan/v1","accountId":"%s","workerName":"%s","head":"%s","previous":"%s","sourceFingerprint":"%s","previousFingerprint":"%s","artifactsSha256":"%s","configSha256":"%s","previousArtifactsSha256":"%s","previousVersionId":"11111111-1111-4111-8111-111111111111","operationId":"web-%s","tag":"%s","message":"%s","previousTag":"%s","previousMessage":"%s","trafficPercent":100,"deployAuthorized":false}`,
		hostbridge.MockTimerAccountID, hostbridge.MockTimerProductionWorkerName, revision, previousRevision,
		fingerprint, previousFingerprint, artifacts, configDigest, strings.Repeat("e", 64), subject[:48],
		revision[:12], fingerprint[:12]+" artifacts:"+artifacts[:12],
		previousRevision[:12], previousFingerprint[:12]+" artifacts:"+strings.Repeat("e", 12))
	plan := []byte(strings.TrimSuffix(planBody, "}") + `,"planDigest":"` + sha256Hex([]byte(planBody)) + `"}`)
	return &releaseWriterFixture{
		dir: base, custodyFile: custodyFile, moduleRoot: moduleRoot, assetRoot: assetRoot, plan: plan,
		workerID: "3edd0e2ad86c43aa9a258cf9c897b3e9", modules: modules, assets: assets, originalFiles: originalFiles,
	}
}

type recordingReleaseAPI struct {
	createRequest  cloudflare.WorkerVersionAPICreateRequest
	createToken    string
	deployToken    string
	deployVersion  string
	deployAccount  string
	deployWorker   string
	createCalls    int
	deployCalls    int
	guardCalls     int
	failCreate     bool
	failDeploy     bool
	returnedCreate string
}

func (a *recordingReleaseAPI) CreateWorkerVersion(ctx context.Context, token string, req cloudflare.WorkerVersionAPICreateRequest, guard func(context.Context) error) (string, error) {
	a.createCalls++
	if a.createCalls != 1 {
		return "", errors.New("replayed")
	}
	a.createRequest = req
	a.createToken = token
	if guard != nil {
		a.guardCalls++
		if err := guard(ctx); err != nil {
			return "", err
		}
	}
	if a.failCreate {
		return "", errors.New("provider failed")
	}
	if a.returnedCreate != "" {
		return a.returnedCreate, nil
	}
	return "22222222-2222-4222-8222-222222222222", nil
}

func (a *recordingReleaseAPI) CreateWorkerDeployment(ctx context.Context, token, accountID, workerName, versionID string, guard func(context.Context) error) (string, error) {
	a.deployCalls++
	a.deployToken = token
	a.deployAccount = accountID
	a.deployWorker = workerName
	a.deployVersion = versionID
	if guard != nil {
		a.guardCalls++
		if err := guard(ctx); err != nil {
			return "", err
		}
	}
	if a.failDeploy {
		return "", errors.New("provider failed")
	}
	return "33333333-3333-4333-8333-333333333333", nil
}

func newReleaseWriterForTest(t *testing.T, f *releaseWriterFixture, api *recordingReleaseAPI, secrets []string) WorkerReleaseWrite {
	t.Helper()
	if secrets == nil {
		secrets = []string{"CLERK_SECRET_KEY", "NOTICES_WEBHOOK_SECRET"}
	}
	writer, err := NewInProcessReleaseWriter(InProcessReleaseWriterOptions{
		Plan: f.plan, CustodyFile: f.custodyFile, ModuleRoot: f.moduleRoot, AssetRoot: f.assetRoot,
		WorkerID: f.workerID, InheritSecrets: secrets, API: api,
	})
	if err != nil {
		t.Fatal(err)
	}
	return writer
}

func TestInProcessReleaseWriterBuildsPinnedVersionAndDeployment(t *testing.T) {
	f := newReleaseWriterFixture(t)
	api := &recordingReleaseAPI{}
	writer := newReleaseWriterForTest(t, f, api, nil)
	guardCalls := 0
	if err := writer.UploadInactive(context.Background(), []byte("synthetic-token"), func(ctx context.Context) error {
		if api.createCalls != 1 {
			t.Fatal("guard must run inside the single provider attempt")
		}
		guardCalls++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if guardCalls != 1 || api.createCalls != 1 || api.guardCalls != 1 || api.createToken != "synthetic-token" {
		t.Fatalf("calls guard=%d create=%d apiGuard=%d token=%q", guardCalls, api.createCalls, api.guardCalls, api.createToken)
	}
	req := api.createRequest
	if req.AccountID != hostbridge.MockTimerAccountID || req.WorkerID != f.workerID ||
		req.WorkerName != hostbridge.MockTimerProductionWorkerName ||
		req.Tag != strings.Repeat("a", 12) || !strings.Contains(req.Message, " artifacts:") ||
		req.CompatibilityDate != "2025-01-03" || len(req.CompatibilityFlags) != 1 || req.CompatibilityFlags[0] != "nodejs_compat" ||
		req.MainModule != "index.js" {
		t.Fatalf("request identity: %+v", req)
	}
	moduleNames := map[string]string{}
	for _, module := range req.Modules {
		moduleNames[module.Name] = module.ContentType
	}
	for _, name := range []string{"index.js", "assets/worker.js", "_headers", "_redirects"} {
		if moduleNames[name] == "" {
			t.Fatalf("missing module %s: %v", name, moduleNames)
		}
	}
	if moduleNames["_headers"] != "text/plain" || moduleNames["_redirects"] != "text/plain" {
		t.Fatalf("header modules: %v", moduleNames)
	}
	if string(moduleBytes(req.Modules, "index.js")) != string(f.modules["index.js"]) {
		t.Fatal("module bytes changed")
	}
	bindings := map[string]cloudflare.WorkerVersionAPIBinding{}
	for _, binding := range req.Bindings {
		if _, exists := bindings[binding.Name]; exists {
			t.Fatalf("duplicate binding %s", binding.Name)
		}
		bindings[binding.Name] = binding
	}
	if b := bindings["ENVIRONMENT"]; b.Type != "plain_text" || b.Text != "production" {
		t.Fatalf("ENVIRONMENT: %+v", b)
	}
	if b := bindings["CLERK_JWT_KEY"]; b.Type != "plain_text" || !strings.Contains(b.Text, "BEGIN PUBLIC KEY") {
		t.Fatalf("CLERK_JWT_KEY: %+v", b)
	}
	if b := bindings["DB"]; b.Type != "d1" || b.DatabaseID != "6532bb21-3675-4b0d-b1c3-14f072998c76" {
		t.Fatalf("DB: %+v", b)
	}
	if b := bindings["NOTICES_DB"]; b.Type != "d1" || b.DatabaseID != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("NOTICES_DB: %+v", b)
	}
	if b := bindings["LEGACY_SHARES"]; b.Type != "service" || b.Service != "mocktimer-legacy-shares" {
		t.Fatalf("LEGACY_SHARES: %+v", b)
	}
	if b := bindings["ASSETS"]; b.Type != "assets" || b.Name != "ASSETS" {
		t.Fatalf("ASSETS: %+v", b)
	}
	for _, secret := range []string{"CLERK_SECRET_KEY", "NOTICES_WEBHOOK_SECRET"} {
		if b := bindings[secret]; b.Type != "inherit" || b.Name != secret {
			t.Fatalf("secret %s: %+v", secret, b)
		}
	}
	if len(bindings) != 9 {
		t.Fatalf("binding count: %d %v", len(bindings), bindings)
	}
	if req.Assets == nil || req.Assets.Config.BasePath != "/" || req.Assets.Config.HTMLHandling != "none" ||
		req.Assets.Config.NotFoundHandling != "404-page" || !req.Assets.Config.RunWorkerFirst {
		t.Fatalf("assets config: %+v", req.Assets)
	}
	assetNames := map[string]bool{}
	for _, file := range req.Assets.Files {
		assetNames[file.Path] = true
		if file.Path == ".assetsignore" || file.Path == "_headers" || file.Path == "_redirects" ||
			file.Path == "assets/app.js.map" || file.Path == ".env.local" {
			t.Fatalf("ignored or module file uploaded as asset: %s", file.Path)
		}
	}
	for _, name := range []string{"index.html", "404.html", "assets/app.js", "_routes.json", "fonts/a.woff2"} {
		if !assetNames[name] {
			t.Fatalf("missing asset %s in %v", name, assetNames)
		}
	}
	if len(assetNames) != 5 {
		t.Fatalf("asset count: %d %v", len(assetNames), assetNames)
	}

	deployGuard := 0
	if err := writer.ActivateExact(context.Background(), []byte("synthetic-token"),
		"22222222-2222-4222-8222-222222222222", func(context.Context) error {
			if api.deployCalls != 1 {
				t.Fatal("deployment guard ran outside attempt")
			}
			deployGuard++
			return nil
		}); err != nil {
		t.Fatal(err)
	}
	if deployGuard != 1 || api.deployCalls != 1 || api.deployToken != "synthetic-token" ||
		api.deployAccount != hostbridge.MockTimerAccountID || api.deployWorker != hostbridge.MockTimerProductionWorkerName ||
		api.deployVersion != "22222222-2222-4222-8222-222222222222" {
		t.Fatalf("deploy: guard=%d calls=%d token=%q account=%s worker=%s version=%s",
			deployGuard, api.deployCalls, api.deployToken, api.deployAccount, api.deployWorker, api.deployVersion)
	}
	if err := writer.ActivateExact(context.Background(), []byte("synthetic-token"), "not-a-version", func(context.Context) error { return nil }); err == nil ||
		api.deployCalls != 1 {
		t.Fatal("invalid version reached provider")
	}
	if err := writer.UploadInactive(context.Background(), []byte("bad token"), func(context.Context) error { return nil }); err == nil ||
		api.createCalls != 1 {
		t.Fatal("invalid token reached provider")
	}
}

func moduleBytes(modules []cloudflare.WorkerVersionAPIModule, name string) []byte {
	for _, module := range modules {
		if module.Name == name {
			return module.Content
		}
	}
	return nil
}

func TestInProcessReleaseWriterFailsClosedOnTreeAndConfigDrift(t *testing.T) {
	f := newReleaseWriterFixture(t)
	api := &recordingReleaseAPI{}
	writer := newReleaseWriterForTest(t, f, api, nil)

	// Drift after startup must be detected before any provider call.
	tampered := append([]byte(nil), f.modules["index.js"]...)
	tampered[0] ^= 0x01
	writeCustodyTestFile(t, filepath.Join(f.moduleRoot, "index.js"), string(tampered), 0o600)
	if err := writer.UploadInactive(context.Background(), []byte("synthetic-token"), func(context.Context) error { return nil }); err == nil ||
		api.createCalls != 0 {
		t.Fatal("tampered module reached provider")
	}
	writeCustodyTestFile(t, filepath.Join(f.moduleRoot, "index.js"), string(f.modules["index.js"]), 0o600)

	// Extra unprotected files, wrong modes and symlinks fail closed.
	extra := filepath.Join(f.assetRoot, "extra.txt")
	writeCustodyTestFile(t, extra, "extra", 0o600)
	if _, err := NewInProcessReleaseWriter(InProcessReleaseWriterOptions{
		Plan: f.plan, CustodyFile: f.custodyFile, ModuleRoot: f.moduleRoot, AssetRoot: f.assetRoot,
		WorkerID: f.workerID, InheritSecrets: []string{"CLERK_SECRET_KEY"}, API: api,
	}); err == nil {
		t.Fatal("accepted extra asset file")
	}
	if err := os.Remove(extra); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(filepath.Join(f.assetRoot, "index.html"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewInProcessReleaseWriter(InProcessReleaseWriterOptions{
		Plan: f.plan, CustodyFile: f.custodyFile, ModuleRoot: f.moduleRoot, AssetRoot: f.assetRoot,
		WorkerID: f.workerID, InheritSecrets: []string{"CLERK_SECRET_KEY"}, API: api,
	}); err == nil {
		t.Fatal("accepted group/other-readable asset")
	}
	if err := os.Chmod(filepath.Join(f.assetRoot, "index.html"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Unsupported .assetsignore syntax fails closed rather than guessing.
	writeCustodyTestFile(t, filepath.Join(f.assetRoot, ".assetsignore"), "*.map\n!keep.map\n", 0o600)
	if _, err := NewInProcessReleaseWriter(InProcessReleaseWriterOptions{
		Plan: f.plan, CustodyFile: f.custodyFile, ModuleRoot: f.moduleRoot, AssetRoot: f.assetRoot,
		WorkerID: f.workerID, InheritSecrets: []string{"CLERK_SECRET_KEY"}, API: api,
	}); err == nil {
		t.Fatal("accepted unsupported ignore negation")
	}
}

func TestReleaseWriterBindingsRejectUnsupportedConfigShapes(t *testing.T) {
	base := releaseTestTempDir(t, "relcfg-")
	validRaw := releaseWriterConfigRaw(base, strings.Repeat("a", 40))
	parse := func(t *testing.T, raw string) *mockTimerConfigValue {
		t.Helper()
		config, err := mockTimerDeployConfigSHA256([]byte(raw), base)
		if err != nil || config == "" {
			t.Fatalf("fixture config invalid: %v", err)
		}
		root, err := parseMockTimerConfig([]byte(raw))
		if err != nil {
			t.Fatal(err)
		}
		// Parse returns the unnormalized tree; bindings only inspect shapes.
		return root
	}
	if _, _, err := releaseWriterBindings(parse(t, validRaw), []string{"CLERK_SECRET_KEY"}); err != nil {
		t.Fatal(err)
	}
	mutations := map[string]func(map[string]any){
		"unknown-top-key":   func(m map[string]any) { m["routes"] = []any{} },
		"workers-dev-true":  func(m map[string]any) { m["workers_dev"] = true },
		"missing-vars":      func(m map[string]any) { delete(m, "vars") },
		"non-string-var":    func(m map[string]any) { m["vars"].(map[string]any)["FLAG"] = true },
		"duplicate-binding": func(m map[string]any) { m["services"] = []any{map[string]any{"binding": "DB", "service": "other"}} },
		"bad-assets-dir":    func(m map[string]any) { m["assets"].(map[string]any)["directory"] = "./public" },
		"bad-assets-key":    func(m map[string]any) { m["assets"].(map[string]any)["base_path"] = "/x" },
		"bad-d1-id":         func(m map[string]any) { m["d1_databases"].([]any)[0].(map[string]any)["database_id"] = "bad" },
		"unknown-d1-key":    func(m map[string]any) { m["d1_databases"].([]any)[0].(map[string]any)["preview_id"] = "x" },
		"bad-service-key":   func(m map[string]any) { m["services"].([]any)[0].(map[string]any)["environment"] = "x" },
		"bad-observability": func(m map[string]any) { m["observability"].(map[string]any)["enabled"] = "false" },
		"bad-triggers":      func(m map[string]any) { m["triggers"] = map[string]any{} },
	}
	for name, mutate := range mutations {
		t.Run(name, func(t *testing.T) {
			var obj map[string]any
			if err := json.Unmarshal([]byte(validRaw), &obj); err != nil {
				t.Fatal(err)
			}
			mutate(obj)
			raw, err := json.Marshal(obj)
			if err != nil {
				t.Fatal(err)
			}
			if _, _, err := releaseWriterBindings(parse(t, string(raw)), []string{"CLERK_SECRET_KEY"}); err == nil {
				t.Fatalf("accepted %s", name)
			}
		})
	}
	if _, _, err := releaseWriterBindings(parse(t, validRaw), []string{"ENVIRONMENT"}); err == nil {
		t.Fatal("accepted secret name colliding with plain_text binding")
	}
	if _, _, err := releaseWriterBindings(parse(t, validRaw), []string{"bad-name"}); err == nil {
		t.Fatal("accepted invalid secret binding name")
	}
}

func TestReleaseAssetIgnoreMatchesWranglerDefaults(t *testing.T) {
	matcher, err := releaseAssetIgnoreMatcher([]byte("# comment\n*.map\n_redirects\n_headers\n.env*\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, ignored := range []string{".assetsignore", "_headers", "_redirects", "assets/app.js.map", ".env.local", "deep/.env.production"} {
		if !matcher(ignored) {
			t.Fatalf("expected ignored: %s", ignored)
		}
	}
	for _, kept := range []string{"index.html", "assets/app.js", "_routes.json", "fonts/a.woff2", "assets/map.txt"} {
		if matcher(kept) {
			t.Fatalf("expected kept: %s", kept)
		}
	}
	if _, err := releaseAssetIgnoreMatcher([]byte("**/secret\n")); err == nil {
		t.Fatal("accepted unsupported globstar pattern")
	}
}
