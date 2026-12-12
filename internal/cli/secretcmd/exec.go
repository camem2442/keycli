package secretcmd

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/cli/cliutil"
	"github.com/camem2442/keycli/internal/cli/otputil"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

// NewExecCmd builds the execcmd command.
func NewExecCmd(a *app.App) *cobra.Command {
	var only []string
	var otpNames []string
	var require bool
	cmd := &cobra.Command{
		Use:   "exec [--only a,b] [--require] -- CMD...",
		Short: "Run a command with secrets injected as env vars",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return kcerrors.ErrUsage
			}
			filter := parseOnlyNames(only)
			// Never pass kc's own identity or agent identity to the child.
			env := stripEnvKeys(os.Environ(), "KC_KEY", "KC_AGENT")
			if require {
				if len(filter) == 0 {
					return kcerrors.ErrUsage
				}
				resolved := make(map[string]struct{}, len(filter))
				for name := range filter {
					canonical := a.Resolver.CanonicalName(name)
					if _, ok := resolved[canonical]; ok {
						continue
					}
					val, err := execSecret(cmd, a, name)
					if err != nil {
						if kcerrors.Code(err) == kcerrors.ExitNotFound {
							fmt.Fprintf(os.Stderr, "kc: 필수 시크릿 '%s' 없음 (--require). 자식 프로세스를 시작하지 않습니다.\n", name)
						}
						return err
					}
					for _, key := range a.Resolver.EnvNames(canonical) {
						env = append(env, key+"="+string(val))
					}
					resolved[canonical] = struct{}{}
				}
			} else {
				items, err := a.Resolver.List(cmd.Context())
				if err != nil {
					return err
				}
				for _, it := range items {
					if len(filter) > 0 {
						if _, ok := filter[strings.ToLower(it.Name)]; !ok {
							continue
						}
					} else if it.Kind == "otp" {
						continue
					}
					val, err := execSecret(cmd, a, it.Name)
					if err != nil {
						if kcerrors.Code(err) == kcerrors.ExitNotFound {
							continue
						}
						return err
					}
					for _, key := range a.Resolver.EnvNames(it.Name) {
						env = append(env, key+"="+string(val))
					}
				}
			}
			for _, name := range otpNames {
				_, code, err := otputil.Code(cmd.Context(), a, "exec", name, time.Now())
				if err != nil {
					if kcerrors.Code(err) == kcerrors.ExitNotFound {
						fmt.Fprintf(os.Stderr, "kc: OTP 시크릿 '%s' 없음. 자식 프로세스를 시작하지 않습니다.\n", name)
					}
					if kcerrors.Code(err) == kcerrors.ExitDenied {
						fmt.Fprintf(os.Stderr, "kc: 정책에 의해 '%s' 읽기가 거부되었습니다. 사용자에게 허용 목록 변경을 요청하세요.\n", name)
					}
					return err
				}
				env = append(env, otputil.EnvKey(a.Resolver.CanonicalName(name))+"="+code)
			}
			c := exec.Command(args[0], args[1:]...)
			c.Env = env
			c.Stdin = os.Stdin
			c.Stdout = os.Stdout
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				if exit, ok := err.(*exec.ExitError); ok {
					return cliutil.ExitCodeError{Code: exit.ExitCode()}
				}
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringSliceVar(&only, "only", nil, "Only inject these secret names")
	cmd.Flags().BoolVar(&require, "require", false, "With --only: fail before starting the child if any named secret is missing or denied")
	cmd.Flags().StringSliceVar(&otpNames, "otp", nil, "Inject the current one-time code for these entries as NAME_OTP")
	return cmd
}

func execSecret(cmd *cobra.Command, a *app.App, name string) ([]byte, error) {
	val, _, err := a.Resolver.Get(readCtx(cmd, "exec"), name)
	if kcerrors.Code(err) == kcerrors.ExitDenied {
		fmt.Fprintf(os.Stderr, "kc: 정책에 의해 '%s' 읽기가 거부되었습니다. 사용자에게 허용 목록 변경을 요청하세요.\n", name)
	}
	return val, err
}

func parseOnlyNames(only []string) map[string]struct{} {
	filter := map[string]struct{}{}
	for _, part := range only {
		for _, n := range strings.Split(part, ",") {
			n = strings.TrimSpace(n)
			if n != "" {
				filter[strings.ToLower(n)] = struct{}{}
			}
		}
	}
	return filter
}

// stripEnvKeys removes exact KEY=... entries from an environment slice.
func stripEnvKeys(env []string, keys ...string) []string {
	drop := make(map[string]struct{}, len(keys))
	for _, k := range keys {
		drop[k] = struct{}{}
	}
	out := make([]string, 0, len(env))
	for _, e := range env {
		key, _, ok := strings.Cut(e, "=")
		if ok {
			if _, skip := drop[key]; skip {
				continue
			}
		}
		out = append(out, e)
	}
	return out
}
