package deliverycmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/kcerrors"
)

func TestGitHubCheck(t *testing.T) {
	const valid = `{"data":{"viewer":{"login":"sample-user"},"repository":{"nameWithOwner":"sample-org/repo","isPrivate":true,"viewerPermission":"WRITE","extra":"discarded-marker"}}}`
	const target = "https://github.com/sample-org/repo.git"
	for _, tc := range []struct {
		name, via, account, repo, apiResponse, apiFailure, gitURL string
		calls                                                     []string
		git, api                                                  string
		err                                                       error
	}{
		{"registered account", "both", "Sample-User", "sample-org/repo", valid, "", target,
			[]string{"gh", "git:get-url", "git:head"}, "head_readable", "repository_readable", nil},
		{"wrong account", "both", "different", "sample-org/repo", valid, "", target,
			[]string{"gh"}, "held_for_api_binding", "account_mismatch", kcerrors.ErrDenied},
		{"repository changed", "both", "", "sample-org/repo", strings.Replace(valid, "sample-org/repo", "sample-org/moved", 1), "", target,
			[]string{"gh"}, "held_for_api_binding", "repository_mismatch", kcerrors.ErrDenied},
		{"partial GraphQL failure", "both", "sample-user", "sample-org/repo", valid, "probe_failed", target,
			[]string{"gh"}, "held_for_api_binding", "repository_unverified", kcerrors.ErrBlocked},
		{"GraphQL errors even with zero exit", "both", "", "sample-org/repo",
			strings.TrimSuffix(valid, "}") + ",\"errors\":[{\"message\":\"discarded-marker\"}]}", "", target,
			[]string{"gh"}, "held_after_api_failure", "repository_unverified", kcerrors.ErrBlocked},
		{"unauthorized API may share Git helper", "both", "", "sample-org/repo", "", "authentication_rejected", target,
			[]string{"gh"}, "held_after_api_failure", "authentication_rejected", kcerrors.ErrBlocked},
		{"ambiguous forbidden API may share Git helper", "both", "", "sample-org/repo", "", "api_refused", target,
			[]string{"gh"}, "held_after_api_failure", "api_refused", kcerrors.ErrBlocked},
		{"missing API credential", "both", "", "sample-org/repo", "", "credential_unavailable", target,
			[]string{"gh"}, "held_after_api_failure", "credential_unavailable", kcerrors.ErrBlocked},
		{"network unreachable", "both", "", "sample-org/repo", "", "transport_unavailable", target,
			[]string{"gh"}, "held_after_api_failure", "transport_unavailable", kcerrors.ErrBlocked},
		{"git independent of gh", "both", "", "sample-org/repo", "", "tool_missing", target,
			[]string{"gh", "git:get-url", "git:head"}, "head_readable", "tool_missing", kcerrors.ErrBlocked},
		{"git-only", "git", "", "sample-org/repo", "", "", target,
			[]string{"git:get-url", "git:head"}, "head_readable", "not_requested", nil},
		{"git rewrite refused", "git", "", "sample-org/repo", "", "", "https://other.invalid/repo.git",
			[]string{"git:get-url"}, "url_rewrite_refused", "not_requested", kcerrors.ErrBlocked},
		{"API only", "api", "", "sample-org/repo", valid, "", target,
			[]string{"gh"}, "not_requested", "repository_readable", nil},
		{"rejected API credential", "api", "sample-user", "sample-org/repo", "", "authentication_rejected", target,
			[]string{"gh"}, "not_requested", "authentication_rejected", kcerrors.ErrBlocked},
		{"unsafe target", "both", "", "sample-org/..", "", "", target, nil, "", "", kcerrors.ErrUsage},
		{"unsupported Git identity assertion", "git", "sample-user", "sample-org/repo", "", "", target, nil, "", "", kcerrors.ErrUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			cmd := newGitHubCheckCmd(func(_ context.Context, tool string, args ...string) ([]byte, string) {
				if tool == "gh" {
					calls = append(calls, "gh")
					want := []string{"api", "--hostname", "github.com", "graphql", "-f", "query=" + githubAccessQuery, "-f", "owner=sample-org", "-f", "name=repo"}
					if !reflect.DeepEqual(args, want) {
						t.Fatalf("API args: %q", args)
					}
					return []byte(tc.apiResponse), tc.apiFailure
				}
				if args[0] == "ls-remote" {
					calls = append(calls, "git:get-url")
					return []byte(tc.gitURL + "\n"), ""
				}
				calls = append(calls, "git:head")
				if got := args[len(args)-3:]; !reflect.DeepEqual(got, []string{"--", target, "HEAD"}) {
					t.Fatalf("Git target: %q", got)
				}
				return []byte(strings.Repeat("a", 40) + "\tHEAD\n"), ""
			})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&out)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true
			cmd.SetArgs([]string{tc.repo, "--via", tc.via, "--account", tc.account})
			if err := cmd.Execute(); !errors.Is(err, tc.err) {
				t.Fatalf("error = %v, want %v", err, tc.err)
			}
			if !reflect.DeepEqual(calls, tc.calls) {
				t.Fatalf("calls = %v, want %v", calls, tc.calls)
			}
			if tc.err == kcerrors.ErrUsage {
				return
			}
			var receipt githubObservation
			if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.Git != tc.git || receipt.API.Status != tc.api || receipt.WriteAuthorized || receipt.GitIdentityVerified {
				t.Fatalf("unexpected receipt: %s", out.String())
			}
			if tc.name == "registered account" && (!receipt.API.AccountVerified || receipt.API.Private == nil || !*receipt.API.Private || receipt.API.ViewerPermission != "WRITE") {
				t.Fatalf("verified API evidence lost: %s", out.String())
			}
			if receipt.ExpectedAccount != tc.account || strings.Contains(out.String(), "discarded-marker") ||
				(tc.account != "sample-user" && strings.Contains(out.String(), "sample-user")) {
				t.Fatalf("unexpected subprocess output: %s", out.String())
			}
		})
	}
}

func TestGitHubProbeEnvironment(t *testing.T) {
	env := githubProbeEnv([]string{"GIT_TRACE_CURL=1", "GIT_TRACE2_CONFIG_PARAMS=http.extraHeader",
		"GH_DEBUG=api", "GIT_ASKPASS=external", "GIT_TERMINAL_PROMPT=1", "HOME=/trusted"})
	want := []string{"HOME=/trusted", "LC_ALL=C", "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GIT_TRACE2=0", "GIT_TRACE2_EVENT=0", "GIT_TRACE2_PERF=0"}
	if !reflect.DeepEqual(env, want) {
		t.Fatalf("environment = %v, want %v", env, want)
	}
}

func TestGitHubCheckOffline(t *testing.T) {
	for _, tc := range []struct {
		via, git, api string
	}{
		{"both", "offline_no_probe", "offline_no_probe"},
		{"git", "offline_no_probe", "not_requested"},
		{"api", "not_requested", "offline_no_probe"},
	} {
		t.Run(tc.via, func(t *testing.T) {
			cmd := newGitHubCheckCmd(func(_ context.Context, tool string, _ ...string) ([]byte, string) {
				t.Fatalf("offline mode invoked %s", tool)
				return nil, ""
			})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true
			cmd.SetArgs([]string{"sample-org/repo", "--via", tc.via, "--offline"})
			if err := cmd.Execute(); !errors.Is(err, kcerrors.ErrBlocked) {
				t.Fatalf("expected blocked, got %v", err)
			}
			var receipt githubObservation
			if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.Git != tc.git || receipt.API.Status != tc.api || receipt.API.AccountVerified ||
				receipt.GitIdentityVerified || receipt.WriteAuthorized {
				t.Fatalf("offline observation was overstated: %s", out.String())
			}
		})
	}
}

func TestGitHubProbeFailure(t *testing.T) {
	for _, tc := range []struct {
		tool         string
		exit         int
		stderr, want string
	}{
		{"gh", 4, "authentication required", "credential_unavailable"},
		{"gh", 1, "gh: Bad credentials (HTTP 401)\n", "authentication_rejected"},
		{"gh", 1, "gh: Resource forbidden (HTTP 403)", "api_refused"},
		{"gh", 1, "gh: Too many requests (HTTP 429)", "rate_limited"},
		{"gh", 1, "gh: Not found (HTTP 404)", "probe_failed"},
		{"gh", 1, "dial tcp: lookup api.github.com: no such host", "transport_unavailable"},
		{"git", 128, "fatal: could not read Username for destination: terminal prompts disabled", "credential_unavailable"},
		{"git", 128, "fatal: unable to access destination: Could not resolve host: github.com", "transport_unavailable"},
		{"git", 2, "", "head_unavailable"},
		{"git", 128, "remote: Repository not found.", "probe_failed"},
	} {
		if got := githubProbeFailure(tc.tool, tc.exit, tc.stderr); got != tc.want {
			t.Errorf("%s exit %d with %q: got %q, want %q", tc.tool, tc.exit, tc.stderr, got, tc.want)
		}
	}
}

func TestGitHubCheckProcessRefusal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses POSIX executable fixtures")
	}
	dir := t.TempDir()
	calls := filepath.Join(dir, "calls")
	t.Setenv("PATH", dir)
	t.Setenv("KC_TEST_CALLS", calls)
	for name, contents := range map[string]string{
		"gh":  "printf 'gh\\n' >> \"$KC_TEST_CALLS\"\nprintf 'gh: refused fixture-diagnostic-marker (HTTP 401)\\n' >&2\nexit 1\n",
		"git": "printf 'git\\n' >> \"$KC_TEST_CALLS\"\nexit 1\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+contents), 0700); err != nil {
			t.Fatal(err)
		}
	}
	cmd := newGitHubCheckCmd(runGitHubProbe)
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&out)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"sample-org/repo"})
	if err := cmd.Execute(); !errors.Is(err, kcerrors.ErrBlocked) {
		t.Fatalf("expected blocked, got %v", err)
	}
	gotCalls, err := os.ReadFile(calls)
	if err != nil || string(gotCalls) != "gh\n" {
		t.Fatalf("process calls = %q, err = %v", gotCalls, err)
	}
	var receipt githubObservation
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Git != "held_after_api_failure" || receipt.API.Status != "authentication_rejected" ||
		strings.Contains(out.String(), "fixture-diagnostic-marker") {
		t.Fatalf("unexpected receipt: %s", out.String())
	}
}

func TestGitHubCheckRequiredPrivate(t *testing.T) {
	for _, tc := range []struct {
		name, visibility, via string
		extra                 []string
		wantCalls             []string
		wantAPI, wantGit      string
		wantErr               error
	}{
		{"public repository", "false", "both", nil, []string{"gh"}, "visibility_mismatch", "held_for_api_binding", kcerrors.ErrDenied},
		{"private repository", "true", "api", nil, []string{"gh"}, "repository_readable", "not_requested", nil},
		{"missing visibility", "null", "both", nil, []string{"gh"}, "repository_unverified", "held_for_api_binding", kcerrors.ErrBlocked},
		{"explicit offline", "", "both", []string{"--offline"}, nil, "offline_no_probe", "offline_no_probe", kcerrors.ErrBlocked},
		{"Git alone cannot confirm visibility", "", "git", nil, nil, "", "", kcerrors.ErrUsage},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []string
			cmd := newGitHubCheckCmd(func(_ context.Context, tool string, _ ...string) ([]byte, string) {
				calls = append(calls, tool)
				return []byte(`{"data":{"viewer":{"login":"sample-user"},"repository":{"nameWithOwner":"sample-org/repo","isPrivate":` + tc.visibility + `}}}`), ""
			})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true
			cmd.SetArgs(append([]string{"sample-org/repo", "--via", tc.via, "--require-private"}, tc.extra...))
			if err := cmd.Execute(); !errors.Is(err, tc.wantErr) {
				t.Fatalf("error = %v, want %v", err, tc.wantErr)
			}
			if !reflect.DeepEqual(calls, tc.wantCalls) {
				t.Fatalf("calls = %v, want %v", calls, tc.wantCalls)
			}
			if tc.wantErr == kcerrors.ErrUsage {
				return
			}
			var receipt githubObservation
			if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.API.Status != tc.wantAPI || receipt.Git != tc.wantGit || receipt.WriteAuthorized {
				t.Fatalf("unexpected receipt: %s", out.String())
			}
			if tc.visibility == "false" && (receipt.API.Private == nil || *receipt.API.Private || receipt.API.ViewerPermission != "") {
				t.Fatalf("visibility mismatch leaked a permission or lost evidence: %s", out.String())
			}
		})
	}
}

func TestGitHubCheckInstallationScope(t *testing.T) {
	const onlyRepo = `{"id":42,"full_name":"sample-org/repo","private":true}`
	for _, tc := range []struct {
		name, response, failure, want string
		err                           error
	}{
		{"single exact private repository", `{"total_count":1,"repositories":[` + onlyRepo + `]}`, "", "repository_readable", nil},
		{"overbroad token", `{"total_count":3,"repositories":[` + onlyRepo + `]}`, "", "installation_scope_mismatch", kcerrors.ErrDenied},
		{"contradictory count", `{"total_count":1,"repositories":[` + onlyRepo + "," + onlyRepo + `]}`, "", "installation_scope_mismatch", kcerrors.ErrDenied},
		{"incorrect repository ID", `{"total_count":1,"repositories":[{"id":41,"full_name":"sample-org/repo","private":true}]}`, "", "repository_mismatch", kcerrors.ErrDenied},
		{"public repository", `{"total_count":1,"repositories":[{"id":42,"full_name":"sample-org/repo","private":false}]}`, "", "visibility_mismatch", kcerrors.ErrDenied},
		{"unknown scope", `{"repositories":[` + onlyRepo + `]}`, "", "installation_scope_unverified", kcerrors.ErrBlocked},
		{"revoked or expired credential", "", "authentication_rejected", "authentication_rejected", kcerrors.ErrBlocked},
		{"missing credential", "", "credential_unavailable", "credential_unavailable", kcerrors.ErrBlocked},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls int
			cmd := newGitHubCheckCmd(func(_ context.Context, tool string, args ...string) ([]byte, string) {
				calls++
				want := []string{"api", "--hostname", "github.com", "--method", "GET", "installation/repositories?per_page=2"}
				if tool != "gh" || !reflect.DeepEqual(args, want) {
					t.Fatalf("unexpected invocation %s %q", tool, args)
				}
				return []byte(tc.response), tc.failure
			})
			var receiptOut bytes.Buffer
			cmd.SetOut(&receiptOut)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true
			cmd.SetArgs([]string{"sample-org/repo", "--via", "api", "--installation-repository-id", "42"})
			if err := cmd.Execute(); !errors.Is(err, tc.err) || calls != 1 {
				t.Fatalf("err=%v calls=%d", err, calls)
			}
			var receipt githubObservation
			if err := json.Unmarshal(receiptOut.Bytes(), &receipt); err != nil {
				t.Fatal(err)
			}
			if receipt.API.Status != tc.want || receipt.API.AccountVerified || receipt.WriteAuthorized {
				t.Fatalf("unexpected receipt %s", receiptOut.String())
			}
			if tc.err == nil && (receipt.API.InstallationRepositoryID != 42 || receipt.API.Private == nil || !*receipt.API.Private) {
				t.Fatalf("installation scope missing: %s", receiptOut.String())
			}
		})
	}
}

func TestGitHubExpectedHead(t *testing.T) {
	sha := strings.Repeat("a", 40)
	for _, tc := range []struct {
		name, expected, evidence, want string
	}{
		{"matched", sha, sha + "\tHEAD\n", "head_readable"},
		{"drift", strings.Repeat("b", 40), sha + "\tHEAD\n", "head_mismatch"},
		{"malformed", sha, sha + "\trefs/heads/main\n", "head_unverified"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			run := func(_ context.Context, _ string, args ...string) ([]byte, string) {
				if args[0] == "ls-remote" {
					return []byte("https://github.com/sample-org/repo.git\n"), ""
				}
				return []byte(tc.evidence), ""
			}
			status, got := checkGitHubGit(context.Background(), run, "sample-org/repo", "HEAD", tc.expected)
			if status != tc.want || (tc.want == "head_unverified" && got != "") ||
				(tc.want != "head_unverified" && got != sha) {
				t.Fatalf("git=%s head=%q", status, got)
			}
		})
	}
}

func TestGitHubCheckLocalReadiness(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a POSIX executable fixture")
	}
	dir := t.TempDir()
	t.Setenv("PATH", dir)
	t.Setenv("GH_TOKEN", "fixture-not-a-credential")
	t.Setenv("GITHUB_TOKEN", "")
	gh := filepath.Join(dir, "gh")
	if err := os.WriteFile(gh, []byte("#!/bin/sh\nexit 1\n"), 0700); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	cmd := newGitHubCheckCmd(func(_ context.Context, tool string, args ...string) ([]byte, string) {
		if tool != "git" {
			t.Fatalf("unexpected subprocess %s %q", tool, args)
		}
		calls = append(calls, args)
		if args[0] == "ls-remote" && args[1] == "--get-url" {
			return []byte("https://github.com/sample-org/repo.git\n"), ""
		}
		if args[0] == "config" {
			return []byte("configured-helper-fixture"), ""
		}
		t.Fatalf("unexpected network-capable Git call %q", args)
		return nil, ""
	})
	var out bytes.Buffer
	cmd.SetOut(&out)
	cmd.SilenceErrors = true
	cmd.SilenceUsage = true
	cmd.SetArgs([]string{"sample-org/repo", "--account", "sample-user", "--local-only", "--git-ref", "refs/heads/main"})
	if err := cmd.Execute(); !errors.Is(err, kcerrors.ErrBlocked) {
		t.Fatalf("expected no observed read, got %v", err)
	}
	if len(calls) != 2 {
		t.Fatalf("unexpected calls: %v", calls)
	}
	var receipt githubObservation
	if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
		t.Fatal(err)
	}
	if receipt.Mode != "local_only" || receipt.GitRef != "refs/heads/main" ||
		receipt.ExpectedAccount != "sample-user" || receipt.ObservedAt.IsZero() ||
		receipt.Git != "local_helper_present" || receipt.API.Status != "environment_credential_present" ||
		receipt.API.AccountVerified || receipt.GitIdentityVerified || receipt.WriteAuthorized ||
		strings.Contains(out.String(), "fixture") {
		t.Fatalf("unexpected receipt %s", out.String())
	}
}

func TestGitHubCheckExactBranch(t *testing.T) {
	const branch = "refs/heads/main"
	for _, tc := range []struct {
		ref, returnedRef, want string
		err                    error
	}{
		{branch, branch, "head_readable", nil},
		{branch, "refs/heads/alternate/refs/heads/main", "head_unverified", kcerrors.ErrBlocked},
		{"refs/tags/main", "", "", kcerrors.ErrUsage},
		{"refs/heads/*", "", "", kcerrors.ErrUsage},
		{"refs/heads/../main", "", "", kcerrors.ErrUsage},
	} {
		t.Run(tc.ref+"/"+tc.returnedRef, func(t *testing.T) {
			sha := strings.Repeat("a", 40)
			cmd := newGitHubCheckCmd(func(_ context.Context, _ string, args ...string) ([]byte, string) {
				if tc.err == kcerrors.ErrUsage {
					t.Fatal("invalid ref started a process")
				}
				if args[0] == "ls-remote" {
					return []byte("https://github.com/sample-org/repo.git\n"), ""
				}
				if args[len(args)-1] != branch {
					t.Fatalf("wrong ref requested: %q", args)
				}
				return []byte(sha + "\t" + tc.returnedRef + "\n"), ""
			})
			var out bytes.Buffer
			cmd.SetOut(&out)
			cmd.SilenceErrors = true
			cmd.SilenceUsage = true
			cmd.SetArgs([]string{"sample-org/repo", "--via", "git", "--git-ref", tc.ref, "--expect-head", sha})
			if err := cmd.Execute(); !errors.Is(err, tc.err) {
				t.Fatalf("error=%v, want %v", err, tc.err)
			}
			if tc.err != kcerrors.ErrUsage {
				var receipt githubObservation
				if err := json.Unmarshal(out.Bytes(), &receipt); err != nil {
					t.Fatal(err)
				}
				if receipt.Git != tc.want || receipt.GitRef != branch || receipt.ExpectedHead != sha {
					t.Fatalf("unexpected receipt %s", out.String())
				}
			}
		})
	}
}
