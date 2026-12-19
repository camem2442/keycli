//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/effectgateway"
	"github.com/camem2442/keycli/internal/hostbridge"
)

type installedMockTimerModule struct {
	name, contentType string
	content           []byte
}

type installedMockTimerCustodyEntry struct {
	filesRaw                              string
	artifacts, config                     string
	modules                               []installedMockTimerModule
	mainModule                            string
	revision, fingerprint                 string
	tag, message                          string
	receiptPath, configPath, manifestPath string
}

func installedMockTimerDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

func installedMockTimerCustody(t *testing.T, dir, prefix, revision, fingerprint, moduleSeed string) (*installedMockTimerCustodyEntry, string, string) {
	t.Helper()
	entry := &installedMockTimerCustodyEntry{
		revision: revision, fingerprint: fingerprint,
		mainModule: "index.js",
		modules: []installedMockTimerModule{
			{name: "index.js", contentType: "application/javascript+module", content: []byte("mocktimer-" + moduleSeed + "-index")},
			{name: "assets/worker.js", contentType: "application/javascript+module", content: []byte("mocktimer-" + moduleSeed + "-worker")},
		},
	}
	appDigest := installedMockTimerDigest([]byte("asset-" + moduleSeed))
	indexDigest := installedMockTimerDigest([]byte("index-" + moduleSeed))
	entry.filesRaw = fmt.Sprintf(`{"assets/app.js":"%s","index.html":"%s"}`, appDigest, indexDigest)
	entry.artifacts = installedMockTimerDigest([]byte(entry.filesRaw))
	// The deployment config is shared by both versions, so its normalized
	// digest equals the single plan configSha256.
	configRaw := fmt.Sprintf(`{"account_id":%q,"assets":{"binding":"ASSETS","directory":"./dist","run_worker_first":true},"compatibility_flags":["nodejs_compat"],"d1_databases":[{"binding":"DB","migrations_dir":"workers/migrations-members"}],"main":"workers/src/index.ts","name":%q,"vars":{"ENVIRONMENT":"production","LEGACY_ROUTING":"on","SOURCE_REVISION":%q}}`,
		hostbridge.MockTimerAccountID, hostbridge.MockTimerProductionWorkerName, strings.Repeat("a", 40))
	entry.config = installedMockTimerDigest([]byte(configRaw))
	receiptRaw := fmt.Sprintf(`{"kind":"members-production-build-v1","sourceRevision":%q,"sourceFingerprint":%q,"sourceDirty":false,"sourceDateEpoch":"0","profileSha256":%q,"configSha256":%q,"artifactsSha256":%q,"files":%s,"recoveryEntry":%q,"preservedRecoveryEntries":[],"priorReleaseRetention":{"status":"PASS_CARRIED_INTO_DIST_ONLY"},"priorReleaseRetentionSha256":%q}`,
		revision, fingerprint, strings.Repeat("9", 64), entry.config, entry.artifacts, entry.filesRaw,
		"member-reload-"+revision+".html", strings.Repeat("8", 64))
	receiptSHA := installedMockTimerDigest([]byte(receiptRaw))
	// Build the module manifest after the receipt digest is known.
	modules := make([]map[string]any, 0, len(entry.modules))
	for _, module := range entry.modules {
		modules = append(modules, map[string]any{
			"name": module.name, "content_type": module.contentType,
			"size": len(module.content), "sha256": installedMockTimerDigest(module.content),
		})
	}
	manifestRaw, err := json.Marshal(map[string]any{
		"v": 1, "account_id": hostbridge.MockTimerAccountID, "worker_name": hostbridge.MockTimerProductionWorkerName,
		"source_revision": revision, "build_receipt_sha256": receiptSHA,
		"profile_sha256": strings.Repeat("9", 64), "config_sha256": entry.config,
		"artifacts_sha256": entry.artifacts, "main_module": entry.mainModule, "modules": modules,
	})
	if err != nil {
		t.Fatal(err)
	}
	entry.receiptPath = filepath.Join(dir, prefix+"-receipt.json")
	entry.configPath = filepath.Join(dir, prefix+"-wrangler.json")
	entry.manifestPath = filepath.Join(dir, prefix+"-modules.json")
	for path, contents := range map[string]string{
		entry.receiptPath: receiptRaw, entry.configPath: configRaw, entry.manifestPath: string(manifestRaw),
	} {
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	entry.tag, entry.message = revision[:12], fingerprint[:12]+" artifacts:"+entry.artifacts[:12]
	return entry, receiptSHA, installedMockTimerDigest(manifestRaw)
}

type installedMockTimerPlanBody struct {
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

func installedMockTimerPlan(t *testing.T, candidate, previous *installedMockTimerCustodyEntry, previousVersionID string) []byte {
	t.Helper()
	body := installedMockTimerPlanBody{
		Schema: "mocktimer-worker-version-plan/v1", AccountID: hostbridge.MockTimerAccountID,
		WorkerName: hostbridge.MockTimerProductionWorkerName,
		Head:       strings.Repeat("a", 40), Previous: strings.Repeat("b", 40),
		SourceFingerprint: strings.Repeat("c", 64), PreviousFingerprint: strings.Repeat("d", 64),
		ArtifactsSHA256: candidate.artifacts, ConfigSHA256: candidate.config,
		PreviousArtifactsSHA256: previous.artifacts, PreviousVersionID: previousVersionID,
		OperationID: "mt-fixture", Tag: strings.Repeat("a", 12),
		Message:         strings.Repeat("c", 12) + " artifacts:" + candidate.artifacts[:12],
		PreviousTag:     strings.Repeat("b", 12),
		PreviousMessage: strings.Repeat("d", 12) + " artifacts:" + previous.artifacts[:12],
		TrafficPercent:  100, DeployAuthorized: false,
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	digest := installedMockTimerDigest(encoded)
	plan, err := json.Marshal(struct {
		installedMockTimerPlanBody
		PlanDigest string `json:"planDigest"`
	}{installedMockTimerPlanBody: body, PlanDigest: digest})
	if err != nil {
		t.Fatal(err)
	}
	return plan
}

type installedMockTimerAPI struct {
	account, worker, deploymentID, previousID, candidateID, unrelatedID string
	previousTag, previousMessage, candidateTag, candidateMessage        string
	uploadMarker, deployMarker, readToken                               string
	modules                                                             map[string][]installedMockTimerModule
}

func (a *installedMockTimerAPI) tags(id string) (string, string) {
	switch id {
	case a.previousID:
		return a.previousTag, a.previousMessage
	case a.candidateID:
		return a.candidateTag, a.candidateMessage
	default:
		return strings.Repeat("0", 12), "other-version"
	}
}

func (a *installedMockTimerAPI) active() string {
	if _, err := os.Stat(a.deployMarker); err == nil {
		return a.candidateID
	}
	return a.previousID
}

func (a *installedMockTimerAPI) latest() []string {
	ids := []string{a.unrelatedID, a.previousID}
	if _, err := os.Stat(a.uploadMarker); err == nil {
		ids = append(ids, a.candidateID)
	}
	return ids
}

func (a *installedMockTimerAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+a.readToken {
		http.Error(w, "denied", http.StatusForbidden)
		return
	}
	write := func(result any) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
	}
	accountWorker := "/accounts/" + a.account + "/workers/scripts/" + a.worker
	versionPrefix := "/accounts/" + a.account + "/workers/workers/" + a.worker + "/versions/"
	switch {
	case r.URL.Path == accountWorker+"/deployments":
		write(map[string]any{"deployments": []any{map[string]any{
			"id": a.deploymentID, "versions": []any{map[string]any{"version_id": a.active(), "percentage": 100}},
		}}})
	case r.URL.Path == accountWorker+"/versions":
		items := make([]any, 0, 3)
		for _, id := range a.latest() {
			items = append(items, map[string]any{"id": id})
		}
		write(map[string]any{"items": items})
	case strings.HasPrefix(r.URL.Path, accountWorker+"/versions/"):
		id := strings.TrimPrefix(r.URL.Path, accountWorker+"/versions/")
		write(map[string]any{"id": id, "resources": map[string]any{"bindings": []any{}}})
	case strings.HasPrefix(r.URL.Path, versionPrefix):
		id := strings.TrimPrefix(r.URL.Path, versionPrefix)
		tag, message := a.tags(id)
		annotations := map[string]any{"workers/tag": tag, "workers/message": message}
		if r.URL.Query().Get("include") == "modules" {
			modules := make([]any, 0, len(a.modules[id]))
			for _, module := range a.modules[id] {
				modules = append(modules, map[string]any{
					"name": module.name, "content_type": module.contentType,
					"content_base64": base64.StdEncoding.EncodeToString(module.content),
				})
			}
			write(map[string]any{"id": id, "main_module": "index.js", "annotations": annotations,
				"assets": map[string]any{"config": map[string]any{
					"base_path": "/", "html_handling": "none",
					"not_found_handling": "404-page", "run_worker_first": true,
				}},
				"modules": modules})
			return
		}
		write(map[string]any{"id": id, "annotations": annotations})
	default:
		http.NotFound(w, r)
	}
}

func TestInstalledOperationalMockTimerGateway(t *testing.T) {
	infra := os.Getenv("KEYCLI_TEST_WORKSPACE_INFRA")
	if infra == "" {
		t.Skip("set KEYCLI_TEST_WORKSPACE_INFRA to a checkout with the mutation coordinator")
	}
	infra, err := filepath.Abs(infra)
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("../../internal/effectgateway/testdata/mocktimer_authority.py")
	if err != nil {
		t.Fatal(err)
	}
	dir := gatewayTempDir(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	live := filepath.Join(dir, "installed-live")
	link := "-X github.com/camem2442/keycli/internal/effectgateway.channel=operational"
	if runtime.GOOS == "darwin" && strings.HasPrefix(runtime.Version(), "go1.22") {
		link += " -linkmode=external"
	}
	if out, err := exec.CommandContext(ctx, "go", "build", "-tags", "kc_testhooks", "-ldflags", link, "-o", live, ".").CombinedOutput(); err != nil {
		t.Fatalf("build gateway: %v (%s)", err, out)
	}
	baseEnv := func(enable string, origin string) []string {
		result := make([]string, 0, len(os.Environ())+2)
		for _, value := range os.Environ() {
			if strings.HasPrefix(value, effectgateway.ProviderEffectsEnv+"=") ||
				strings.HasPrefix(value, "KC_TEST_CLOUDFLARE_API_ORIGIN=") {
				continue
			}
			result = append(result, value)
		}
		result = append(result, effectgateway.ProviderEffectsEnv+"="+enable)
		if origin != "" {
			result = append(result, "KC_TEST_CLOUDFLARE_API_ORIGIN="+origin)
		}
		return result
	}
	fail := func(expected string, args ...string) {
		t.Helper()
		cmd := exec.CommandContext(ctx, live, args...)
		cmd.Env = baseEnv("enabled", "")
		out, err := cmd.CombinedOutput()
		if err == nil || !bytes.Contains(out, []byte(expected)) || bytes.Contains(out, []byte(dir)) {
			t.Fatalf("unexpected startup result: %v (%s)", err, out)
		}
	}
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("startup fixture requires /usr/bin/sqlite3")
	}
	write := func(path string, body any, mode os.FileMode) {
		t.Helper()
		var raw []byte
		if text, ok := body.(string); ok {
			raw = []byte(text)
		} else {
			var err error
			raw, err = json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(path, raw, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	stateRoot := filepath.Join(dir, "state")
	journalPath := filepath.Join(dir, "journal")
	for _, path := range []string{stateRoot, journalPath} {
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	const (
		previousID  = "11111111-1111-4111-8111-111111111111"
		candidateID = "22222222-2222-4222-8222-222222222222"
		unrelatedID = "44444444-4444-4444-8444-444444444444"
	)
	previous, previousReceipt, previousManifest := installedMockTimerCustody(t, dir, "previous", strings.Repeat("b", 40), strings.Repeat("d", 64), "previous")
	candidate, candidateReceipt, candidateManifest := installedMockTimerCustody(t, dir, "candidate", strings.Repeat("a", 40), strings.Repeat("c", 64), "candidate")
	custodyPath := filepath.Join(dir, "custody.json")
	write(custodyPath, map[string]any{"v": 1, "originals": []any{
		map[string]any{
			"receipt_file": previous.receiptPath, "receipt_sha256": previousReceipt,
			"config_file": previous.configPath, "config_sha256": previous.config,
			"config_root": dir, "module_manifest_file": previous.manifestPath,
			"module_manifest_sha256": previousManifest,
		},
		map[string]any{
			"receipt_file": candidate.receiptPath, "receipt_sha256": candidateReceipt,
			"config_file": candidate.configPath, "config_sha256": candidate.config,
			"config_root": dir, "module_manifest_file": candidate.manifestPath,
			"module_manifest_sha256": candidateManifest,
		},
	}}, 0o600)
	planRaw := installedMockTimerPlan(t, candidate, previous, previousID)
	planPath := filepath.Join(stateRoot, "plan.json")
	write(planPath, string(planRaw), 0o600)

	// Python fixture paths. The test directory sits under /private/tmp.
	authoritySocket := filepath.Join(dir, "a.sock")
	guardSocket := filepath.Join(dir, "g.sock")
	uploadMarker, deployMarker := filepath.Join(dir, "uploaded"), filepath.Join(dir, "deployed")
	guardPIDPath := filepath.Join(stateRoot, "guard.pid")
	python := exec.CommandContext(ctx, "python3", "-B", script,
		stateRoot, journalPath, authoritySocket, guardSocket, uploadMarker, deployMarker, planPath, guardPIDPath)
	python.Dir = infra
	python.Env = append(os.Environ(),
		"PYTHONPATH="+infra+string(os.PathListSeparator)+filepath.Join(infra, "tests"))
	python.Stderr = os.Stderr
	stdout, err := python.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := python.Start(); err != nil {
		t.Fatal(err)
	}
	finished := false
	defer func() {
		if !finished {
			_ = python.Process.Kill()
			_ = python.Wait()
		}
	}()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatalf("MockTimer authority fixture produced no ready line: %v", scanner.Err())
	}
	var ready struct {
		Upload   hostbridge.AuthorityBinding `json:"upload"`
		Activate hostbridge.AuthorityBinding `json:"activate"`
		PID      int                         `json:"pid"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	uid := uint32(os.Geteuid())
	canonical := hostbridge.MockTimerAccountID + "/" + hostbridge.MockTimerProductionWorkerName
	registrations := []map[string]any{
		{
			"goal_id": ready.Upload.GoalID, "mutation_id": ready.Upload.MutationID,
			"operation": ready.Upload.Operation, "writer_generation": ready.Upload.WriterGeneration,
			"owner": ready.Upload.Owner, "session": ready.Upload.Session,
			"provider": "cloudflare", "provider_operation": hostbridge.MockTimerUpload,
			"canonical_target": canonical, "resource_digest": ready.Upload.ResourceDigest,
			"plan_digest": ready.Upload.PlanDigest, "grant_digest": ready.Upload.GrantDigest,
		},
		{
			"goal_id": ready.Activate.GoalID, "mutation_id": ready.Activate.MutationID,
			"operation": ready.Activate.Operation, "writer_generation": ready.Activate.WriterGeneration,
			"owner": ready.Activate.Owner, "session": ready.Activate.Session,
			"provider": "cloudflare", "provider_operation": hostbridge.MockTimerActivate,
			"canonical_target": canonical, "resource_digest": ready.Activate.ResourceDigest,
			"plan_digest": ready.Activate.PlanDigest, "grant_digest": ready.Activate.GrantDigest,
		},
	}
	authorityPath := filepath.Join(dir, "authority.json")
	write(authorityPath, map[string]any{
		"v": 1, "socket_path": authoritySocket, "socket_uid": uid, "registrations": registrations,
		"guarded_execution": map[string]any{
			"socket_path": guardSocket, "socket_uid": uid, "socket_pid": ready.PID,
		},
	}, 0o600)
	productPath := filepath.Join(dir, "product.json")
	write(productPath, map[string]any{
		"v": 1,
		"operations": []any{
			map[string]any{"goal_id": ready.Upload.GoalID, "mutation_id": ready.Upload.MutationID},
			map[string]any{"goal_id": ready.Activate.GoalID, "mutation_id": ready.Activate.MutationID},
		},
		"mocktimer_version": map[string]any{
			"plan_file": planPath, "upload_grant_digest": ready.Upload.GrantDigest,
			"activation_grant_digest": ready.Activate.GrantDigest,
		},
	}, 0o600)
	readPath := filepath.Join(dir, "reads.json")
	bindingValue := func(b hostbridge.AuthorityBinding) map[string]any {
		return map[string]any{
			"goal_id": b.GoalID, "mutation_id": b.MutationID, "writer_generation": b.WriterGeneration,
			"owner": b.Owner, "session": b.Session, "provider": b.Provider, "operation": b.Operation,
			"resource_digest": b.ResourceDigest, "target_digest": b.TargetDigest,
			"plan_digest": b.PlanDigest, "grant_digest": b.GrantDigest,
		}
	}
	write(readPath, map[string]any{"v": 1, "grants": []any{
		map[string]any{
			"binding": bindingValue(ready.Upload), "owner": ready.Upload.Owner,
			"session": ready.Upload.Session, "generation": ready.Upload.WriterGeneration,
			"action": effectgateway.ReadStatus, "grant_digest": strings.Repeat("c", 64),
			"provider_identity_digest": strings.Repeat("d", 64), "expires_at": time.Now().UTC().Add(time.Hour),
		},
	}}, 0o600)

	readToken, writeToken := "synthetic-md-read-token", "synthetic-md-write-token"
	readTokenPath, writeTokenPath := filepath.Join(dir, "read.token"), filepath.Join(dir, "write.token")
	write(readTokenPath, readToken+"\n", 0o600)
	write(writeTokenPath, writeToken+"\n", 0o600)
	configPath := filepath.Join(dir, "wrangler.json")
	write(configPath, "{}\n", 0o600)
	uploadArgv, deployArgv, envLog := filepath.Join(dir, "upload.argv"), filepath.Join(dir, "deploy.argv"), filepath.Join(dir, "wrangler.env")
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	wranglerPath := filepath.Join(dir, "wrangler")
	wranglerBody := "#!/bin/sh\n" +
		"env > " + quote(envLog) + "\n" +
		"if [ \"$1\" = \"versions\" ] && [ \"$2\" = \"upload\" ]; then\n" +
		"  printf '%s\\n' \"$@\" > " + quote(uploadArgv) + "\n" +
		"  : > " + quote(uploadMarker) + "\n" +
		"  exit 0\n" +
		"fi\n" +
		"if [ \"$1\" = \"versions\" ] && [ \"$2\" = \"deploy\" ]; then\n" +
		"  printf '%s\\n' \"$@\" > " + quote(deployArgv) + "\n" +
		"  : > " + quote(deployMarker) + "\n" +
		"  exit 0\n" +
		"fi\n" +
		"exit 9\n"
	write(wranglerPath, wranglerBody, 0o700)
	hostConfigPath := filepath.Join(dir, "mocktimer-host.json")
	hostConfig := map[string]any{
		"v": 1, "read_token_file": readTokenPath, "write_token_file": writeTokenPath,
		"original_custody_file": custodyPath, "wrangler_path": wranglerPath,
		"wrangler_sha256": installedMockTimerDigest([]byte(wranglerBody)),
		"config_path":     configPath, "work_directory": dir,
		"env": []any{"PATH=/usr/bin:/bin", "HOME=" + dir, "CI=1"},
	}
	write(hostConfigPath, hostConfig, 0o600)
	if err := os.Chmod(filepath.Join(stateRoot, "claim.sqlite3"), 0o600); err != nil {
		t.Fatal(err)
	}
	api := &installedMockTimerAPI{
		account: hostbridge.MockTimerAccountID, worker: hostbridge.MockTimerProductionWorkerName,
		deploymentID: "99999999-9999-4999-8999-999999999999",
		previousID:   previousID, candidateID: candidateID, unrelatedID: unrelatedID,
		previousTag: previous.tag, previousMessage: previous.message,
		candidateTag: candidate.tag, candidateMessage: candidate.message,
		uploadMarker: uploadMarker, deployMarker: deployMarker, readToken: readToken,
		modules: map[string][]installedMockTimerModule{previousID: previous.modules, candidateID: candidate.modules},
	}
	server := httptest.NewServer(api)
	defer server.Close()

	address, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := address.Addr().String()
	_ = address.Close()
	keyPath := filepath.Join(dir, "key")
	args := []string{"-provider", "live", "-addr", addr,
		"-authority-config", authorityPath, "-product-config", productPath,
		"-read-config", readPath, "-mocktimer-host-config", hostConfigPath,
		"-journal", journalPath, "-claims", filepath.Join(stateRoot, "claim.sqlite3"),
		"-key-out", keyPath, "-goal", ready.Upload.GoalID, "-owner", ready.Upload.Owner,
		"-session", ready.Upload.Session, "-generation", strconv.FormatInt(ready.Upload.WriterGeneration, 10)}

	withoutFlag := func(input []string, name string) []string {
		out := make([]string, 0, len(input))
		for i := 0; i < len(input); {
			if input[i] == name {
				i += 2
				continue
			}
			out = append(out, input[i])
			i++
		}
		return out
	}
	withFlag := func(input []string, name, value string) []string {
		return append(withoutFlag(input, name), name, value)
	}
	fail("operational options are unavailable in synthetic mode", "-provider", "synthetic",
		"-mocktimer-host-config", hostConfigPath, "-journal", journalPath)
	fail("invalid or unsafe operational provider configuration", withoutFlag(args, "-mocktimer-host-config")...)
	fail("invalid or unsafe operational MockTimer host configuration", withFlag(args, "-mocktimer-host-config", filepath.Join(dir, "missing-host.json"))...)
	malformed := filepath.Join(dir, "malformed-host.json")
	write(malformed, "{}", 0o600)
	fail("invalid or unsafe operational MockTimer host configuration", withFlag(args, "-mocktimer-host-config", malformed)...)
	write(writeTokenPath, readToken+"\n", 0o600)
	fail("invalid or unsafe operational MockTimer host configuration", args...)
	write(writeTokenPath, writeToken+"\n", 0o600)
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Fatalf("invalid startup issued key: %v", err)
	}

	cmd := exec.CommandContext(ctx, live, args...)
	cmd.Env = baseEnv("enabled", server.URL)
	var output bytes.Buffer
	cmd.Stdout, cmd.Stderr = &output, &output
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(guardPIDPath, []byte(strconv.Itoa(cmd.Process.Pid)), 0o600); err != nil {
		t.Fatal(err)
	}
	stopped := false
	stop := func() {
		if stopped {
			return
		}
		stopped = true
		_ = cmd.Process.Signal(os.Interrupt)
		if err := cmd.Wait(); err != nil {
			t.Errorf("gateway exit: %v (%s)", err, output.String())
		}
		for _, secret := range []string{dir, readToken, writeToken} {
			if strings.Contains(output.String(), secret) {
				t.Error("operational MockTimer logs leaked private information")
			}
		}
	}
	t.Cleanup(stop)
	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	base := "http://" + addr
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		res, err := client.Get(base + "/health")
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK && readErr == nil && string(body) == "{\"status\":\"ok\",\"gateway\":true}\n" {
			break
		}
		if time.Now().After(deadline.Add(-100 * time.Millisecond)) {
			t.Fatalf("installed MockTimer gateway did not become healthy: %s", output.String())
		}
	}
	post := func(endpoint string, payload any) (int, []byte) {
		t.Helper()
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		res, err := client.Post(base+endpoint, "application/json", bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		body, _ := io.ReadAll(res.Body)
		return res.StatusCode, body
	}
	key, err := effectgateway.ReadSessionKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	requestFor := func(binding hostbridge.AuthorityBinding, operation, action string) effectgateway.Request {
		return effectgateway.Request{
			GoalID: binding.GoalID, MutationID: binding.MutationID, Generation: binding.WriterGeneration,
			Owner: binding.Owner, Session: binding.Session, Provider: binding.Provider,
			Operation: operation, Action: action, TargetDigest: binding.TargetDigest,
			PlanDigest: binding.PlanDigest, GrantDigest: binding.GrantDigest,
			ExpiresAt: time.Now().UTC().Add(45 * time.Second),
		}
	}
	upload := requestFor(ready.Upload, hostbridge.MockTimerUpload, hostbridge.ActionStage)
	missingOperation := upload
	missingOperation.Operation = ""
	if status, body := post("/submit", effectgateway.Sign(missingOperation, key)); status != http.StatusBadRequest || !bytes.Contains(body, []byte("INVALID_REQUEST")) {
		t.Fatalf("missing MockTimer operation: HTTP %d %s", status, body)
	}
	status, body := post("/submit", effectgateway.Sign(upload, key))
	if status != http.StatusOK {
		t.Fatalf("upload HTTP %d: %s", status, body)
	}
	var receipt effectgateway.Receipt
	if err := json.Unmarshal(body, &receipt); err != nil || receipt.Status != effectgateway.StatusApplied ||
		receipt.ProviderCalls != 1 || receipt.AuthoritySettlement != effectgateway.SettlementDone ||
		receipt.OperationState != string(journal.Acknowledged) || receipt.ProofDigest == "" {
		t.Fatalf("upload receipt: %+v %v", receipt, err)
	}
	if _, err := os.Stat(uploadMarker); err != nil {
		t.Fatalf("upload did not reach pinned provider process: %v", err)
	}
	if _, err := os.Stat(deployMarker); !os.IsNotExist(err) {
		t.Fatal("upload changed the active deployment")
	}
	record, err := (journal.Store{Root: journalPath}).Status(upload.MutationID)
	if err != nil || record.State != journal.Acknowledged || record.Binding == nil || *record.Binding != ready.Upload {
		t.Fatalf("upload journal: %+v %v", record, err)
	}
	if status, body := post("/submit", effectgateway.Sign(upload, key)); status != http.StatusOK {
		t.Fatalf("upload duplicate HTTP %d: %s", status, body)
	} else {
		var duplicate effectgateway.Receipt
		if err := json.Unmarshal(body, &duplicate); err != nil || duplicate.Status != effectgateway.StatusDuplicate ||
			duplicate.ProviderCalls != 0 || duplicate.MutationID != upload.MutationID {
			t.Fatalf("upload duplicate receipt: %+v %v", duplicate, err)
		}
	}
	activate := requestFor(ready.Activate, hostbridge.MockTimerActivate, hostbridge.ActionIssue)
	status, body = post("/submit", effectgateway.Sign(activate, key))
	if status != http.StatusOK {
		t.Fatalf("activate HTTP %d: %s", status, body)
	}
	if err := json.Unmarshal(body, &receipt); err != nil || receipt.Status != effectgateway.StatusApplied ||
		receipt.ProviderCalls != 1 || receipt.AuthoritySettlement != effectgateway.SettlementDone ||
		receipt.OperationState != string(journal.Acknowledged) || receipt.ProofDigest == "" {
		t.Fatalf("activate receipt: %+v %v", receipt, err)
	}
	if _, err := os.Stat(deployMarker); err != nil {
		t.Fatalf("activation did not reach pinned provider process: %v", err)
	}
	record, err = (journal.Store{Root: journalPath}).Status(activate.MutationID)
	if err != nil || record.State != journal.Acknowledged || record.Binding == nil || *record.Binding != ready.Activate {
		t.Fatalf("activation journal: %+v %v", record, err)
	}
	readReq := effectgateway.ReadRequest{
		GoalID: ready.Upload.GoalID, MutationID: ready.Upload.MutationID, Owner: ready.Upload.Owner,
		Session: ready.Upload.Session, Generation: ready.Upload.WriterGeneration,
		ExpiresAt: time.Now().UTC().Add(time.Minute), Action: effectgateway.ReadStatus,
	}
	if status, body := post("/status", effectgateway.SignRead(readReq, key)); status != http.StatusOK {
		t.Fatalf("status HTTP %d: %s", status, body)
	}
	readReq.Action = effectgateway.ReadReconcile
	if status, body := post("/reconcile", effectgateway.SignRead(readReq, key)); status != http.StatusForbidden {
		t.Fatalf("reconcile HTTP %d: %s", status, body)
	}
	uploadArgsRaw, err := os.ReadFile(uploadArgv)
	if err != nil || !bytes.Contains(uploadArgsRaw, []byte("versions\nupload\n")) ||
		!bytes.Contains(uploadArgsRaw, []byte("--tag\n"+candidate.tag+"\n")) ||
		!bytes.Contains(uploadArgsRaw, []byte("--message\n"+candidate.message+"\n")) {
		t.Fatalf("unexpected upload argv: %v %s", err, uploadArgsRaw)
	}
	deployArgsRaw, err := os.ReadFile(deployArgv)
	if err != nil || !bytes.Contains(deployArgsRaw, []byte("versions\ndeploy\n"+candidateID+"@100%\n--yes\n")) {
		t.Fatalf("unexpected deploy argv: %v %s", err, deployArgsRaw)
	}
	envRaw, err := os.ReadFile(envLog)
	if err != nil || !bytes.Contains(envRaw, []byte("CLOUDFLARE_API_TOKEN="+writeToken+"\n")) ||
		!bytes.Contains(envRaw, []byte("CLOUDFLARE_ACCOUNT_ID="+hostbridge.MockTimerAccountID+"\n")) ||
		bytes.Contains(envRaw, []byte("KC_TEST_CLOUDFLARE_API_ORIGIN")) ||
		bytes.Contains(envRaw, []byte(effectgateway.ProviderEffectsEnv)) {
		t.Fatalf("provider process inherited unexpected environment: %v %s", err, envRaw)
	}
	stop()
	wait := make(chan error, 1)
	go func() { wait <- python.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("MockTimer authority fixture: %v", err)
		}
		finished = true
	case <-time.After(10 * time.Second):
		t.Fatal("MockTimer authority fixture did not finish its connection quota")
	}
}
