package deliverycmd

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/camem2442/keycli/internal/githubissuer"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

func newGitHubIssuerCmd() *cobra.Command {
	var configPath, bindingPath string
	var preflight, checkRegistration bool
	cmd := &cobra.Command{
		Use:   "github-issuer",
		Short: "Run the single-repository GitHub token issuer in the foreground",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if checkRegistration && (preflight || bindingPath == "") {
				return fmt.Errorf("%w: check-registration requires a binding and runs separately from local preflight", kcerrors.ErrUsage)
			}
			if bindingPath != "" && !preflight && !checkRegistration {
				return fmt.Errorf("%w: issuer binding requires preflight or check-registration", kcerrors.ErrUsage)
			}
			if bindingPath != "" {
				binding, digest, err := loadGitHubBinding(bindingPath)
				if err != nil {
					return err
				}
				var result githubissuer.PreflightResult
				if checkRegistration {
					result, err = githubissuer.CheckRegistration(cmd.Context(), configPath, binding.matchesPreflight)
				} else {
					result, err = githubissuer.Preflight(configPath)
				}
				if err != nil {
					return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, issuerFailure(err))
				}
				if !binding.matchesPreflight(result) {
					return fmt.Errorf("%w: issuer configuration differs from the binding", kcerrors.ErrDenied)
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
					githubissuer.PreflightResult
					BindingSHA256 string `json:"binding_sha256"`
				}{result, digest})
			}
			if preflight {
				result, err := githubissuer.Preflight(configPath)
				if err != nil {
					return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, err)
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
			defer stop()
			if err := githubissuer.Serve(ctx, configPath); err != nil {
				return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, err)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&checkRegistration, "check-registration", false, "Confirm the approved installation and repository membership with read-only App-JWT requests")
	cmd.Flags().StringVar(&bindingPath, "binding", "", "Compare preflight or registration against the same GitHub binding used by the caller")
	cmd.Flags().BoolVar(&preflight, "preflight", false, "Validate local issuer configuration without starting a listener")
	cmd.Flags().StringVar(&configPath, "config", "", "Owner-only issuer registration JSON")
	_ = cmd.MarkFlagRequired("config")
	return cmd
}

func issuerFailure(err error) string {
	switch {
	case errors.Is(err, githubissuer.ErrHold):
		return "issuer_hold_reconcile"
	case errors.Is(err, githubissuer.ErrRejected):
		return "issuer_rejected"
	case errors.Is(err, githubissuer.ErrClock):
		return "issuer_clock_unverified"
	default:
		return "issuer_unavailable"
	}
}

// The dedicated Git mode starts outside all checkouts and disables system,
// global and injected Git configuration. Only the strict helper is installed
// for this subprocess. Its path and options contain no credential value.
func issuerGitBoundProbe(exe, socket string, uid uint32, isolated, configPath, leaseID, proof string) githubProbeCommand {
	quote := func(value string) string {
		return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
	}
	helper := "!" + quote(exe) + " git-credential --issuer-socket " + quote(socket) +
		" --issuer-uid " + strconv.FormatUint(uint64(uid), 10)
	helper += " --issuer-lease-id " + quote(leaseID) + " --issuer-proof " + quote(proof)
	return func(ctx context.Context, _ string, args ...string) ([]byte, string) {
		env := append(githubProbeEnv([]string{"PATH=/usr/bin:/bin"}), "HOME="+isolated,
			"XDG_CONFIG_HOME="+isolated, "KC_CONFIG="+configPath, "GIT_CONFIG_NOSYSTEM=1",
			"GIT_CONFIG_GLOBAL=/dev/null", "GIT_CEILING_DIRECTORIES=/")
		if args[0] != "ls-remote" {
			args = append([]string{"-c", "credential.helper=", "-c", "credential.helper=" + helper,
				"-c", "credential.useHttpPath=true", "-c", "http.extraHeader="}, args...)
		}
		return runGitHubProbeEnv(ctx, 42*time.Second, isolated, env, "/usr/bin/git", args...)
	}
}
