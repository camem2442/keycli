package deliverycmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/delivery"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

var (
	githubLogin  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	githubRepo   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	githubSHA    = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
	ghHTTPStatus = regexp.MustCompile(`\(HTTP (401|403|429)\)\s*$`)
)

// One read-only GraphQL query binds the viewer and repository to the same
// request. Two separate calls could observe different active gh accounts.
const githubAccessQuery = `query($owner: String!, $name: String!) {
	viewer { login }
	repository(owner: $owner, name: $name) { nameWithOwner isPrivate viewerPermission }
}`

type githubAPIObservation struct {
	Status                   string `json:"status"`
	AccountVerified          bool   `json:"account_verified"`
	InstallationRepositoryID int64  `json:"installation_repository_id,omitempty"`
	Private                  *bool  `json:"private,omitempty"`
	ViewerPermission         string `json:"viewer_permission,omitempty"`
}

type githubObservation struct {
	Version             int                  `json:"v"`
	Repository          string               `json:"repository"`
	OS                  string               `json:"os"`
	Architecture        string               `json:"architecture"`
	Mode                string               `json:"mode"`
	ObservedAt          time.Time            `json:"observed_at"`
	ExpectedAccount     string               `json:"expected_account,omitempty"`
	ExpectedInstallRepo int64                `json:"expected_installation_repository_id,omitempty"`
	ExpectedHead        string               `json:"expected_head,omitempty"`
	Git                 string               `json:"git"`
	GitIdentityVerified bool                 `json:"git_identity_verified"`
	GitHead             string               `json:"git_head,omitempty"`
	GitRef              string               `json:"git_ref,omitempty"`
	API                 githubAPIObservation `json:"api"`
	WriteAuthorized     bool                 `json:"write_authorized"`
}

type githubProbeCommand func(context.Context, string, ...string) ([]byte, string)

func newGitHubCheckCmd(run githubProbeCommand) *cobra.Command {
	var via, account, expectedHead, gitRef string
	var installationRepositoryID int64
	var offline, localOnly, requirePrivate bool
	cmd := &cobra.Command{
		Use:   "github-check OWNER/REPOSITORY",
		Short: "Check existing GitHub Git and API access without signing in",
		Long:  "Inspect the requested repository using existing credentials from trusted local tools and Git configuration. Reports separate Git and API observations as JSON. No push, account switch, or login is attempted.",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			owner, name, found := strings.Cut(args[0], "/")
			if !found || !githubLogin.MatchString(owner) || !githubRepo.MatchString(name) || name == "." || name == ".." {
				return fmt.Errorf("%w: supply a GitHub owner and repository name", kcerrors.ErrUsage)
			}
			if via != "both" && via != "api" && via != "git" {
				return fmt.Errorf("%w: --via must be both, api, or git", kcerrors.ErrUsage)
			}
			if (via == "git" && account != "") || (account != "" && !githubLogin.MatchString(account)) {
				return fmt.Errorf("%w: --account requires a GitHub login and an API check", kcerrors.ErrUsage)
			}

			if via == "git" && requirePrivate {
				return fmt.Errorf("%w: --require-private requires an API check", kcerrors.ErrUsage)
			}

			installation := cmd.Flags().Changed("installation-repository-id")
			if installation && (installationRepositoryID <= 0 || via == "git" || account != "") {
				return fmt.Errorf("%w: --installation-repository-id requires a positive ID, an API check, and no --account", kcerrors.ErrUsage)
			}
			if cmd.Flags().Changed("expect-head") && (via == "api" || !githubSHA.MatchString(expectedHead)) {
				return fmt.Errorf("%w: --expect-head requires a lowercase Git commit ID and a Git check", kcerrors.ErrUsage)
			}

			if cmd.Flags().Changed("git-ref") && (via == "api" || !delivery.ValidBranchRef(gitRef)) {
				return fmt.Errorf("%w: --git-ref requires a full refs/heads/ branch and a Git check", kcerrors.ErrUsage)
			}
			if offline && localOnly {
				return fmt.Errorf("%w: choose one of --offline or --local-only", kcerrors.ErrUsage)
			}

			result := githubObservation{
				Version: 1, Repository: args[0], OS: runtime.GOOS, Architecture: runtime.GOARCH,
				Mode: "live", ExpectedAccount: account, ExpectedInstallRepo: installationRepositoryID, ExpectedHead: expectedHead,
				Git: "not_requested", API: githubAPIObservation{Status: "not_requested"},
			}
			switch {
			case offline:
				result.Mode = "offline"
			case localOnly:
				result.Mode = "local_only"
			}
			if via != "git" {
				result.API.Status = "offline_no_probe"
				switch {
				case offline:
				case localOnly:
					result.API.Status = localGitHubAPI()
				case installation:
					result.API = checkGitHubInstallation(cmd.Context(), run, args[0], installationRepositoryID)
				default:
					result.API = checkGitHubAPI(cmd.Context(), run, owner, name, account, requirePrivate)
				}
			}
			if via != "api" {
				if gitRef != "HEAD" {
					result.GitRef = gitRef
				}
				switch {
				case offline:
					result.Git = "offline_no_probe"
				case localOnly:
					result.Git = localGitHubGit(cmd.Context(), run, args[0])
				case (account != "" || requirePrivate || installation) && result.API.Status != "repository_readable",
					githubBindingMismatch(result.API.Status):
					result.Git = "held_for_api_binding"
				case via == "both" && result.API.Status != "repository_readable" && result.API.Status != "tool_missing":
					// The Git helper may be using the same gh credential. A
					// failed or ambiguous API result cannot select a fallback.
					result.Git = "held_after_api_failure"
				default:
					result.Git, result.GitHead = checkGitHubGit(cmd.Context(), run, args[0], gitRef, expectedHead)
				}
			}
			result.ObservedAt = time.Now().UTC()
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(result); err != nil {
				return err
			}
			if githubBindingMismatch(result.API.Status) || result.Git == "head_mismatch" {
				return kcerrors.ErrDenied
			}
			if (via != "api" && result.Git != "head_readable") || (via != "git" && result.API.Status != "repository_readable") {
				return kcerrors.ErrBlocked
			}
			return nil
		},
	}
	cmd.Flags().Int64Var(&installationRepositoryID, "installation-repository-id", 0, "Check that an existing GitHub App installation token sees exactly this private repository ID")
	cmd.Flags().StringVar(&expectedHead, "expect-head", "", "Require the selected Git ref at this commit")
	cmd.Flags().StringVar(&gitRef, "git-ref", "HEAD", "Read this exact refs/heads/ branch instead of the default HEAD")
	cmd.Flags().BoolVar(&localOnly, "local-only", false, "Inspect local Git configuration and gh availability without remote access")
	cmd.Flags().BoolVar(&requirePrivate, "require-private", false, "Require the API to confirm that the requested repository is private")
	cmd.Flags().BoolVar(&offline, "offline", false, "Report requested checks as unavailable without running Git or gh")
	cmd.Flags().StringVar(&via, "via", "both", "Check existing git, api, or both paths")
	cmd.Flags().StringVar(&account, "account", "", "Require this API login (does not identify the Git credential)")
	return cmd
}

func githubBindingMismatch(status string) bool {
	switch status {
	case "account_mismatch", "repository_mismatch", "visibility_mismatch", "installation_scope_mismatch":
		return true
	default:
		return false
	}
}

func resolveGitHubTarget(ctx context.Context, run githubProbeCommand, repository string) (string, string) {
	target := "https://github.com/" + repository + ".git"
	resolved, status := run(ctx, "git", "ls-remote", "--get-url", "--", target)
	if status != "" {
		return "", status
	}
	if strings.TrimSpace(string(resolved)) != target {
		return "", "url_rewrite_refused"
	}
	return target, ""
}

func localGitHubGit(ctx context.Context, run githubProbeCommand, repository string) string {
	target, status := resolveGitHubTarget(ctx, run, repository)
	if status != "" {
		return status
	}
	helper, status := run(ctx, "git", "config", "--get-urlmatch", "credential.helper", target)
	switch status {
	case "local_helper_unobserved":
		return status
	case "":
		if strings.TrimSpace(string(helper)) == "" {
			return "local_helper_unobserved"
		}
		return "local_helper_present"
	default:
		return "local_git_config_unverified"
	}
}

func localGitHubAPI() string {
	if _, err := exec.LookPath("gh"); err != nil {
		return "tool_missing"
	}
	if os.Getenv("GH_TOKEN") != "" || os.Getenv("GITHUB_TOKEN") != "" {
		return "environment_credential_present"
	}
	return "local_auth_unverified"
}

func checkGitHubGit(ctx context.Context, run githubProbeCommand, repository, ref, expectedHead string) (string, string) {
	target, status := resolveGitHubTarget(ctx, run, repository)
	if status != "" {
		return status, ""
	}
	head, status := run(ctx, "git",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always",
		"-c", "credential.interactive=false", "-c", "core.askPass=", "-c", "http.followRedirects=false",
		"ls-remote", "--exit-code", "--", target, ref)
	if status != "" {
		return status, ""
	}
	sha, observedRef, ok := strings.Cut(strings.TrimSuffix(string(head), "\n"), "\t")
	if !ok || observedRef != ref || !githubSHA.MatchString(sha) {
		return "head_unverified", ""
	}
	if expectedHead != "" && expectedHead != sha {
		return "head_mismatch", sha
	}
	return "head_readable", sha
}

// This REST endpoint checks an installation token's repository visibility.
// It does not return the app/installation ID or the grant's permissions.
func checkGitHubInstallation(ctx context.Context, run githubProbeCommand, repository string, id int64) githubAPIObservation {
	out, status := run(ctx, "gh", "api", "--hostname", "github.com", "--method", "GET",
		"installation/repositories?per_page=2")
	if status != "" {
		return githubAPIObservation{Status: status}
	}

	var snapshot struct {
		TotalCount   *int `json:"total_count"`
		Repositories []struct {
			ID       int64  `json:"id"`
			FullName string `json:"full_name"`
			Private  *bool  `json:"private"`
		} `json:"repositories"`
	}

	if err := json.Unmarshal(out, &snapshot); err != nil || snapshot.TotalCount == nil || snapshot.Repositories == nil {
		return githubAPIObservation{Status: "installation_scope_unverified"}
	}
	if *snapshot.TotalCount != 1 || len(snapshot.Repositories) != 1 {
		return githubAPIObservation{Status: "installation_scope_mismatch"}
	}
	repo := snapshot.Repositories[0]
	if repo.ID != id || !strings.EqualFold(repo.FullName, repository) {
		return githubAPIObservation{Status: "repository_mismatch"}
	}
	if repo.Private == nil {
		return githubAPIObservation{Status: "installation_scope_unverified"}
	}
	if !*repo.Private {
		return githubAPIObservation{Status: "visibility_mismatch", Private: repo.Private}
	}
	return githubAPIObservation{
		Status: "repository_readable", Private: repo.Private, InstallationRepositoryID: id,
	}
}

func checkGitHubAPI(ctx context.Context, run githubProbeCommand, owner, name, account string, requirePrivate bool) githubAPIObservation {
	out, status := run(ctx, "gh", "api", "--hostname", "github.com", "graphql",
		"-f", "query="+githubAccessQuery, "-f", "owner="+owner, "-f", "name="+name)
	if status != "" && status != "probe_failed" {
		return githubAPIObservation{Status: status}
	}

	var response struct {
		Errors []json.RawMessage
		Data   struct {
			Viewer     struct{ Login string }
			Repository *struct {
				NameWithOwner    string
				IsPrivate        *bool
				ViewerPermission string
			}
		}
	}
	if err := json.Unmarshal(out, &response); err != nil || !githubLogin.MatchString(response.Data.Viewer.Login) {
		return githubAPIObservation{Status: "viewer_unverified"}
	}
	if account != "" && !strings.EqualFold(response.Data.Viewer.Login, account) {
		return githubAPIObservation{Status: "account_mismatch"}
	}

	result := githubAPIObservation{Status: "repository_unverified", AccountVerified: account != ""}
	repo := response.Data.Repository
	if status != "" || len(response.Errors) != 0 || repo == nil || repo.IsPrivate == nil {
		return result
	}
	if !strings.EqualFold(repo.NameWithOwner, owner+"/"+name) {
		result.Status = "repository_mismatch"
		return result
	}
	result.Private = repo.IsPrivate
	if requirePrivate && !*repo.IsPrivate {
		result.Status = "visibility_mismatch"
		return result
	}
	result.Status = "repository_readable"
	switch repo.ViewerPermission {
	case "READ", "TRIAGE", "WRITE", "MAINTAIN", "ADMIN":
		result.ViewerPermission = repo.ViewerPermission
	}
	return result
}

func runGitHubProbe(ctx context.Context, tool string, args ...string) ([]byte, string) {
	return runGitHubProbeEnv(ctx, 15*time.Second, "", githubProbeEnv(os.Environ()), tool, args...)
}

func runGitHubProbeEnv(ctx context.Context, limit time.Duration, directory string, env []string, tool string, args ...string) ([]byte, string) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.WaitDelay = time.Second
	cmd.Env = env
	cmd.Dir = directory
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	output, err := cmd.Output()
	if err == nil {
		return output, ""
	}
	if ctx.Err() != nil {
		return nil, "probe_interrupted"
	}
	if errors.Is(err, exec.ErrNotFound) {
		return nil, "tool_missing"
	}
	var exitError *exec.ExitError
	if !errors.As(err, &exitError) {
		return nil, "probe_failed"
	}
	if tool == "git" {
		switch args[0] {
		case "ls-remote":
			return nil, "probe_failed"
		case "config":
			if exitError.ExitCode() == 1 && stderr.Len() == 0 {
				return nil, "local_helper_unobserved"
			}
			return nil, "probe_failed"
		}
	}
	status := githubProbeFailure(tool, exitError.ExitCode(), stderr.String())
	if status != "probe_failed" {
		return nil, status
	}
	return output, status
}

// Classify narrow diagnostics and discard everything else. For example, a
// failed lookup is not evidence that a private repository was deleted.
func githubProbeFailure(tool string, exit int, stderr string) string {
	if tool == "gh" {
		match := ghHTTPStatus.FindStringSubmatch(stderr)
		if len(match) != 0 {
			switch match[1] {
			case "401":
				return "authentication_rejected"
			case "403":
				return "api_refused"
			case "429":
				return "rate_limited"
			}
		}
		if exit == 4 {
			return "credential_unavailable"
		}
	}
	if tool == "git" {
		if exit == 2 {
			return "head_unavailable"
		}
		if strings.Contains(stderr, "terminal prompts disabled") &&
			strings.Contains(stderr, "could not read Username") {
			return "credential_unavailable"
		}
	}
	for _, signal := range []string{
		"Could not resolve host:", "Could not resolve proxy:", "Failed to connect to ",
		": no such host", ": network is unreachable", ": connection refused",
	} {
		if strings.Contains(stderr, signal) {
			return "transport_unavailable"
		}
	}
	return "probe_failed"
}

func githubProbeEnv(environment []string) []string {
	env := make([]string, 0, len(environment)+8)
	for _, entry := range environment {
		key, _, _ := strings.Cut(entry, "=")
		switch strings.ToUpper(key) {
		case "LC_ALL", "GH_DEBUG", "DEBUG", "GH_PROMPT_DISABLED", "GH_NO_UPDATE_NOTIFIER", "GH_NO_EXTENSION_UPDATE_NOTIFIER",
			"GIT_CURL_VERBOSE", "GIT_ASKPASS", "SSH_ASKPASS", "GIT_TERMINAL_PROMPT":
			continue
		}
		if strings.HasPrefix(strings.ToUpper(key), "GIT_TRACE") {
			continue
		}
		env = append(env, entry)
	}
	return append(env, "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1",
		"GIT_TRACE2=0", "GIT_TRACE2_EVENT=0", "GIT_TRACE2_PERF=0")
}
