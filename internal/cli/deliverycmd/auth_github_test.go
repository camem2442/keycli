package deliverycmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"reflect"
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
			if strings.Contains(out.String(), "discarded-marker") || strings.Contains(out.String(), "sample-user") {
				t.Fatalf("unexpected subprocess output: %s", out.String())
			}
		})
	}
}

func TestGitHubProbeEnvironment(t *testing.T) {
	env := githubProbeEnv([]string{"GIT_TRACE_CURL=1", "GIT_TRACE2_CONFIG_PARAMS=http.extraHeader",
		"GH_DEBUG=api", "GIT_ASKPASS=external", "GIT_TERMINAL_PROMPT=1", "HOME=/trusted"})
	want := []string{"HOME=/trusted", "GIT_TERMINAL_PROMPT=0", "GH_PROMPT_DISABLED=1",
		"GH_NO_UPDATE_NOTIFIER=1", "GH_NO_EXTENSION_UPDATE_NOTIFIER=1", "GIT_TRACE2=0", "GIT_TRACE2_EVENT=0", "GIT_TRACE2_PERF=0"}
	if !reflect.DeepEqual(env, want) {
		t.Fatalf("environment = %v, want %v", env, want)
	}
}
