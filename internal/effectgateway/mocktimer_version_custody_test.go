package effectgateway

import (
	"context"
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

type custodyTestEntry struct {
	receiptPath, configFile, manifestPath string
	receiptSHA, configSHA, manifestSHA    string
	custodyPath, custodySHA               string
	configRoot                            string
	revision, fingerprint                 string
	artifacts, config                     string
	modules                               []cloudflare.WorkerModuleEvidence
}

type custodyTestFixture struct {
	dir        string
	root       string
	configPath string
	entries    []*custodyTestEntry
}

func custodyConfigRaw(root, revision string) string {
	return fmt.Sprintf(`{
  "name": "mocktimer-members-production",
  "account_id": "a3f7ae5cc3a22033fa53964e935c413a",
  "main": %q,
  "compatibility_flags": ["nodejs_compat"],
  "assets": {"directory": "./dist", "binding": "ASSETS", "run_worker_first": true},
  "vars": {"SOURCE_REVISION": %q, "LEGACY_ROUTING": "on", "ENVIRONMENT": "production"},
  "d1_databases": [{"binding": "DB", "migrations_dir": %q}]
}`, filepath.Join(root, "workers/src/index.ts"), revision, filepath.Join(root, "workers/migrations-members"))
}

func custodyFilesDigest(pairs ...string) string {
	var b strings.Builder
	b.WriteByte('{')
	for i := 0; i < len(pairs); i += 2 {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, "%q:%q", pairs[i], pairs[i+1])
	}
	b.WriteByte('}')
	return sha256Hex([]byte(b.String()))
}

func custodyFilesRaw(pairs ...string) string {
	var b strings.Builder
	b.WriteString("{\n")
	for i := 0; i < len(pairs); i += 2 {
		if i > 0 {
			b.WriteString(",\n")
		}
		fmt.Fprintf(&b, "    %q: %q", pairs[i], pairs[i+1])
	}
	b.WriteString("\n  }")
	return b.String()
}

func custodyReceiptRaw(revision, fingerprint, artifacts, config, filesRaw string) string {
	return fmt.Sprintf(`{
  "kind": "members-production-build-v1",
  "sourceRevision": %q,
  "sourceFingerprint": %q,
  "sourceDirty": false,
  "sourceDateEpoch": "0",
  "profileSha256": %q,
  "configSha256": %q,
  "artifactsSha256": %q,
  "files": %s,
  "recoveryEntry": "member-reload-%s.html",
  "preservedRecoveryEntries": [],
  "priorReleaseRetention": {"status": "PASS_CARRIED_INTO_DIST_ONLY"},
  "priorReleaseRetentionSha256": %q
}`, revision, fingerprint, strings.Repeat("9", 64), config, artifacts, filesRaw, strings.Repeat("0", 64), strings.Repeat("8", 64))
}

func custodyManifestRawFor(account, worker, main string, modules []cloudflare.WorkerModuleEvidence,
	receiptSHA, revision, profile, config, artifacts string) (string, error) {
	entries := make([]map[string]any, 0, len(modules))
	for _, module := range modules {
		entries = append(entries, map[string]any{
			"name": module.Name, "content_type": module.ContentType,
			"size": module.Size, "sha256": module.SHA256,
		})
	}
	raw, err := json.Marshal(map[string]any{
		"v": 1, "account_id": account, "worker_name": worker,
		"source_revision": revision, "build_receipt_sha256": receiptSHA,
		"profile_sha256": profile, "config_sha256": config, "artifacts_sha256": artifacts,
		"main_module": main, "modules": entries,
	})
	return string(raw), err
}

func custodyManifestRaw(main string, modules []cloudflare.WorkerModuleEvidence,
	receiptSHA, revision, profile, config, artifacts string) (string, error) {
	return custodyManifestRawFor(mockTimerVersionAccount, mockTimerVersionWorker, main, modules,
		receiptSHA, revision, profile, config, artifacts)
}

func writeCustodyTestFile(t *testing.T, path, contents string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(contents), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func newCustodyTestFixture(t *testing.T) *custodyTestFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &custodyTestFixture{dir: base, root: filepath.Join(base, "original-checkout")}
	specs := []struct {
		prefix      string
		revision    string
		fingerprint string
		modules     []cloudflare.WorkerModuleEvidence
		files       []string
	}{
		{
			prefix: "previous", revision: strings.Repeat("b", 40), fingerprint: strings.Repeat("d", 64),
			modules: originalModules("1"),
			files: []string{
				"assets/app.js", strings.Repeat("2", 64),
				"index.html", strings.Repeat("3", 64),
			},
		},
		{
			prefix: "candidate", revision: strings.Repeat("a", 40), fingerprint: strings.Repeat("c", 64),
			modules: originalModules("2"),
			files: []string{
				"unnamed (1).jpg", strings.Repeat("4", 64),
				"assets/app.js", strings.Repeat("2", 64),
				"index.html", strings.Repeat("3", 64),
			},
		},
	}
	for _, spec := range specs {
		artifacts := custodyFilesDigest(spec.files...)
		configRaw := custodyConfigRaw(f.root, spec.revision)
		config, err := mockTimerDeployConfigSHA256([]byte(configRaw), f.root)
		if err != nil {
			t.Fatal(err)
		}
		receiptRaw := custodyReceiptRaw(spec.revision, spec.fingerprint, artifacts, config,
			custodyFilesRaw(spec.files...))
		manifestRaw, err := custodyManifestRaw("index.js", spec.modules,
			sha256Hex([]byte(receiptRaw)), spec.revision, strings.Repeat("9", 64), config, artifacts)
		if err != nil {
			t.Fatal(err)
		}
		receiptPath := filepath.Join(base, spec.prefix+"-receipt.json")
		configFile := filepath.Join(base, spec.prefix+"-wrangler.json")
		manifestPath := filepath.Join(base, spec.prefix+"-modules.json")
		writeCustodyTestFile(t, receiptPath, receiptRaw, 0o600)
		writeCustodyTestFile(t, configFile, configRaw, 0o600)
		writeCustodyTestFile(t, manifestPath, manifestRaw, 0o600)
		f.entries = append(f.entries, &custodyTestEntry{
			receiptPath: receiptPath, configFile: configFile, manifestPath: manifestPath,
			receiptSHA: sha256Hex([]byte(receiptRaw)), configSHA: sha256Hex([]byte(configRaw)),
			manifestSHA: sha256Hex([]byte(manifestRaw)), configRoot: f.root,
			revision: spec.revision, fingerprint: spec.fingerprint,
			artifacts: artifacts, config: config, modules: spec.modules,
		})
	}
	f.configPath = filepath.Join(base, "custody.json")
	f.writeConfig(t)
	return f
}

func custodyR4ConfigRaw(root, revision string) string {
	return fmt.Sprintf(`{
  "name": %q,
  "account_id": "a3f7ae5cc3a22033fa53964e935c413a",
  "main": %q,
  "compatibility_flags": ["nodejs_compat"],
  "assets": {"directory": "./dist", "binding": "ASSETS", "run_worker_first": true},
  "vars": {"SOURCE_REVISION": %q, "ENVIRONMENT": "preview"},
  "d1_databases": [
    {"binding": "DB", "migrations_dir": %q},
    {"binding": "NOTICES_DB", "migrations_dir": %q}
  ]
}`, hostbridge.MockTimerR4RehearsalWorkerName, filepath.Join(root, "workers/src/r4-rehearsal-entry.ts"),
		revision, filepath.Join(root, "workers/migrations-members"), filepath.Join(root, "workers/migrations-notices"))
}

func custodyPreviewReceiptRaw(revision, fingerprint, profile, config, artifacts, filesRaw string) string {
	return fmt.Sprintf(`{
  "kind": "members-preview-build-v1",
  "sourceFingerprint": %q,
  "sourceRevision": %q,
  "sourceDirty": false,
  "sourceDateEpoch": "0",
  "configSha256": %q,
  "buildEnvironment": {"node": "v23.0.0", "platform": "linux", "arch": "x64"},
  "profileSha256": %q,
  "artifactsSha256": %q,
  "files": %s,
  "recoveryEntry": "member-reload-%s.html"
}`, fingerprint, revision, config, profile, artifacts, filesRaw, strings.Repeat("0", 64))
}

func custodyPreviewCustodyRaw(revision, fingerprint, profile, config, wranglerRawSHA, buildReceiptSHA,
	finalArtifacts, finalFilesRaw, listSHA256 string) string {
	return fmt.Sprintf(`{
  "kind": "members-preview-custody-v1",
  "sourceRevision": %q,
  "sourceDirty": false,
  "sourceFingerprint": %q,
  "profileSha256": %q,
  "configSha256": %q,
  "wranglerConfigSha256": %q,
  "buildReceiptSha256": %q,
  "artifactsSha256": %q,
  "files": %s,
  "original": {"schema": "r4-original-160-injection/v1", "prefix": %q, "files": 71, "bytes": 2853286, "listSha256": %q}
}`, revision, fingerprint, profile, config, wranglerRawSHA, buildReceiptSHA, finalArtifacts, finalFilesRaw,
		mockTimerPreviewOriginalPrefix, listSHA256)
}

func newR4CustodyTestFixture(t *testing.T) *custodyTestFixture {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(base, 0o700); err != nil {
		t.Fatal(err)
	}
	f := &custodyTestFixture{dir: base, root: filepath.Join(base, "r4-checkout")}
	revision, fingerprint, profile := strings.Repeat("a", 40), strings.Repeat("c", 64), strings.Repeat("9", 64)
	preFiles := []string{
		"assets/app.js", strings.Repeat("2", 64),
		"index.html", strings.Repeat("3", 64),
	}
	finalFiles := []string{
		"__r4-original-160/index.html", strings.Repeat("5", 64),
		"assets/app.js", strings.Repeat("2", 64),
		"index.html", strings.Repeat("3", 64),
	}
	preArtifacts := custodyFilesDigest(preFiles...)
	finalArtifacts := custodyFilesDigest(finalFiles...)
	configRaw := custodyR4ConfigRaw(f.root, revision)
	config, err := mockTimerDeployConfigSHA256([]byte(configRaw), f.root)
	if err != nil {
		t.Fatal(err)
	}
	previewReceiptRaw := custodyPreviewReceiptRaw(revision, fingerprint, profile, config, preArtifacts, custodyFilesRaw(preFiles...))
	custodyRaw := custodyPreviewCustodyRaw(revision, fingerprint, profile, config, sha256Hex([]byte(configRaw)),
		sha256Hex([]byte(previewReceiptRaw)), finalArtifacts, custodyFilesRaw(finalFiles...), strings.Repeat("6", 64))
	modules := originalModules("2")
	manifestRaw, err := custodyManifestRawFor(mockTimerVersionAccount, hostbridge.MockTimerR4RehearsalWorkerName,
		"index.js", modules, sha256Hex([]byte(previewReceiptRaw)), revision, profile, config, finalArtifacts)
	if err != nil {
		t.Fatal(err)
	}
	receiptPath := filepath.Join(base, "r4-preview-receipt.json")
	custodyPath := filepath.Join(base, "r4-preview-custody.json")
	configFile := filepath.Join(base, "r4-wrangler.json")
	manifestPath := filepath.Join(base, "r4-modules.json")
	writeCustodyTestFile(t, receiptPath, previewReceiptRaw, 0o600)
	writeCustodyTestFile(t, custodyPath, custodyRaw, 0o600)
	writeCustodyTestFile(t, configFile, configRaw, 0o600)
	writeCustodyTestFile(t, manifestPath, manifestRaw, 0o600)
	f.entries = append(f.entries, &custodyTestEntry{
		receiptPath: receiptPath, custodyPath: custodyPath, configFile: configFile, manifestPath: manifestPath,
		receiptSHA: sha256Hex([]byte(previewReceiptRaw)), custodySHA: sha256Hex([]byte(custodyRaw)),
		configSHA: sha256Hex([]byte(configRaw)), manifestSHA: sha256Hex([]byte(manifestRaw)),
		configRoot: f.root, revision: revision, fingerprint: fingerprint,
		artifacts: finalArtifacts, config: config, modules: modules,
	})
	f.configPath = filepath.Join(base, "custody.json")
	f.writeConfig(t)
	return f
}

func (f *custodyTestFixture) configEntries() []map[string]any {
	entries := make([]map[string]any, 0, len(f.entries))
	for _, entry := range f.entries {
		value := map[string]any{
			"receipt_file": entry.receiptPath, "receipt_sha256": entry.receiptSHA,
			"config_file": entry.configFile, "config_sha256": entry.configSHA, "config_root": entry.configRoot,
			"module_manifest_file": entry.manifestPath, "module_manifest_sha256": entry.manifestSHA,
		}
		if entry.custodyPath != "" {
			value["custody_file"] = entry.custodyPath
			value["custody_sha256"] = entry.custodySHA
		}
		entries = append(entries, value)
	}
	return entries
}

func (f *custodyTestFixture) configRaw() string {
	raw, _ := json.Marshal(map[string]any{"v": 1, "originals": f.configEntries()})
	return string(raw)
}

func (f *custodyTestFixture) writeConfig(t *testing.T) {
	t.Helper()
	writeCustodyTestFile(t, f.configPath, f.configRaw(), 0o600)
}

func (f *custodyTestFixture) writeConfigRaw(t *testing.T, raw string) {
	t.Helper()
	writeCustodyTestFile(t, f.configPath, raw, 0o600)
}

func (f *custodyTestFixture) receiptRaw(t *testing.T, index int) string {
	t.Helper()
	raw, err := os.ReadFile(f.entries[index].receiptPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *custodyTestFixture) manifestRaw(t *testing.T, index int) string {
	t.Helper()
	raw, err := os.ReadFile(f.entries[index].manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *custodyTestFixture) configFileRaw(t *testing.T, index int) string {
	t.Helper()
	raw, err := os.ReadFile(f.entries[index].configFile)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *custodyTestFixture) rewriteConfigFile(t *testing.T, index int, raw string, rebind bool) {
	t.Helper()
	writeCustodyTestFile(t, f.entries[index].configFile, raw, 0o600)
	if rebind {
		f.entries[index].configSHA = sha256Hex([]byte(raw))
		f.writeConfig(t)
	}
}

func (f *custodyTestFixture) rewriteIndex(t *testing.T, mutate func(entries []map[string]any)) {
	t.Helper()
	entries := f.configEntries()
	mutate(entries)
	raw, _ := json.Marshal(map[string]any{"v": 1, "originals": entries})
	f.writeConfigRaw(t, string(raw))
}

func (f *custodyTestFixture) custodyRaw(t *testing.T, index int) string {
	t.Helper()
	raw, err := os.ReadFile(f.entries[index].custodyPath)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func (f *custodyTestFixture) rewriteCustody(t *testing.T, index int, raw string, rebind bool) {
	t.Helper()
	writeCustodyTestFile(t, f.entries[index].custodyPath, raw, 0o600)
	if rebind {
		f.entries[index].custodySHA = sha256Hex([]byte(raw))
		f.writeConfig(t)
	}
}

func (f *custodyTestFixture) rewriteReceipt(t *testing.T, index int, raw string, rebind bool) {
	t.Helper()
	writeCustodyTestFile(t, f.entries[index].receiptPath, raw, 0o600)
	if rebind {
		f.entries[index].receiptSHA = sha256Hex([]byte(raw))
		f.writeConfig(t)
	}
}

func (f *custodyTestFixture) rewriteManifest(t *testing.T, index int, raw string, rebind bool) {
	t.Helper()
	writeCustodyTestFile(t, f.entries[index].manifestPath, raw, 0o600)
	if rebind {
		f.entries[index].manifestSHA = sha256Hex([]byte(raw))
		f.writeConfig(t)
	}
}

func (f *custodyTestFixture) rewriteManifestFields(t *testing.T, index int, mutate func(map[string]any)) {
	t.Helper()
	var fields map[string]any
	if err := json.Unmarshal([]byte(f.manifestRaw(t, index)), &fields); err != nil {
		t.Fatal(err)
	}
	mutate(fields)
	raw, err := json.Marshal(fields)
	if err != nil {
		t.Fatal(err)
	}
	f.rewriteManifest(t, index, string(raw), true)
}

func TestLoadOriginalMockTimerVersionVerifierFromProtectedCustody(t *testing.T) {
	f := newCustodyTestFixture(t)
	verifier, err := LoadOriginalMockTimerVersionVerifier(f.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if verifier.Target() != hostbridge.MockTimerProductionTarget {
		t.Fatalf("custody verifier not bound to Production target: %+v", verifier.Target())
	}
	for i, entry := range f.entries {
		id := portPrevID
		if i == 1 {
			id = portCandidateID
		}
		metadata := cloudflare.VersionMetadata{
			ID: id, Tag: entry.revision[:12],
			Message: entry.fingerprint[:12] + " artifacts:" + entry.artifacts[:12],
		}
		artifact := originalArtifact(t, metadata, entry.modules)
		artifacts, config, verified, err := verifier.VerifyVersion(context.Background(), metadata, artifact)
		if err != nil || !verified || artifacts != entry.artifacts || config != entry.config {
			t.Fatalf("original %d not bound: artifacts=%q config=%q verified=%t err=%v",
				i, artifacts, config, verified, err)
		}
	}
	metadata := cloudflare.VersionMetadata{
		ID: "33333333-3333-4333-8333-333333333333", Tag: strings.Repeat("9", 12),
		Message: strings.Repeat("9", 12) + " artifacts:" + strings.Repeat("9", 12),
	}
	artifact := originalArtifact(t, metadata, f.entries[0].modules)
	if _, _, verified, err := verifier.VerifyVersion(context.Background(), metadata, artifact); err != nil || verified {
		t.Fatalf("unknown annotation pair accepted: verified=%t err=%v", verified, err)
	}
}

func TestLoadOriginalMockTimerVersionVerifierRejectsUnsafeCustody(t *testing.T) {
	cases := map[string]func(t *testing.T, f *custodyTestFixture){
		"wrong config version": func(t *testing.T, f *custodyTestFixture) {
			var value map[string]any
			if err := json.Unmarshal([]byte(f.configRaw()), &value); err != nil {
				t.Fatal(err)
			}
			value["v"] = 2
			raw, _ := json.Marshal(value)
			f.writeConfigRaw(t, string(raw))
		},
		"unknown config field": func(t *testing.T, f *custodyTestFixture) {
			var value map[string]any
			if err := json.Unmarshal([]byte(f.configRaw()), &value); err != nil {
				t.Fatal(err)
			}
			value["unexpected"] = true
			raw, _ := json.Marshal(value)
			f.writeConfigRaw(t, string(raw))
		},
		"empty originals": func(t *testing.T, f *custodyTestFixture) {
			f.writeConfigRaw(t, `{"v":1,"originals":[]}`)
		},
		"relative receipt path": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["receipt_file"] = "relative.json" })
		},
		"duplicate protected path": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				entries[1]["receipt_file"] = entries[0]["receipt_file"]
				entries[1]["receipt_sha256"] = entries[0]["receipt_sha256"]
			})
		},
		"receipt file content changed": func(t *testing.T, f *custodyTestFixture) {
			raw := f.receiptRaw(t, 0)
			f.rewriteReceipt(t, 0, raw+" ", false)
		},
		"config file content changed": func(t *testing.T, f *custodyTestFixture) {
			raw := f.configFileRaw(t, 0)
			f.rewriteConfigFile(t, 0, raw+" ", false)
		},
		"config file changed with rebound index hash": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.configFileRaw(t, 0), f.entries[0].revision, strings.Repeat("7", 40), 1)
			f.rewriteConfigFile(t, 0, raw, true)
		},
		"config file hash mismatch": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				entries[0]["config_sha256"] = strings.Repeat("0", 64)
			})
		},
		"config file malformed with rebound hash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteConfigFile(t, 0, f.configFileRaw(t, 0)+" trailing", true)
		},
		"config root relative": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["config_root"] = "relative-root" })
		},
		"config root filesystem root": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["config_root"] = "/" })
		},
		"config root with backslash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["config_root"] = f.root + `\checkout` })
		},
		"config path collides with receipt": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				entries[0]["config_file"] = entries[0]["receipt_file"]
				entries[0]["config_sha256"] = entries[0]["receipt_sha256"]
			})
		},
		"config path collides with manifest": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				entries[0]["config_file"] = entries[0]["module_manifest_file"]
				entries[0]["config_sha256"] = entries[0]["module_manifest_sha256"]
			})
		},
		"manifest file content changed": func(t *testing.T, f *custodyTestFixture) {
			raw := f.manifestRaw(t, 0)
			f.rewriteManifest(t, 0, raw+" ", false)
		},
		"receipt wrong kind": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.receiptRaw(t, 0), "members-production-build-v1", "other-build-v1", 1)
			f.rewriteReceipt(t, 0, raw, true)
		},
		"receipt dirty source": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.receiptRaw(t, 0), `"sourceDirty": false`, `"sourceDirty": true`, 1)
			f.rewriteReceipt(t, 0, raw, true)
		},
		"receipt unknown field": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.receiptRaw(t, 0), `"kind":`, `"unexpected": true, "kind":`, 1)
			f.rewriteReceipt(t, 0, raw, true)
		},
		"receipt bad revision": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.receiptRaw(t, 0), f.entries[0].revision, "not-a-revision", 1)
			f.rewriteReceipt(t, 0, raw, true)
		},
		"receipt files digest mismatch": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.receiptRaw(t, 0), strings.Repeat("3", 64), strings.Repeat("4", 64), 1)
			f.rewriteReceipt(t, 0, raw, true)
		},
		"receipt empty files": func(t *testing.T, f *custodyTestFixture) {
			raw := custodyReceiptRaw(f.entries[0].revision, f.entries[0].fingerprint,
				custodyFilesDigest(), f.entries[0].config, "{}")
			f.rewriteReceipt(t, 0, raw, true)
		},
		"manifest wrong account": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["account_id"] = "other-account" })
		},
		"manifest wrong worker": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["worker_name"] = "mocktimer-r4-rehearsal" })
		},
		"manifest wrong source revision": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["source_revision"] = strings.Repeat("7", 40) })
		},
		"manifest wrong build receipt hash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["build_receipt_sha256"] = strings.Repeat("7", 64) })
		},
		"manifest wrong profile hash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["profile_sha256"] = strings.Repeat("7", 64) })
		},
		"manifest wrong config hash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["config_sha256"] = strings.Repeat("7", 64) })
		},
		"manifest wrong artifacts hash": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { m["artifacts_sha256"] = strings.Repeat("7", 64) })
		},
		"manifest missing receipt binding": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteManifestFields(t, 0, func(m map[string]any) { delete(m, "build_receipt_sha256") })
		},
		"manifest wrong version": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), `"v":1`, `"v":2`, 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"manifest unknown field": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), `"v":1`, `"v":1,"unexpected":true`, 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"manifest duplicate module": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), "assets/worker.js", "index.js", 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"manifest missing main module": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), `"main_module":"index.js"`, `"main_module":"missing.js"`, 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"manifest negative module size": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), `"size":123`, `"size":-1`, 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"manifest bad module digest": func(t *testing.T, f *custodyTestFixture) {
			raw := strings.Replace(f.manifestRaw(t, 0), strings.Repeat("1", 64), "not-a-digest", 1)
			f.rewriteManifest(t, 0, raw, true)
		},
		"unsafe receipt file mode": func(t *testing.T, f *custodyTestFixture) {
			if err := os.Chmod(f.entries[0].receiptPath, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"symlinked receipt file": func(t *testing.T, f *custodyTestFixture) {
			link := filepath.Join(f.dir, "linked-receipt.json")
			if err := os.Symlink(f.entries[0].receiptPath, link); err != nil {
				t.Fatal(err)
			}
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["receipt_file"] = link })
		},
		"symlinked config file": func(t *testing.T, f *custodyTestFixture) {
			link := filepath.Join(f.dir, "linked-config.json")
			if err := os.Symlink(f.entries[0].configFile, link); err != nil {
				t.Fatal(err)
			}
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["config_file"] = link })
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := newCustodyTestFixture(t)
			mutate(t, f)
			if verifier, err := LoadOriginalMockTimerVersionVerifier(f.configPath); err == nil || verifier != nil {
				t.Fatal("invalid protected custody accepted")
			} else if !errors.Is(err, errMockTimerVersionCustody) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
	// The unmodified fixture must still load successfully.
	f := newCustodyTestFixture(t)
	if _, err := LoadOriginalMockTimerVersionVerifier(f.configPath); err != nil {
		t.Fatal(err)
	}
}

func TestLoadOriginalRejectsRehearsalConfigTargetWithConsistentDigests(t *testing.T) {
	f := newCustodyTestFixture(t)
	oldConfigDigest := f.entries[0].config
	newConfigRaw := strings.Replace(f.configFileRaw(t, 0),
		"mocktimer-members-production", "mocktimer-members-rehearsal", 1)
	newConfigDigest, err := mockTimerDeployConfigSHA256([]byte(newConfigRaw), f.root)
	if err != nil || newConfigDigest == oldConfigDigest {
		t.Fatalf("unexpected config digest change: %v", err)
	}
	newReceiptRaw := strings.Replace(f.receiptRaw(t, 0), oldConfigDigest, newConfigDigest, 1)
	if newReceiptRaw == f.receiptRaw(t, 0) {
		t.Fatal("receipt config digest not replaced")
	}
	f.entries[0].configSHA = sha256Hex([]byte(newConfigRaw))
	f.entries[0].config = newConfigDigest
	f.entries[0].receiptSHA = sha256Hex([]byte(newReceiptRaw))
	writeCustodyTestFile(t, f.entries[0].receiptPath, newReceiptRaw, 0o600)
	f.rewriteManifestFields(t, 0, func(m map[string]any) {
		m["config_sha256"] = newConfigDigest
		m["build_receipt_sha256"] = f.entries[0].receiptSHA
	})
	writeCustodyTestFile(t, f.entries[0].configFile, newConfigRaw, 0o600)
	f.writeConfig(t)
	if verifier, err := LoadOriginalMockTimerVersionVerifier(f.configPath); err == nil || verifier != nil {
		t.Fatal("rehearsal config target accepted as production original")
	}
}

func TestLoadOriginalMockTimerVersionVerifierSupportsR4PreviewCustody(t *testing.T) {
	f := newR4CustodyTestFixture(t)
	verifier, err := LoadOriginalMockTimerVersionVerifier(f.configPath)
	if err != nil {
		t.Fatal(err)
	}
	if verifier.Target() != hostbridge.MockTimerR4RehearsalTarget {
		t.Fatalf("R4 custody verifier not bound to R4 target: %+v", verifier.Target())
	}
	entry := f.entries[0]
	metadata := cloudflare.VersionMetadata{
		ID: "44444444-4444-4444-8444-444444444444", Tag: entry.revision[:12],
		Message: entry.fingerprint[:12] + " artifacts:" + entry.artifacts[:12],
	}
	artifact := cloudflare.WorkerArtifactEvidence{
		AccountID: mockTimerVersionAccount, Worker: hostbridge.MockTimerR4RehearsalWorkerName,
		VersionID: metadata.ID, MainModule: "index.js", ModuleInventorySHA256: originalInventoryDigest(entry.modules),
		Modules: entry.modules, Tag: metadata.Tag, Message: metadata.Message,
		TagPresent: metadata.Tag != "", MessagePresent: metadata.Message != "",
	}
	artifacts, config, verified, err := verifier.VerifyVersion(context.Background(), metadata, artifact)
	if err != nil || !verified || artifacts != entry.artifacts || config != entry.config {
		t.Fatalf("R4 preview original not bound: artifacts=%q config=%q verified=%t err=%v", artifacts, config, verified, err)
	}
}

func TestLoadOriginalRejectsUnsafeR4Custody(t *testing.T) {
	cases := map[string]func(t *testing.T, f *custodyTestFixture){
		"missing custody fields": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				delete(entries[0], "custody_file")
				delete(entries[0], "custody_sha256")
			})
		},
		"partial custody fields": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { delete(entries[0], "custody_sha256") })
		},
		"custody path collides with receipt": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) {
				entries[0]["custody_file"] = entries[0]["receipt_file"]
				entries[0]["custody_sha256"] = entries[0]["receipt_sha256"]
			})
		},
		"custody file content changed": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteCustody(t, 0, f.custodyRaw(t, 0)+" ", false)
		},
		"custody digest mismatch": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteIndex(t, func(entries []map[string]any) { entries[0]["custody_sha256"] = strings.Repeat("0", 64) })
		},
		"custody file mode unsafe": func(t *testing.T, f *custodyTestFixture) {
			if err := os.Chmod(f.entries[0].custodyPath, 0o644); err != nil {
				t.Fatal(err)
			}
		},
		"candidate receipt content changed": func(t *testing.T, f *custodyTestFixture) {
			f.rewriteReceipt(t, 0, f.receiptRaw(t, 0)+" ", true)
		},
		"production entry with custody fields": func(t *testing.T, f *custodyTestFixture) {
			path := filepath.Join(f.dir, "unused-custody.json")
			writeCustodyTestFile(t, path, "{}", 0o600)
			f.entries[0].custodyPath = path
			f.entries[0].custodySHA = sha256Hex([]byte("{}"))
			f.writeConfig(t)
		},
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			f := fixtureForCase(name, t)
			mutate(t, f)
			if verifier, err := LoadOriginalMockTimerVersionVerifier(f.configPath); err == nil || verifier != nil {
				t.Fatal("invalid R4 or custody-flavored protected custody accepted")
			}
		})
	}
}

func fixtureForCase(name string, t *testing.T) *custodyTestFixture {
	t.Helper()
	if name == "production entry with custody fields" {
		return newCustodyTestFixture(t)
	}
	return newR4CustodyTestFixture(t)
}

func TestOriginalMockTimerR4VersionFromCustodyRejectsUnsafeBindings(t *testing.T) {
	f := newR4CustodyTestFixture(t)
	entry := f.entries[0]
	configRaw := f.configFileRaw(t, 0)
	receiptRaw, custodyRaw := f.receiptRaw(t, 0), f.custodyRaw(t, 0)
	if original, _, err := originalMockTimerR4VersionFromCustody([]byte(custodyRaw), []byte(receiptRaw), []byte(configRaw), entry.config); err != nil ||
		original.Tag != entry.revision[:12] || original.ArtifactsSHA256 != entry.artifacts || original.ConfigSHA256 != entry.config {
		t.Fatalf("valid R4 custody rejected: original=%+v err=%v", original, err)
	}
	replace := func(raw, old, replacement string) string {
		t.Helper()
		if !strings.Contains(raw, old) {
			t.Fatalf("fixture raw missing %q", old)
		}
		return strings.Replace(raw, old, replacement, 1)
	}
	zero := strings.Repeat("0", 64)
	mutations := map[string]struct{ receipt, custody string }{
		"preview wrong kind": {receipt: replace(receiptRaw, `"kind": "members-preview-build-v1"`, `"kind": "members-production-build-v1"`)},
		"preview dirty":      {receipt: replace(receiptRaw, `"sourceDirty": false`, `"sourceDirty": true`)},
		"preview unknown field": {receipt: replace(receiptRaw, `"kind": "members-preview-build-v1",`,
			`"kind": "members-preview-build-v1", "unexpected": true,`)},
		"preview config digest": {receipt: replace(receiptRaw, `"configSha256": "`+entry.config+`"`, `"configSha256": "`+zero+`"`)},
		"custody wrong kind":    {custody: replace(custodyRaw, `"kind": "members-preview-custody-v1"`, `"kind": "other"`)},
		"custody dirty":         {custody: replace(custodyRaw, `"sourceDirty": false`, `"sourceDirty": true`)},
		"custody unknown field": {custody: replace(custodyRaw, `"kind": "members-preview-custody-v1",`,
			`"kind": "members-preview-custody-v1", "unexpected": true,`)},
		"custody config digest": {custody: replace(custodyRaw, `"configSha256": "`+entry.config+`"`,
			`"configSha256": "`+zero+`"`)},
		"custody source revision": {custody: replace(custodyRaw, `"sourceRevision": "`+entry.revision+`"`,
			`"sourceRevision": "`+strings.Repeat("a", 39)+`b"`)},
		"custody source fingerprint": {custody: replace(custodyRaw, `"sourceFingerprint": "`+entry.fingerprint+`"`,
			`"sourceFingerprint": "`+strings.Repeat("c", 63)+`d"`)},
		"custody build receipt hash": {custody: replace(custodyRaw, `"buildReceiptSha256": "`+sha256Hex([]byte(receiptRaw))+`"`,
			`"buildReceiptSha256": "`+zero+`"`)},
		"custody wrangler hash": {custody: replace(custodyRaw, `"wranglerConfigSha256": "`+sha256Hex([]byte(configRaw))+`"`,
			`"wranglerConfigSha256": "`+zero+`"`)},
		"custody artifacts digest": {custody: replace(custodyRaw, `"artifactsSha256": "`+entry.artifacts+`"`,
			`"artifactsSha256": "`+zero+`"`)},
		"custody profile mismatch": {custody: replace(custodyRaw, `"profileSha256": "`+strings.Repeat("9", 64)+`"`,
			`"profileSha256": "`+zero+`"`)},
		"custody original prefix": {custody: replace(custodyRaw, `"prefix": "/__r4-original-160"`, `"prefix": "/__other"`)},
		"custody original files":  {custody: replace(custodyRaw, `"files": 71`, `"files": 70`)},
		"custody original bytes":  {custody: replace(custodyRaw, `"bytes": 2853286`, `"bytes": 1`)},
		"custody original malformed list hash": {custody: replace(custodyRaw, `"listSha256": "`+strings.Repeat("6", 64)+`"`,
			`"listSha256": "not-a-digest"`)},
	}
	for name, mutation := range mutations {
		t.Run(name, func(t *testing.T) {
			receipt, custody := receiptRaw, custodyRaw
			if mutation.receipt != "" {
				receipt = mutation.receipt
			}
			if mutation.custody != "" {
				custody = mutation.custody
			}
			if _, _, err := originalMockTimerR4VersionFromCustody([]byte(custody), []byte(receipt), []byte(configRaw), entry.config); err == nil {
				t.Fatal("invalid R4 custody binding accepted")
			}
		})
	}
}

func TestVerifyMockTimerReceiptFilesRejectsUnsafePaths(t *testing.T) {
	digest := sha256Hex([]byte(`{"../escape.txt":"` + strings.Repeat("1", 64) + `"}`))
	if err := verifyMockTimerReceiptFiles([]byte(`{"../escape.txt":"`+strings.Repeat("1", 64)+`"}`), digest); err == nil {
		t.Fatal("escaping path accepted")
	}
	duplicate := `{"a.txt":"` + strings.Repeat("1", 64) + `","a.txt":"` + strings.Repeat("2", 64) + `"}`
	if err := verifyMockTimerReceiptFiles([]byte(duplicate), sha256Hex([]byte(duplicate))); err == nil {
		t.Fatal("duplicate file path accepted")
	}
	if err := verifyMockTimerReceiptFiles([]byte(`{"a.txt":`+`"`+strings.Repeat("1", 64)+`"} `), strings.Repeat("1", 64)); err == nil {
		t.Fatal("trailing garbage accepted")
	}
}
