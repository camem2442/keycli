package cli

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/githubissuer"
	"github.com/camem2442/keycli/internal/interactive"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

// credentialCommandTimeout bounds a user-configured command so a hung helper
// cannot block git forever.
const credentialCommandTimeout = 60 * time.Second

func newGitCredentialCmd(a *app.App) *cobra.Command {
	cmd := &cobra.Command{
		Use:    "git-credential",
		Short:  "Git credential helper (read-only get; store/erase no-op)",
		Hidden: true,
	}
	var issuerSocket, expectedLease, issuerProof string
	var issuerUID uint32
	get := &cobra.Command{
		Use:   "get",
		Short: "Provide credentials for hosts mapped in config [git.<host>]",
		RunE: func(cmd *cobra.Command, args []string) error {
			fields, err := readCredentialInput(os.Stdin)
			if err != nil {
				return err
			}
			host := strings.TrimSpace(fields["host"])
			spec, ok := a.Config.GitHost(host)
			if cmd.Flags().Changed("issuer-socket") || cmd.Flags().Changed("issuer-uid") || cmd.Flags().Changed("issuer-lease-id") || cmd.Flags().Changed("issuer-proof") {
				if issuerSocket == "" || issuerUID == 0 || interactive.IsTerminal(os.Stdout) || !ok || spec.Implicit ||
					host != "github.com" || !githubissuer.ValidRepository(spec.Repository) || spec.Command != "" {
					return fmt.Errorf("%w: issuer needs piped output and an explicit scoped GitHub mapping without command", kcerrors.ErrDenied)
				}
				if fields["protocol"] != "https" || fields["host"] != "github.com" || fields["path"] != spec.Repository+".git" {
					return fmt.Errorf("%w: issuer requires the exact GitHub HTTPS repository path", kcerrors.ErrDenied)
				}
				if expectedLease == "" || issuerProof == "" {
					return kcerrors.ErrDenied
				}
				proof, err := os.OpenFile(issuerProof, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
				if err != nil {
					return kcerrors.ErrBlocked
				}
				defer proof.Close()
				lease, err := githubissuer.Reacquire(cmd.Context(), issuerSocket, issuerUID, spec.Repository, expectedLease)
				if err != nil {
					return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, err)
				}
				if lease.Scope.Repository != spec.Repository || lease.ID != expectedLease {
					return kcerrors.ErrDenied
				}
				_, err = io.WriteString(proof, lease.ID)
				closeErr := proof.Close()
				if err != nil || closeErr != nil {
					return kcerrors.ErrBlocked
				}
				_, err = fmt.Fprintf(cmd.OutOrStdout(), "protocol=https\nhost=github.com\nusername=x-access-token\npassword=%s\n\n", lease.Token)
				return err
			}
			if !ok {
				return nil
			}
			if err := checkGitCredentialRepository(spec.Repository, fields); err != nil {
				return err
			}
			name := strings.TrimSpace(spec.Secret)
			if name == "" {
				name = host
			}
			val, _, err := a.Resolver.Get(readCtx(cmd, "git-credential"), name)
			if err != nil {
				// The implicit github.com default is a convenience only: stay
				// silent when the secret does not exist so git can fall back to
				// its other helpers. Explicit mappings still fail loudly.
				if spec.Implicit && errors.Is(err, kcerrors.ErrNotFound) {
					return nil
				}
				return err
			}
			password := string(val)
			if cmdline := strings.TrimSpace(spec.Command); cmdline != "" {
				password, err = runCredentialCommand(cmd.Context(), cmdline, a.Resolver.EnvNames(name), string(val))
				if err != nil {
					return fmt.Errorf("git-credential: command for host %q failed: %w", host, err)
				}
				if password == "" {
					return fmt.Errorf("git-credential: command for host %q produced no password", host)
				}
			}
			username := strings.TrimSpace(spec.Username)
			if username == "" {
				username = "git"
			}
			protocol := strings.TrimSpace(fields["protocol"])
			if protocol == "" {
				protocol = "https"
			}
			fmt.Fprintf(os.Stdout, "protocol=%s\nhost=%s\nusername=%s\npassword=%s\n\n", protocol, host, username, password)
			return nil
		},
	}
	cmd.PersistentFlags().StringVar(&issuerSocket, "issuer-socket", "", "Use the dedicated repository issuer socket")
	cmd.PersistentFlags().Uint32Var(&issuerUID, "issuer-uid", 0, "Expected Linux UID of the dedicated issuer")
	cmd.PersistentFlags().StringVar(&expectedLease, "issuer-lease-id", "", "Require the already observed issuer lease")
	cmd.PersistentFlags().StringVar(&issuerProof, "issuer-proof", "", "Write the matched lease ID to a new private invocation file")
	cmd.AddCommand(get)
	for _, sub := range []string{"store", "erase"} {
		cmd.AddCommand(&cobra.Command{
			Use:   sub,
			Short: "Ignored (kc never writes tokens to gitconfig)",
			RunE: func(cmd *cobra.Command, args []string) error {
				_, _ = readCredentialInput(os.Stdin)
				return nil
			},
		})
	}
	return cmd
}

var gitCredentialRepo = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)

func checkGitCredentialRepository(repository string, fields map[string]string) error {
	if repository == "" {
		return nil
	}
	_, name, _ := strings.Cut(repository, "/")
	if !gitCredentialRepo.MatchString(repository) || name == "." || name == ".." {
		return fmt.Errorf("%w: invalid GitHub credential repository mapping", kcerrors.ErrDenied)
	}
	if fields["protocol"] != "https" || !strings.EqualFold(fields["host"], "github.com") ||
		!strings.EqualFold(fields["path"], repository+".git") {
		return fmt.Errorf("%w: GitHub credential requires the configured repository HTTPS path", kcerrors.ErrDenied)
	}
	return nil
}

// runCredentialCommand runs a user-configured helper command with the secret
// exported through the environment (never argv) and returns its stdout as the
// password. Stderr is not forwarded so a misbehaving command cannot leak the
// secret into git's output.
func runCredentialCommand(parent context.Context, cmdline string, envNames []string, secret string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, credentialCommandTimeout)
	defer cancel()
	c := exec.CommandContext(ctx, "sh", "-c", cmdline)
	c.Env = os.Environ()
	for _, key := range envNames {
		c.Env = append(c.Env, key+"="+secret)
	}
	var stdout strings.Builder
	c.Stdout = &stdout
	c.Stderr = io.Discard
	if err := c.Run(); err != nil {
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

func readCredentialInput(r io.Reader) (map[string]string, error) {
	sc := bufio.NewScanner(r)
	fields := map[string]string{}
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			break
		}
		k, v, ok := strings.Cut(line, "=")
		if ok {
			fields[k] = v
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return fields, nil
}
