package cli

import (
	"fmt"
	"os"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/cli/otputil"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/totp"
	"github.com/spf13/cobra"
	"golang.org/x/term"
)

func newOtpCmd(a *app.App) *cobra.Command {
	var allowStdout, fresh bool
	var at string
	cmd := &cobra.Command{
		Use:   "otp NAME",
		Short: "Print the current code for a stored otpauth entry",
		Long: "Derive the code for a stored otpauth URI or Base32 seed (TOTP, HOTP, Steam).\n" +
			"The seed is only read through the normal policy and audit path; only the code\n" +
			"is printed. Printing needs a terminal, or --stdout when stdout is a pipe.\n" +
			"HOTP uses and persists a counter; --fresh refuses a TOTP step already used.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			name := args[0]
			value, _, err := a.Resolver.Get(readCtx(cmd, "otp"), name)
			if err != nil {
				if kcerrors.Code(err) == kcerrors.ExitNotFound {
					fmt.Fprintf(cmd.ErrOrStderr(), "kc: %s 없음. 사용자에게 'kc set %s' 실행을 요청하세요.\n", name, name)
				}
				if kcerrors.Code(err) == kcerrors.ExitDenied {
					fmt.Fprintf(cmd.ErrOrStderr(), "kc: 정책에 의해 '%s' 읽기가 거부되었습니다. 사용자에게 허용 목록 변경을 요청하세요.\n", name)
				}
				return err
			}
			cfg, err := totp.Parse(string(value))
			if err != nil {
				// totp errors never repeat the seed; name the entry instead.
				return fmt.Errorf("%s: %w", name, err)
			}
			if fresh && at != "" {
				return fmt.Errorf("--fresh applies to live codes; do not combine it with --at: %w", kcerrors.ErrUsage)
			}
			now := time.Now()
			if at != "" {
				if cfg.Kind() == totp.KindHOTP {
					return fmt.Errorf("--at does not apply to a counter-based entry: %w", kcerrors.ErrUsage)
				}
				parsed, err := time.Parse(time.RFC3339, at)
				if err != nil {
					return fmt.Errorf("invalid --at: %w", err)
				}
				now = parsed
			}
			if !allowStdout && !term.IsTerminal(int(os.Stdout.Fd())) {
				return fmt.Errorf("refusing to print a one-time code to a pipe; use --stdout or 'kc cp --otp %s'", name)
			}
			code, err := otputil.CodeFor(a.Home, otputil.StateKey(a, name), cfg, now, fresh)
			if err != nil {
				return err
			}
			fmt.Fprintln(cmd.OutOrStdout(), code)
			return nil
		},
	}
	cmd.Flags().BoolVar(&allowStdout, "stdout", false, "Print the code even when stdout is not a terminal")
	cmd.Flags().StringVar(&at, "at", "", "Compute the code for this RFC 3339 instant instead of now")
	cmd.Flags().BoolVar(&fresh, "fresh", false, "Refuse a time step whose code was already printed for this entry")
	return cmd
}
