//go:build darwin || linux

package effectgateway

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/delivery/journal"
	"github.com/camem2442/keycli/internal/hostbridge"
)

// Run with KEYCLI_TEST_WORKSPACE_INFRA pointing at a checkout with the Python
// mutation coordinator and the shared-resource guarded Authority fixtures.
func TestGatewayBoundPythonMockTimerExecution(t *testing.T) {
	infra := os.Getenv("KEYCLI_TEST_WORKSPACE_INFRA")
	if infra == "" {
		t.Skip("set KEYCLI_TEST_WORKSPACE_INFRA to a checkout with the mutation coordinator")
	}
	infra, err := filepath.Abs(infra)
	if err != nil {
		t.Fatal(err)
	}
	script, err := filepath.Abs("testdata/mocktimer_authority.py")
	if err != nil {
		t.Fatal(err)
	}
	env := newMockTimerPortEnv(t, "exit 0", "exit 0")
	raw := mockTimerPortPlan(t)
	h := newHarness(t)
	h.gw.Now = time.Now
	if err := os.Mkdir(h.root, 0700); err != nil {
		t.Fatal(err)
	}
	lockPath := filepath.Join(h.root, ".lock")
	if err := os.WriteFile(lockPath, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(lockPath, 0600); err != nil {
		t.Fatal(err)
	}
	stateRoot := filepath.Join(filepath.Dir(h.root), "mocktimer-authority")
	if err := os.Mkdir(stateRoot, 0700); err != nil {
		t.Fatal(err)
	}
	tmp, err := filepath.EvalSymlinks("/tmp")
	if err != nil {
		t.Fatal(err)
	}
	sockets, err := os.MkdirTemp(tmp, "kc-mocktimer-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(sockets) })
	authoritySocket := filepath.Join(sockets, "authority.sock")
	guardSocket := filepath.Join(sockets, "guard.sock")

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "python3", "-B", script,
		stateRoot, h.root, authoritySocket, guardSocket, env.uploadMarker, env.deployMarker)
	cmd.Dir = infra
	cmd.Env = append(os.Environ(),
		"PYTHONPATH="+infra+string(os.PathListSeparator)+filepath.Join(infra, "tests"))
	cmd.Stderr = os.Stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	finished := false
	defer func() {
		if !finished {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()
	scanner := bufio.NewScanner(stdout)
	if !scanner.Scan() {
		t.Fatalf("authority fixture produced no ready line: %v", scanner.Err())
	}
	var ready struct {
		Upload   hostbridge.AuthorityBinding `json:"upload"`
		Activate hostbridge.AuthorityBinding `json:"activate"`
		PID      int                         `json:"pid"`
	}
	if err := json.Unmarshal(scanner.Bytes(), &ready); err != nil {
		t.Fatal(err)
	}
	if ready.PID != cmd.Process.Pid || ready.Upload.ResourceDigest != ready.Activate.ResourceDigest ||
		ready.Upload.TargetDigest == ready.Activate.TargetDigest ||
		ready.Upload.MutationID != "mt-fixture-upload" || ready.Activate.MutationID != "mt-fixture-activate" {
		t.Fatalf("unexpected MockTimer authority bindings: %+v", ready)
	}

	uid := uint32(os.Geteuid())
	canonical := mockTimerVersionAccount + "/" + mockTimerVersionWorker
	registrations := []map[string]any{
		{
			"goal_id": ready.Upload.GoalID, "mutation_id": ready.Upload.MutationID,
			"operation": ready.Upload.Operation, "writer_generation": ready.Upload.WriterGeneration,
			"owner": ready.Upload.Owner, "session": ready.Upload.Session,
			"provider": ready.Upload.Provider, "provider_operation": hostbridge.MockTimerUpload,
			"canonical_target": canonical, "resource_digest": ready.Upload.ResourceDigest,
			"plan_digest": ready.Upload.PlanDigest, "grant_digest": ready.Upload.GrantDigest,
		},
		{
			"goal_id": ready.Activate.GoalID, "mutation_id": ready.Activate.MutationID,
			"operation": ready.Activate.Operation, "writer_generation": ready.Activate.WriterGeneration,
			"owner": ready.Activate.Owner, "session": ready.Activate.Session,
			"provider": ready.Activate.Provider, "provider_operation": hostbridge.MockTimerActivate,
			"canonical_target": canonical, "resource_digest": ready.Activate.ResourceDigest,
			"plan_digest": ready.Activate.PlanDigest, "grant_digest": ready.Activate.GrantDigest,
		},
	}
	config := map[string]any{
		"v": 1, "socket_path": authoritySocket, "socket_uid": uid, "registrations": registrations,
		"guarded_execution": map[string]any{
			"socket_path": guardSocket, "socket_uid": uid, "socket_pid": ready.PID,
		},
	}
	configRaw, err := json.Marshal(config)
	if err != nil {
		t.Fatal(err)
	}
	configPath := filepath.Join(stateRoot, "authority.json")
	if err := os.WriteFile(configPath, configRaw, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(configPath, 0600); err != nil {
		t.Fatal(err)
	}
	authority, err := LoadLocalAuthority(configPath)
	if err != nil {
		t.Fatalf("load MockTimer host authority: %v", err)
	}
	review, err := ValidateMockTimerVersionEnrollment(raw, ready.Upload.GrantDigest, ready.Activate.GrantDigest, authority)
	if err != nil {
		t.Fatalf("enrollment review: %v", err)
	}
	if review.UploadTargetDigest != ready.Upload.TargetDigest ||
		review.ActivationTargetDigest != ready.Activate.TargetDigest ||
		review.ResourceDigest != ready.Upload.ResourceDigest ||
		review.UploadOperationID != ready.Upload.Operation || review.ActivationOperationID != ready.Activate.Operation ||
		review.UploadGrantDigest != ready.Upload.GrantDigest || review.ActivationGrantDigest != ready.Activate.GrantDigest {
		t.Fatalf("enrollment review mismatch: %+v", review)
	}

	port, err := NewCloudflareMockTimerVersionPort(raw, env.options)
	if err != nil {
		t.Fatal(err)
	}
	executor, err := NewMockTimerVersionExecutor(raw, ready.Upload.GrantDigest, ready.Activate.GrantDigest, port)
	if err != nil {
		t.Fatal(err)
	}
	h.gw.Authority = authority
	h.gw.MockTimerVersions = executor
	h.gw.Provider = nil
	h.claims.snapshot = ClaimSnapshot{
		GoalID: ready.Upload.GoalID, Generation: ready.Upload.WriterGeneration,
		Owner: ready.Upload.Owner, Session: ready.Upload.Session,
		State: "ACTIVE", LeaseExpiresAt: time.Now().Add(time.Minute),
	}
	expiresAt := time.Now().UTC().Add(30 * time.Second)
	requestFor := func(binding hostbridge.AuthorityBinding, operation, action string) Request {
		return Request{
			GoalID: binding.GoalID, MutationID: binding.MutationID, Provider: binding.Provider,
			Operation: operation, Action: action, TargetDigest: binding.TargetDigest,
			PlanDigest: binding.PlanDigest, GrantDigest: binding.GrantDigest,
			Generation: binding.WriterGeneration, Session: binding.Session, Owner: binding.Owner,
			ExpiresAt: expiresAt,
		}
	}
	upload := requestFor(ready.Upload, hostbridge.MockTimerUpload, hostbridge.ActionStage)
	activate := requestFor(ready.Activate, hostbridge.MockTimerActivate, hostbridge.ActionIssue)

	receipt, err := h.gw.Submit(ctx, Sign(upload, []byte(testKey)))
	if err != nil || receipt.Status != StatusApplied || receipt.ProviderCalls != 1 ||
		receipt.AuthoritySettlement != SettlementDone || receipt.OperationState != string(journal.Acknowledged) ||
		receipt.ProofDigest == "" {
		t.Fatalf("upload: %+v %v", receipt, err)
	}
	if _, err := os.Stat(env.deployMarker); !os.IsNotExist(err) {
		t.Fatal("upload changed the active deployment")
	}
	record, err := h.gw.Journal.Status(upload.MutationID)
	if err != nil || record.State != journal.Acknowledged || record.Binding == nil || *record.Binding != ready.Upload {
		t.Fatalf("upload journal: %+v %v", record, err)
	}

	receipt, err = h.gw.Submit(ctx, Sign(activate, []byte(testKey)))
	if err != nil || receipt.Status != StatusApplied || receipt.ProviderCalls != 1 ||
		receipt.AuthoritySettlement != SettlementDone || receipt.OperationState != string(journal.Acknowledged) ||
		receipt.ProofDigest == "" {
		t.Fatalf("activation: %+v %v", receipt, err)
	}
	if _, err := os.Stat(env.deployMarker); err != nil {
		t.Fatalf("activation did not reach pinned provider process: %v", err)
	}
	record, err = h.gw.Journal.Status(activate.MutationID)
	if err != nil || record.State != journal.Acknowledged || record.Binding == nil || *record.Binding != ready.Activate {
		t.Fatalf("activation journal: %+v %v", record, err)
	}

	wait := make(chan error, 1)
	go func() { wait <- cmd.Wait() }()
	select {
	case err := <-wait:
		if err != nil {
			t.Fatalf("authority fixture: %v", err)
		}
		finished = true
	case <-time.After(10 * time.Second):
		t.Fatal("authority fixture did not finish its connection quota")
	}
}
