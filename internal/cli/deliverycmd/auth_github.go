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

	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

var (
	githubLogin  = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,37}[A-Za-z0-9])?$`)
	githubRepo   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,100}$`)
	githubHead   = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})\tHEAD\n?$`)
	ghHTTPStatus = regexp.MustCompile(`\(HTTP (401|403|429)\)\s*$`)
)

// One read-only GraphQL query binds the viewer and repository to the same
// request. Two separate calls could observe different active gh accounts.
const githubAccessQuery = `query($owner: String!, $name: String!) {
	viewer { login }
	repository(owner: $owner, name: $name) { nameWithOwner isPrivate viewerPermission }
}`

type githubAPIObservation struct {
	Status           string `json:"status"`
	AccountVerified  bool   `json:"account_verified"`
	Private          *bool  `json:"private,omitempty"`
	ViewerPermission string `json:"viewer_permission,omitempty"`
}

type githubObservation struct {
	Version             int                  `json:"v"`
	Repository          string               `json:"repository"`
	OS                  string               `json:"os"`
	Architecture        string               `json:"architecture"`
	Git                 string               `json:"git"`
	GitIdentityVerified bool                 `json:"git_identity_verified"`
	API                 githubAPIObservation `json:"api"`
	WriteAuthorized     bool                 `json:"write_authorized"`
}

type githubProbeCommand func(context.Context, string, ...string) ([]byte, string)

func newGitHubCheckCmd(run githubProbeCommand) *cobra.Command {
	var via, account string
	var offline, requirePrivate bool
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

			result := githubObservation{
				Version: 1, Repository: args[0], OS: runtime.GOOS, Architecture: runtime.GOARCH,
				Git: "not_requested", API: githubAPIObservation{Status: "not_requested"},
			}
			if via != "git" {
				result.API.Status = "offline_no_probe"
				if !offline {
					result.API = checkGitHubAPI(cmd.Context(), run, owner, name, account, requirePrivate)
				}
			}
			if via != "api" {
				switch {
				case offline:
					result.Git = "offline_no_probe"
				case (account != "" || requirePrivate) && result.API.Status != "repository_readable",
					githubBindingMismatch(result.API.Status):
					result.Git = "held_for_api_binding"
				case via == "both" && result.API.Status != "repository_readable" && result.API.Status != "tool_missing":
					// The Git helper may be using the same gh credential. A
					// failed or ambiguous API result cannot select a fallback.
					result.Git = "held_after_api_failure"
				default:
					result.Git = checkGitHubGit(cmd.Context(), run, args[0])
				}
			}
			if err := json.NewEncoder(cmd.OutOrStdout()).Encode(result); err != nil {
				return err
			}
			if githubBindingMismatch(result.API.Status) {
				return kcerrors.ErrDenied
			}
			if (via != "api" && result.Git != "head_readable") || (via != "git" && result.API.Status != "repository_readable") {
				return kcerrors.ErrBlocked
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&requirePrivate, "require-private", false, "Require the API to confirm that the requested repository is private")
	cmd.Flags().BoolVar(&offline, "offline", false, "Report requested checks as unavailable without running Git or gh")
	cmd.Flags().StringVar(&via, "via", "both", "Check existing git, api, or both paths")
	cmd.Flags().StringVar(&account, "account", "", "Require this API login (does not identify the Git credential)")
	return cmd
}

func githubBindingMismatch(status string) bool {
	switch status {
	case "account_mismatch", "repository_mismatch", "visibility_mismatch":
		return true
	default:
		return false
	}
}

func checkGitHubGit(ctx context.Context, run githubProbeCommand, repository string) string {
	target := "https://github.com/" + repository + ".git"
	resolved, status := run(ctx, "git", "ls-remote", "--get-url", "--", target)
	if status != "" {
		return status
	}
	if strings.TrimSpace(string(resolved)) != target {
		return "url_rewrite_refused"
	}
	head, status := run(ctx, "git",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always",
		"-c", "credential.interactive=false", "-c", "core.askPass=", "-c", "http.followRedirects=false",
		"ls-remote", "--exit-code", "--", target, "HEAD")
	if status != "" {
		return status
	}
	if !githubHead.Match(head) {
		return "head_unverified"
	}
	return "head_readable"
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
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, tool, args...)
	cmd.WaitDelay = time.Second
	cmd.Env = githubProbeEnv(os.Environ())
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
	if tool == "git" && args[0] == "ls-remote" {
		return nil, "probe_failed"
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
