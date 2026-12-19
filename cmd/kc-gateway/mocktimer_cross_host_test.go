//go:build darwin || linux

package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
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

// Two independent local journal roots simulate two hosts that each keep their
// own local journal. The owner-host Authority is bound to the primary root;
// the second root must be stopped by the existing borrowed-lock identity check
// before any provider process starts, not by a second lock engine.
func TestInstalledOperationalMockTimerGatewayRejectsForeignJournalRoot(t *testing.T) {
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
	if _, err := os.Stat("/usr/bin/sqlite3"); err != nil {
		t.Skip("fixture requires /usr/bin/sqlite3")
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
	journalPath := filepath.Join(dir, "owner-journal")
	foreignJournal := filepath.Join(dir, "foreign-journal")
	for _, path := range []string{stateRoot, journalPath, foreignJournal} {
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

	authoritySocket := filepath.Join(dir, "a.sock")
	guardSocket := filepath.Join(dir, "g.sock")
	uploadMarker, deployMarker := filepath.Join(dir, "uploaded"), filepath.Join(dir, "deployed")
	guardPIDPath := filepath.Join(stateRoot, "guard.pid")
	python := exec.CommandContext(ctx, "python3", "-B", script,
		stateRoot, journalPath, authoritySocket, guardSocket, uploadMarker, deployMarker, planPath, guardPIDPath)
	python.Dir = infra
	python.Env = append(os.Environ(),
		"PYTHONPATH="+infra+string(os.PathListSeparator)+filepath.Join(infra, "tests"),
		"MOCKTIMER_AUTHORITY_CONNECTIONS=2",
		"MOCKTIMER_GUARD_CONNECTIONS=1",
		"MOCKTIMER_SKIP_FINAL_CLAIMS=1")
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
	write(readPath, map[string]any{"v": 1, "grants": []any{
		map[string]any{
			"binding": map[string]any{
				"goal_id": ready.Upload.GoalID, "mutation_id": ready.Upload.MutationID,
				"writer_generation": ready.Upload.WriterGeneration, "owner": ready.Upload.Owner,
				"session": ready.Upload.Session, "provider": ready.Upload.Provider,
				"operation": ready.Upload.Operation, "resource_digest": ready.Upload.ResourceDigest,
				"target_digest": ready.Upload.TargetDigest, "plan_digest": ready.Upload.PlanDigest,
				"grant_digest": ready.Upload.GrantDigest,
			},
			"owner": ready.Upload.Owner, "session": ready.Upload.Session,
			"generation": ready.Upload.WriterGeneration, "action": effectgateway.ReadStatus,
			"grant_digest":             strings.Repeat("c", 64),
			"provider_identity_digest": strings.Repeat("d", 64),
			"expires_at":               time.Now().UTC().Add(time.Hour),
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
	write(hostConfigPath, map[string]any{
		"v": 1, "read_token_file": readTokenPath, "write_token_file": writeTokenPath,
		"original_custody_file": custodyPath, "wrangler_path": wranglerPath,
		"wrangler_sha256": installedMockTimerDigest([]byte(wranglerBody)),
		"config_path":     configPath, "work_directory": dir,
		"env": []any{"PATH=/usr/bin:/bin", "HOME=" + dir, "CI=1"},
	}, 0o600)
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
		"-journal", foreignJournal, "-claims", filepath.Join(stateRoot, "claim.sqlite3"),
		"-key-out", keyPath, "-goal", ready.Upload.GoalID, "-owner", ready.Upload.Owner,
		"-session", ready.Upload.Session, "-generation", strconv.FormatInt(ready.Upload.WriterGeneration, 10)}
	env := make([]string, 0, len(os.Environ())+2)
	for _, value := range os.Environ() {
		if strings.HasPrefix(value, effectgateway.ProviderEffectsEnv+"=") ||
			strings.HasPrefix(value, "KC_TEST_CLOUDFLARE_API_ORIGIN=") {
			continue
		}
		env = append(env, value)
	}
	env = append(env,
		effectgateway.ProviderEffectsEnv+"=enabled",
		"KC_TEST_CLOUDFLARE_API_ORIGIN="+server.URL)
	cmd := exec.CommandContext(ctx, live, args...)
	cmd.Env = env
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
	healthy := false
	for deadline := time.Now().Add(8 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
		res, err := client.Get(base + "/health")
		if err != nil {
			continue
		}
		body, readErr := io.ReadAll(res.Body)
		_ = res.Body.Close()
		if res.StatusCode == http.StatusOK && readErr == nil && string(body) == "{\"status\":\"ok\",\"gateway\":true}\n" {
			healthy = true
			break
		}
	}
	if !healthy {
		t.Fatalf("installed MockTimer gateway did not become healthy: %s", output.String())
	}
	key, err := effectgateway.ReadSessionKeyFile(keyPath)
	if err != nil {
		t.Fatal(err)
	}
	upload := effectgateway.Request{
		GoalID: ready.Upload.GoalID, MutationID: ready.Upload.MutationID, Generation: ready.Upload.WriterGeneration,
		Owner: ready.Upload.Owner, Session: ready.Upload.Session, Provider: ready.Upload.Provider,
		Operation: hostbridge.MockTimerUpload, Action: hostbridge.ActionStage,
		TargetDigest: ready.Upload.TargetDigest, PlanDigest: ready.Upload.PlanDigest,
		GrantDigest: ready.Upload.GrantDigest, ExpiresAt: time.Now().UTC().Add(45 * time.Second),
	}
	raw, err := json.Marshal(effectgateway.Sign(upload, key))
	if err != nil {
		t.Fatal(err)
	}
	res, err := client.Post(base+"/submit", "application/json", bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("foreign journal root request: HTTP %d %s", res.StatusCode, body)
	}
	var receipt effectgateway.Receipt
	if err := json.Unmarshal(body, &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Status == effectgateway.StatusApplied || receipt.OperationState == string(journal.Acknowledged) {
		t.Fatalf("foreign journal root was applied: %+v", receipt)
	}
	if receipt.Status != effectgateway.StatusUnknown || receipt.OperationState != string(journal.UnknownEffect) {
		t.Fatalf("foreign journal root must fail closed as unknown effect: %+v", receipt)
	}
	if _, err := os.Stat(uploadMarker); !os.IsNotExist(err) {
		t.Fatalf("foreign journal root started the pinned provider process: %v", err)
	}
	if _, err := os.Stat(deployMarker); !os.IsNotExist(err) {
		t.Fatalf("foreign journal root changed the active deployment: %v", err)
	}
	for _, path := range []string{uploadArgv, deployArgv, envLog} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatalf("foreign journal root created provider files: %s", path)
		}
	}
	record, err := (journal.Store{Root: foreignJournal}).Status(upload.MutationID)
	if err != nil || record.State != journal.UnknownEffect || record.Binding == nil || *record.Binding != ready.Upload {
		t.Fatalf("foreign journal record: %+v %v", record, err)
	}
	ownerRecord, err := (journal.Store{Root: journalPath}).Status(upload.MutationID)
	if err == nil || ownerRecord.State == journal.Acknowledged {
		t.Fatalf("owner journal observed foreign dispatch: %+v %v", ownerRecord, err)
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
