package cloudflare

// Pinned Worker version artifact commands. These are low-level provider
// adapters, not operator authentication, execution authority or a Gateway
// enrollment. A trusted host must bind an admitted operation and durable
// journal dispatch before invoking them, and must independently observe the
// resulting version bytes and deployment after a successful process exit.

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// WorkerVersionUploadRequest is a host-owned, exact-target request for one
// inactive Worker version upload. Tag and Message are visible provider
// metadata, mirrored from the MockTimer worker-version plan vocabulary.
type WorkerVersionUploadRequest struct {
	WranglerPath  string
	ConfigPath    string
	WorkDirectory string
	AccountID     string
	Worker        string
	Tag           string
	Message       string
	Env           []string
}

// WorkerVersionDeployRequest is a host-owned, exact-target request to route
// 100% of traffic to one already-uploaded Worker version. It does not change
// bindings, resources, routes or Durable Object migrations.
type WorkerVersionDeployRequest struct {
	WranglerPath  string
	ConfigPath    string
	WorkDirectory string
	AccountID     string
	Worker        string
	VersionID     string
	Env           []string
}

// WorkerVersionWriteResult uses the same fail-closed effect vocabulary as the
// existing version secret adapter. AcknowledgedUnverified means only that the
// process exited successfully; the provider effect is confirmed separately.
type WorkerVersionWriteResult struct{ State VersionStageState }

var (
	workerVersionTag     = regexp.MustCompile(`^[a-f0-9]{12}$`)
	workerVersionMessage = regexp.MustCompile(`^[a-f0-9]{12} artifacts:[a-f0-9]{12}$`)
	workerVersionUUID    = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
)

// UploadPinnedWorkerVersion attempts exactly one
// `wrangler versions upload --config <path> --tag <tag> --message <message>`.
// It does not activate traffic or infer a new version ID from process output.
// The returning version must be identified by a fresh independent observation.
func UploadPinnedWorkerVersion(ctx context.Context, req WorkerVersionUploadRequest, wranglerSHA256 string, beforeStart func(context.Context) error) (WorkerVersionWriteResult, error) {
	notAttempted := WorkerVersionWriteResult{State: VersionNotAttempted}
	if !validWorkerVersionUpload(req) || !stageDigest.MatchString(wranglerSHA256) || beforeStart == nil || ctx == nil {
		return notAttempted, errors.New("invalid worker-version upload request or start guard")
	}
	args := []string{"versions", "upload", "--config", req.ConfigPath, "--tag", req.Tag, "--message", req.Message}
	return runPinnedWorkerVersionCommand(ctx, req.WranglerPath, req.WorkDirectory, req.Env, args, wranglerSHA256, beforeStart)
}

// DeployPinnedWorkerVersion attempts exactly one
// `wrangler versions deploy <versionId>@100% --yes --config <path>`.
// It does not alter connected resources and does not verify that the exact
// version became active; the caller must re-read the deployment afterwards.
func DeployPinnedWorkerVersion(ctx context.Context, req WorkerVersionDeployRequest, wranglerSHA256 string, beforeStart func(context.Context) error) (WorkerVersionWriteResult, error) {
	notAttempted := WorkerVersionWriteResult{State: VersionNotAttempted}
	if !validWorkerVersionDeploy(req) || !stageDigest.MatchString(wranglerSHA256) || beforeStart == nil || ctx == nil {
		return notAttempted, errors.New("invalid worker-version deploy request or start guard")
	}
	args := []string{"versions", "deploy", req.VersionID + "@100%", "--yes", "--config", req.ConfigPath}
	return runPinnedWorkerVersionCommand(ctx, req.WranglerPath, req.WorkDirectory, req.Env, args, wranglerSHA256, beforeStart)
}

func runPinnedWorkerVersionCommand(ctx context.Context, wranglerPath, workDirectory string, env, args []string, wranglerSHA256 string, beforeStart func(context.Context) error) (WorkerVersionWriteResult, error) {
	notAttempted := WorkerVersionWriteResult{State: VersionNotAttempted}
	bounded, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	if err := bounded.Err(); err != nil {
		return notAttempted, err
	}
	cmd := exec.CommandContext(bounded, wranglerPath, args...)
	cmd.Dir = workDirectory
	cmd.Env = append([]string(nil), env...)
	cmd.Stdout = io.Discard // Provider output may contain credentials or metadata.
	cmd.Stderr = io.Discard
	cmd.WaitDelay = time.Second
	if !matchesStageExecutable(bounded, wranglerPath, wranglerSHA256) {
		return notAttempted, errors.New("worker-version executable does not match its pin")
	}
	if err := beforeStart(bounded); err != nil {
		return notAttempted, errors.New("worker-version command start was denied")
	}
	if bounded.Err() != nil {
		return notAttempted, bounded.Err()
	}
	if err := cmd.Start(); err != nil {
		return notAttempted, errors.New("could not start worker-version command")
	}
	if err := cmd.Wait(); err != nil {
		// The provider may have accepted a write before the process failed.
		return WorkerVersionWriteResult{State: VersionUnknownEffect}, errors.New("worker-version effect is unknown; reconcile before retry")
	}
	// A successful process exit is not proof of version identity or active traffic.
	return WorkerVersionWriteResult{State: VersionAcknowledgedUnverified}, nil
}

func validWorkerVersionUpload(req WorkerVersionUploadRequest) bool {
	return validWorkerVersionTarget(req.WranglerPath, req.ConfigPath, req.WorkDirectory, req.AccountID, req.Worker, req.Env) &&
		workerVersionTag.MatchString(req.Tag) && workerVersionMessage.MatchString(req.Message)
}

func validWorkerVersionDeploy(req WorkerVersionDeployRequest) bool {
	return validWorkerVersionTarget(req.WranglerPath, req.ConfigPath, req.WorkDirectory, req.AccountID, req.Worker, req.Env) &&
		workerVersionUUID.MatchString(req.VersionID)
}

func validWorkerVersionTarget(wranglerPath, configPath, workDirectory, accountID, worker string, env []string) bool {
	if !stageAccount.MatchString(accountID) ||
		(worker != mockTimerArtifactProduction && worker != mockTimerArtifactRehearsal) ||
		!filepath.IsAbs(wranglerPath) || !filepath.IsAbs(configPath) || !filepath.IsAbs(workDirectory) ||
		filepath.Clean(wranglerPath) != wranglerPath || filepath.Clean(configPath) != configPath ||
		filepath.Clean(workDirectory) != workDirectory {
		return false
	}
	for _, p := range []string{wranglerPath, configPath} {
		info, err := os.Lstat(p)
		if err != nil || !info.Mode().IsRegular() {
			return false // Reject symlinks and non-regular files.
		}
	}
	if info, err := os.Stat(workDirectory); err != nil || !info.IsDir() {
		return false
	}
	seen := map[string]bool{}
	var account, token string
	for _, item := range env {
		key, value, ok := strings.Cut(item, "=")
		if !ok || !allowedStageEnv[key] || seen[key] || strings.IndexByte(value, 0) >= 0 || strings.ContainsAny(value, "\r\n") {
			return false
		}
		seen[key] = true
		if key == "CLOUDFLARE_ACCOUNT_ID" {
			account = value
		}
		if key == "CLOUDFLARE_API_TOKEN" {
			token = value
		}
	}
	return account == accountID && token != ""
}
