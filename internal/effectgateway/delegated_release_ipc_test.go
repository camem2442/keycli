//go:build darwin || linux

package effectgateway

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/hostbridge"
	"github.com/camem2442/keycli/internal/target/cloudflare"
)

type markerReleaseWriter struct {
	*workerReleaseFixture
	marker string
}

func (w *markerReleaseWriter) UploadInactive(ctx context.Context, secret []byte, fence func(context.Context) error) error {
	if err := w.workerReleaseFixture.UploadInactive(ctx, secret, fence); err != nil {
		return err
	}
	return os.WriteFile(w.marker, []byte("uploaded"), 0o600)
}

func newDelegatedReleaseFixture(t *testing.T) (*DelegatedRelease, *workerReleaseFixture) {
	t.Helper()
	h, f := newWorkerReleaseFixture(t)
	const deploymentID = "99999999-9999-4999-8999-999999999999"
	f.snapshot.DeploymentID = deploymentID
	marker := filepath.Join(t.TempDir(), "upload-marker")
	opts := h.opts
	opts.Observe = nil
	opts.PreviousDeploymentID = deploymentID
	opts.Write = &markerReleaseWriter{workerReleaseFixture: f, marker: marker}
	reader := &fixedReleaseReader{
		fakeMockTimerRead: &fakeMockTimerRead{
			previousID: h.up.PreviousVersionID, previousTag: h.up.PreviousTag,
			previousMessage: h.up.PreviousMessage, unrelatedID: portUnrelatedID,
			candidateID: portCandidateID, candidateTag: strings.Repeat("a", 12),
			candidateMessage: strings.Repeat("c", 12) + " artifacts:" + strings.Repeat("e", 12),
			uploadMarker:     marker,
		},
		deployment: cloudflare.MockTimerDeployment{
			AccountID: h.up.Target.AccountID, WorkerName: opts.Worker,
			DeploymentID: deploymentID, ActiveVersionID: h.up.PreviousVersionID,
			TrafficPercent: 100, ObservedAt: time.Now().UTC(),
		},
	}
	verifier := &fakeMockTimerVerifier{target: h.up.Target, previousID: h.up.PreviousVersionID,
		candidateID: portCandidateID, previousArtifacts: h.up.PreviousArtifactsSHA256,
		candidateArtifacts: h.up.ArtifactsSHA256, cfg: h.up.ConfigSHA256}
	release, err := NewDelegatedRelease(opts, reader, verifier)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release.eraseValue)
	return release, f
}

func startReleaseIPC(t *testing.T, release *DelegatedRelease) (string, *DelegatedReleaseIPCServer) {
	t.Helper()
	base := releaseTestTempDir(t, "relipc-")
	dir := filepath.Join(base, "host")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "release.sock")
	server, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{
		Release: release, Path: path, UID: uint32(os.Geteuid()),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	t.Cleanup(func() {
		cancel()
		server.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("serve: %v", err)
			}
		case <-time.After(5 * time.Second):
			t.Error("release IPC server did not stop")
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for {
		if info, err := os.Lstat(path); err == nil && info.Mode() == os.ModeSocket|0600 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("release IPC socket did not appear")
		}
		time.Sleep(5 * time.Millisecond)
	}
	return path, server
}

func releaseIPCCall(t *testing.T, path, id, method string, params any) map[string]json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(params)
	if err != nil {
		t.Fatal(err)
	}
	request, err := json.Marshal(map[string]any{"v": 1, "id": id, "method": method, "params": json.RawMessage(raw)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write(request); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	responseRaw, err := readBoundedFrame(conn, releaseIPCMaxResponse)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := strictObjectFields(responseRaw, false)
	if err != nil {
		t.Fatalf("response is not an exact object: %s", responseRaw)
	}
	return fields
}

func releaseIPCRawCall(t *testing.T, path, raw string) map[string]json.RawMessage {
	t.Helper()
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := conn.Write([]byte(raw)); err != nil {
		t.Fatal(err)
	}
	if err := conn.CloseWrite(); err != nil {
		t.Fatal(err)
	}
	responseRaw, err := readBoundedFrame(conn, releaseIPCMaxResponse)
	if err != nil {
		t.Fatal(err)
	}
	fields, err := strictObjectFields(responseRaw, false)
	if err != nil {
		t.Fatalf("response is not an exact object: %s", responseRaw)
	}
	return fields
}

func TestDelegatedReleaseIPCServerRejectsNestedNullsAndDuplicateKeys(t *testing.T) {
	release, _ := newDelegatedReleaseFixture(t)
	path, _ := startReleaseIPC(t, release)
	subject := release.opts.SubjectSHA256
	for name, raw := range map[string]string{
		"nested-null": `{"v":1,"id":"req-nested-1","method":"inspectCredentialOwner","params":{"subjectSha256":"` + subject + `","plan":{"mode":null}}}`,
		"null-other":  `{"v":1,"id":"req-null-001","method":"reconcileVersionEffect","params":{"operation":"x","outcome":"POSTACT","journalState":null,"resourceFenceCurrent":true}}`,
		"duplicate":   `{"v":1,"id":"req-dup-001","method":"checkVersionAuthority","params":{"operation":"a","operation":"b"}}`,
	} {
		response := releaseIPCRawCall(t, path, raw)
		if string(response["ok"]) != "false" || string(response["error"]) != `"REQUEST_INVALID"` {
			t.Fatalf("%s accepted: %s", name, response)
		}
	}
}

func TestDelegatedReleaseIPCServerDoesNotRemoveReplacementSocket(t *testing.T) {
	release, _ := newDelegatedReleaseFixture(t)
	base := releaseTestTempDir(t, "relipc-")
	dir := filepath.Join(base, "host")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "release.sock")
	server, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{
		Release: release, Path: path, UID: uint32(os.Geteuid()),
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- server.Serve(ctx) }()
	deadline := time.Now().Add(3 * time.Second)
	for {
		if info, err := os.Lstat(path); err == nil && info.Mode() == os.ModeSocket|0600 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("release IPC socket did not appear")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	replacement, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	replacement.SetUnlinkOnClose(false)
	t.Cleanup(func() {
		_ = replacement.Close()
		_ = os.Remove(path)
	})
	cancel()
	server.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("release IPC server did not stop")
	}
	info, err := os.Lstat(path)
	if err != nil || info.Mode()&os.ModeSocket == 0 {
		t.Fatalf("replacement socket was removed or changed: %v %v", info, err)
	}
}

func TestDelegatedReleaseIPCServerServesFixedMethodsWithoutSecrets(t *testing.T) {
	release, f := newDelegatedReleaseFixture(t)
	path, _ := startReleaseIPC(t, release)
	ctx := context.Background()
	subject := release.opts.SubjectSHA256
	plan := release.credentialPlan()
	head := release.up.SourceRevision

	response := releaseIPCCall(t, path, "req-inspect-1", "inspectCredentialOwner",
		map[string]any{"subjectSha256": subject, "plan": plan})
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"productionWriteTokenRead":false`) {
		t.Fatalf("inspect: %s", response)
	}

	expiresAt := time.Now().Add(10 * time.Minute).UnixMilli()
	credentialRequest := map[string]any{"subjectSha256": subject, "head": head, "plan": plan, "expiresAt": expiresAt}
	response = releaseIPCCall(t, path, "req-issue-01", "issueReleaseCredential", credentialRequest)
	if string(response["ok"]) != "true" || strings.Contains(string(response["result"]), "synthetic release credential") ||
		strings.Contains(string(response["result"]), releaseTestTokenID) {
		t.Fatalf("issue: %s", response)
	}

	binding, ok := release.binding(hostbridge.MockTimerUpload, "")
	if !ok {
		t.Fatal("upload binding unavailable")
	}
	response = releaseIPCCall(t, path, "req-check-01", "checkVersionAuthority", binding)
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"authorizes_execution":true`) {
		t.Fatalf("check: %s", response)
	}
	var authority ReleaseVersionAuthority
	if err := json.Unmarshal(response["result"], &authority); err != nil {
		t.Fatal(err)
	}
	if authority.JournalID == "" || !authority.AuthorizesExecution || authority.JournalState != "RESERVED" {
		t.Fatalf("authority: %+v", authority)
	}

	reservation := map[string]any{
		"subjectSha256": authority.SubjectSHA256, "head": authority.Head, "holder": authority.Holder,
		"operation": authority.Operation, "planDigest": authority.PlanDigest, "mutationId": authority.MutationID,
		"resourceDigest": authority.ResourceDigest, "targetDigest": authority.TargetDigest,
		"journalId": authority.JournalID, "observedAt": authority.ObservedAt, "expiresAt": authority.ExpiresAt,
		"resourceFenceCurrent": true, "journalState": "RESERVED",
	}
	if authority.VersionID != "" {
		reservation["versionId"] = authority.VersionID
	}
	response = releaseIPCCall(t, path, "req-consume-1", "consumeReservedVersionEffect", reservation)
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"fenceConsumed":true`) ||
		len(f.calls) != 1 {
		t.Fatalf("consume: %s calls=%v", response, f.calls)
	}
	reconcile := map[string]any{}
	for key, value := range reservation {
		reconcile[key] = value
	}
	reconcile["outcome"] = "POSTACT"
	reconcile["observationSha256"] = nil
	response = releaseIPCCall(t, path, "req-reconcile1", "reconcileVersionEffect", reconcile)
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"state":"POSTACT"`) ||
		!strings.Contains(string(response["result"]), `"durable":true`) {
		t.Fatalf("reconcile: %s", response)
	}
	badReconcile := map[string]any{}
	for key, value := range reconcile {
		badReconcile[key] = value
	}
	badReconcile["resourceFenceCurrent"] = false
	response = releaseIPCCall(t, path, "req-reconcile2", "reconcileVersionEffect", badReconcile)
	if string(response["ok"]) != "false" || string(response["error"]) != `"REQUEST_INVALID"` {
		t.Fatalf("invalid reconcile: %s", response)
	}

	response = releaseIPCCall(t, path, "req-observe-1", "observeWorkerVersions",
		map[string]any{"subjectSha256": subject, "head": head, "planDigest": release.up.PlanDigest, "versionId": ""})
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"deploymentId":"99999999-9999-4999-8999-999999999999"`) {
		t.Fatalf("inventory: %s", response)
	}

	purpose := DeploymentObservationPurpose{
		Operation: "observe-production", Worker: release.opts.Worker, Head: head,
		Previous: release.up.PreviousRevision, ActiveVersionID: release.up.PreviousVersionID,
		DeploymentID: release.opts.PreviousDeploymentID,
	}
	response = releaseIPCCall(t, path, "req-deploy-1", "observeDeployment", purpose)
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"activeVersionId":"`+release.up.PreviousVersionID+`"`) {
		t.Fatalf("observe deployment: %s", response)
	}
	badPurpose := purpose
	badPurpose.Head = strings.Repeat("0", 40)
	response = releaseIPCCall(t, path, "req-deploy-2", "observeDeployment", badPurpose)
	if string(response["ok"]) != "false" || string(response["error"]) != `"RELEASE_HOST_UNAVAILABLE"` {
		t.Fatalf("bad purpose accepted: %s", response)
	}

	response = releaseIPCCall(t, path, "req-revoke-1", "revokeReleaseCredential", credentialRequest)
	if string(response["ok"]) != "true" || !strings.Contains(string(response["result"]), `"verifiedInactive":true`) ||
		f.deletes != 1 {
		t.Fatalf("revoke: %s deletes=%d", response, f.deletes)
	}

	response = releaseIPCCall(t, path, "req-unknown1", "deleteAccountToken", map[string]any{})
	if string(response["ok"]) != "false" || string(response["error"]) != `"METHOD_UNKNOWN"` {
		t.Fatalf("unknown method: %s", response)
	}
	response = releaseIPCCall(t, path, "req-invalid1", "checkVersionAuthority", map[string]any{"unexpected": true})
	if string(response["ok"]) != "false" || string(response["error"]) != `"REQUEST_INVALID"` {
		t.Fatalf("invalid params: %s", response)
	}

	// A request with an unknown extra envelope field or wrong version is refused.
	conn, err := net.DialUnix("unix", nil, &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = conn.Write([]byte(`{"v":1,"id":"req-extra-01","method":"inspectCredentialOwner","params":{},"extra":true}`))
	_ = conn.CloseWrite()
	raw, err := readBoundedFrame(conn, releaseIPCMaxResponse)
	_ = conn.Close()
	if err != nil || string(raw) != `{"v":1,"id":"","ok":false,"error":"REQUEST_INVALID"}` {
		t.Fatalf("extra envelope field: %s %v", raw, err)
	}

	// No file under the journal contains the issued token value. The token ID
	// is non-secret custody metadata needed for revocation.
	files, err := os.ReadDir(release.opts.JournalRoot)
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		data, err := os.ReadFile(filepath.Join(release.opts.JournalRoot, file.Name()))
		if err != nil || strings.Contains(string(data), "synthetic release credential") {
			t.Fatalf("credential leaked to durable storage: %s", file.Name())
		}
	}
	_ = ctx
}

func TestDelegatedReleaseIPCServerRejectsUnsafeSocketPins(t *testing.T) {
	release, _ := newDelegatedReleaseFixture(t)
	base := releaseTestTempDir(t, "relipc-")
	dir := filepath.Join(base, "host")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "release.sock")
	uid := uint32(os.Geteuid())
	if _, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{Release: release, Path: path, UID: uid + 1}); err == nil {
		t.Fatal("foreign socket UID accepted")
	}
	if _, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{Release: release, Path: "relative.sock", UID: uid}); err == nil {
		t.Fatal("relative socket path accepted")
	}
	if err := os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{Release: release, Path: path, UID: uid}); err == nil {
		t.Fatal("existing socket path accepted")
	}
	_ = os.Remove(path)
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := NewDelegatedReleaseIPCServer(DelegatedReleaseIPCOptions{Release: release, Path: path, UID: uid}); err == nil {
		t.Fatal("shared-writable parent accepted")
	}
}

func TestDelegatedReleaseCoordinatorPersistsReservationIdentity(t *testing.T) {
	h, _ := newWorkerReleaseFixture(t)
	base := releaseTestTempDir(t, "relcoord-")
	root := filepath.Join(base, "coordinator")
	now := time.Now().UTC().Truncate(time.Millisecond)
	clock := now.Add(-20 * time.Second)
	coordinator, err := NewDelegatedReleaseCoordinator(DelegatedReleaseCoordinatorOptions{
		Root: root, SubjectSHA256: h.opts.SubjectSHA256, Holder: h.opts.Holder,
		VersionPlan: h.opts.VersionPlan, Now: func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	upload, _ := h.binding(hostbridge.MockTimerUpload, "")
	first, err := coordinator.Check(context.Background(), upload)
	if err != nil || first.JournalID == "" || !first.ObservedAt.Equal(clock) {
		t.Fatalf("first check: %+v %v", first, err)
	}
	clock = clock.Add(10 * time.Second)
	second, err := coordinator.Check(context.Background(), upload)
	if err != nil || second.JournalID != first.JournalID || !second.ObservedAt.Equal(clock) ||
		second.ExpiresAt <= first.ExpiresAt {
		t.Fatalf("second check: %+v %v", second, err)
	}
	if err := coordinator.Consume(context.Background(), first); err == nil {
		t.Fatal("stale reservation consumed after refresh")
	}
	if err := coordinator.Consume(context.Background(), second); err != nil {
		t.Fatalf("consume: %v", err)
	}
	if err := coordinator.Consume(context.Background(), second); err == nil {
		t.Fatal("reservation consumed twice")
	}
	if _, err := coordinator.Check(context.Background(), upload); err == nil {
		t.Fatal("consumed operation reissued a reservation")
	}
	if err := coordinator.CheckRecovery(context.Background(), second); err != nil {
		t.Fatalf("recovery: %v", err)
	}
	changed := second
	changed.JournalID = "foreign-journal"
	if err := coordinator.CheckRecovery(context.Background(), changed); err == nil {
		t.Fatal("foreign journal recovery accepted")
	}
	activate, _ := h.binding(hostbridge.MockTimerActivate, "")
	if first, err := coordinator.Check(context.Background(), activate); err != nil || first.VersionID != "" {
		t.Fatalf("activation baseline check: %+v %v", first, err)
	}
	const candidate = "22222222-2222-4222-8222-222222222222"
	activate, _ = h.binding(hostbridge.MockTimerActivate, candidate)
	bound, err := coordinator.Check(context.Background(), activate)
	if err != nil || bound.VersionID != candidate || bound.JournalID == second.JournalID {
		t.Fatalf("activation bound check: %+v %v", bound, err)
	}
	drift := activate
	drift.VersionID = "44444444-4444-4444-8444-444444444444"
	if _, err := coordinator.Check(context.Background(), drift); err == nil {
		t.Fatal("activation version drift accepted")
	}
	// Restart from disk preserves the same journal identity.
	restart, err := NewDelegatedReleaseCoordinator(DelegatedReleaseCoordinatorOptions{
		Root: root, SubjectSHA256: h.opts.SubjectSHA256, Holder: h.opts.Holder,
		VersionPlan: h.opts.VersionPlan, Now: func() time.Time { return clock },
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := restart.CheckRecovery(context.Background(), second); err != nil {
		t.Fatalf("restart recovery: %v", err)
	}
	if _, err := restart.Check(context.Background(), upload); err == nil {
		t.Fatal("restart reissued consumed operation")
	}
	if _, err := NewDelegatedReleaseCoordinator(DelegatedReleaseCoordinatorOptions{
		Root: root, SubjectSHA256: h.opts.SubjectSHA256, Holder: "other-holder",
		VersionPlan: h.opts.VersionPlan,
	}); err == nil {
		t.Fatal("coordinator accepted a different holder")
	}
}
