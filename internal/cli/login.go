package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/cli/otputil"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/interactive"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/login"
	"github.com/camem2442/keycli/internal/middleware"
	"github.com/camem2442/keycli/internal/secretmeta"
	"github.com/camem2442/keycli/internal/totp"
	"github.com/spf13/cobra"
)

func newLoginCmd(a *app.App) *cobra.Command {
	var siteFlag, cdpURL, username, otpName string
	var asJSON, dryRun, allowHTTP bool
	var otpWait, outcomeWait time.Duration

	cmd := &cobra.Command{
		Use:   "login",
		Short: "Fill an approved browser login without exposing the secret",
		Long: "Fill a browser login page through Chrome DevTools Protocol.\n" +
			"Only sites approved with 'kc login approve' are usable. The command prints\n" +
			"a status line, never a password or one-time code. A page that needs a\n" +
			"passkey, CAPTCHA or push approval returns needs_user for a human handoff.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(siteFlag)
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			ctx := readCtx(cmd, "login")
			site, approved := a.Config.Login[host]
			if !approved {
				res := login.Result{Status: login.StatusNeedsApproval, Site: host, Reason: "not_approved"}
				printLoginResult(cmd, res, asJSON)
				return fmt.Errorf("%s is not approved; run 'kc login approve %s --credential NAME' as the user: %w", host, host, kcerrors.ErrBlocked)
			}
			if !site.AutoEnabled() {
				if !interactive.IsTerminal(os.Stdin) {
					res := login.Result{Status: login.StatusNeedsApproval, Site: host, Reason: "approval_required"}
					printLoginResult(cmd, res, asJSON)
					return fmt.Errorf("%s requires a human approval for this run: %w", host, kcerrors.ErrBlocked)
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "approve %s for this run? [y/N] ", host)
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y") {
					res := login.Result{Status: login.StatusNeedsApproval, Site: host, Reason: "approval_required"}
					printLoginResult(cmd, res, asJSON)
					return fmt.Errorf("%s was not approved for this run: %w", host, kcerrors.ErrBlocked)
				}
			}
			if site.Origin != "" {
				if err := login.MatchOrigin(host, site.Origin, true); err != nil {
					return fmt.Errorf("approved origin for %s is invalid; re-run approve --force: %w", host, kcerrors.ErrUsage)
				}
			}

			entry := login.Site{
				Host:       host,
				Credential: site.Credential,
				OTP:        site.OTP,
				Origin:     site.Origin,
				Username:   site.Username,
				OTPPath:    site.OTPPath,
			}
			if otpName != "" {
				entry.OTP = otpName
			}
			if entry.Credential == "" {
				return fmt.Errorf("approved site %s has no credential; re-approve it: %w", host, kcerrors.ErrUsage)
			}

			resolvedUser := strings.TrimSpace(username)
			if resolvedUser == "" {
				resolvedUser = entry.Username
			}
			if resolvedUser == "" {
				if item, ok, err := secretmeta.Stored(ctx, a.Resolver, entry.Credential); err == nil && ok {
					resolvedUser = item.Username
				}
			}

			otpEntryName := loginOTPEntryName(a, entry)

			waitOTP := entry.OTP != "" || otpName != ""
			if !waitOTP {
				if _, ok, err := secretmeta.Stored(ctx, a.Resolver, otpEntryName); err == nil && ok {
					waitOTP = true
				}
			}
			if dryRun {
				printLoginPlan(cmd, entry, resolvedUser, waitOTP, asJSON)
				return nil
			}
			if cdpURL == "" {
				return fmt.Errorf("--cdp is required unless --dry-run is set: %w", kcerrors.ErrUsage)
			}
			target, err := login.ResolveCDP(ctx, cdpURL, host, allowHTTP)
			if err != nil {
				return err
			}

			value, _, err := a.Resolver.Get(ctx, entry.Credential)
			if err != nil {
				res := login.Result{Status: login.StatusFailed, Site: host, Reason: "credential_unavailable"}
				if kcerrors.Code(err) == kcerrors.ExitDenied {
					res.Status, res.Reason = login.StatusDenied, "policy_denied"
				}
				printLoginResult(cmd, res, asJSON)
				return err
			}
			defer login.Zero(value)

			otpFn := func(otpCtx context.Context) (string, bool, error) {
				seed, _, err := a.Resolver.Get(middleware.WithCommand(otpCtx, "login"), otpEntryName)
				if err != nil {
					if kcerrors.Code(err) == kcerrors.ExitNotFound {
						return "", false, nil
					}
					return "", false, err
				}
				defer login.Zero(seed)
				cfg, err := totp.Parse(string(seed))
				if err != nil {
					return "", false, fmt.Errorf("one-time code entry is not a valid seed")
				}
				code, err := otputil.CodeFor(a.Home, otputil.StateKey(a, otpEntryName), cfg, time.Now(), false)
				if err != nil {
					return "", false, err
				}
				return code, true, nil
			}

			result, runErr := login.Run(ctx, login.Options{
				Site:        entry,
				CDPURL:      target,
				Username:    resolvedUser,
				Password:    value,
				OTP:         otpFn,
				WaitForOTP:  waitOTP,
				OTPWait:     otpWait,
				OutcomeWait: outcomeWait,
				AllowHTTP:   allowHTTP,
				Step:        nil,
			})
			if result.Site == "" {
				result.Site = host
			}
			printLoginResult(cmd, result, asJSON)
			_ = login.AppendEvent(a.Home, login.Event{
				Event:      "login.fill",
				Site:       host,
				Credential: entry.Credential,
				Status:     string(result.Status),
				Reason:     result.Reason,
				Agent:      a.Resolver.CurrentAgent(),
				PID:        os.Getpid(),
			})
			if runErr != nil {
				return runErr
			}
			if result.Status == login.StatusRejected {
				return fmt.Errorf("%s rejected the stored credential; fix the secret before retrying", host)
			}
			if result.NeedsUser() {
				msg := fmt.Sprintf("%s needs a human: %s", host, result.Reason)
				return fmt.Errorf("%s: %w", msg, kcerrors.ErrBlocked)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&siteFlag, "site", "", "Approved site host (for example github.com)")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL, or a loopback HTTP endpoint such as http://127.0.0.1:9222")
	cmd.Flags().StringVar(&username, "username", "", "Username override for this fill")
	cmd.Flags().StringVar(&otpName, "otp", "", "One-time-code entry override for this fill")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON result")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the plan without reading the secret or connecting")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow http for localhost development sites")
	cmd.Flags().DurationVar(&otpWait, "otp-wait", 6*time.Second, "How long to wait for a second-step code field")
	cmd.Flags().DurationVar(&outcomeWait, "outcome-wait", 2*time.Second, "How long to look for a post-submit verdict")

	cmd.AddCommand(newLoginApproveCmd(a), newLoginRevokeCmd(a), newLoginSitesCmd(a), newLoginStatusCmd(a))
	return cmd
}

func newLoginApproveCmd(a *app.App) *cobra.Command {
	var credential, otp, origin, username string
	var otpPath []string
	var noAuto, yes, allowHTTP, force bool
	cmd := &cobra.Command{
		Use:   "approve HOST",
		Short: "Approve one site for agent logins (human action)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if strings.TrimSpace(credential) == "" {
				return fmt.Errorf("--credential is required: %w", kcerrors.ErrUsage)
			}
			if len(otpPath) > 5 {
				return fmt.Errorf("--otp-path accepts at most 5 steps: %w", kcerrors.ErrUsage)
			}
			for i := range otpPath {
				otpPath[i] = strings.TrimSpace(otpPath[i])
				if otpPath[i] == "" || len(otpPath[i]) > 80 {
					return fmt.Errorf("--otp-path step %d must be 1-80 characters: %w", i+1, kcerrors.ErrUsage)
				}
			}
			if err := a.UpdateConfig(func(c *config.Config) error {
				if c.Login == nil {
					c.Login = map[string]config.LoginSite{}
				}
				existing, exists := c.Login[host]
				useOrigin := origin
				if !cmd.Flags().Changed("origin") && exists && existing.Origin != "" {
					useOrigin = existing.Origin
				}
				if useOrigin == "" {
					useOrigin = "https://" + host
				}
				if err := login.MatchOrigin(host, useOrigin, allowHTTP); err != nil {
					return fmt.Errorf("origin %q does not belong to %s: %w", useOrigin, host, kcerrors.ErrUsage)
				}
				wantCredential := strings.TrimSpace(credential)
				// Re-approving the same credential and origin only adds optional
				// settings such as otp_path, so it must not require --force.
				if exists && !force && (existing.Credential != wantCredential || existing.Origin != useOrigin) {
					return fmt.Errorf("%s is already approved with a different credential or origin; pass --force to change it: %w", host, kcerrors.ErrUsage)
				}
				if !yes && !interactive.IsTerminal(os.Stdin) {
					return fmt.Errorf("approval must be run by the user in a terminal (or pass --yes explicitly): %w", kcerrors.ErrUsage)
				}
				auto := true
				if exists && existing.Auto != nil {
					auto = existing.AutoEnabled()
				}
				if cmd.Flags().Changed("no-auto") {
					auto = !noAuto
				}
				entry := config.LoginSite{
					Credential: wantCredential,
					OTP:        strings.TrimSpace(otp),
					Origin:     useOrigin,
					Username:   strings.TrimSpace(username),
					ApprovedAt: time.Now().UTC().Format(time.RFC3339),
					Auto:       &auto,
					OTPPath:    otpPath,
				}
				if exists {
					// Flags that were not passed keep the existing approval instead
					// of silently resetting it (especially auto=false).
					if !cmd.Flags().Changed("otp") {
						entry.OTP = existing.OTP
					}
					if !cmd.Flags().Changed("username") {
						entry.Username = existing.Username
					}
					if !cmd.Flags().Changed("otp-path") {
						entry.OTPPath = existing.OTPPath
					}
				}
				c.Login[host] = entry
				return nil
			}); err != nil {
				return err
			}
			_ = login.AppendEvent(a.Home, login.Event{
				Event:      "login.approve",
				Site:       host,
				Credential: strings.TrimSpace(credential),
				Status:     "approved",
				Agent:      a.Resolver.CurrentAgent(),
				PID:        os.Getpid(),
			})
			fmt.Fprintf(cmd.OutOrStdout(), "approved %s -> %s\n", host, strings.TrimSpace(credential))
			fmt.Fprintf(cmd.OutOrStdout(), "next: kc login --site %s --cdp ws://127.0.0.1:PORT/devtools/page/ID\n", host)
			return nil
		},
	}
	cmd.Flags().StringVar(&credential, "credential", "", "Stored secret name to fill")
	cmd.Flags().StringVar(&otp, "otp", "", "Stored one-time-code entry (default NAME.otp)")
	cmd.Flags().StringVar(&origin, "origin", "", "Approved origin (default https://HOST)")
	cmd.Flags().StringVar(&username, "username", "", "Username to fill (default from login metadata)")
	cmd.Flags().StringArrayVar(&otpPath, "otp-path", nil, "Visible control text to click, in order, to reveal the code field")
	cmd.Flags().BoolVar(&noAuto, "no-auto", false, "Ask for a human approval on every fill")
	cmd.Flags().BoolVar(&yes, "yes", false, "Approve without a terminal prompt (for the user's scripts)")
	cmd.Flags().BoolVar(&force, "force", false, "Change an existing approval (including its origin)")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow an http localhost origin")
	return cmd
}

func newLoginRevokeCmd(a *app.App) *cobra.Command {
	return &cobra.Command{
		Use:   "revoke HOST",
		Short: "Remove a site from the login allowlist",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if err := a.UpdateConfig(func(c *config.Config) error {
				if _, ok := c.Login[host]; !ok {
					return fmt.Errorf("%s is not approved: %w", host, kcerrors.ErrNotFound)
				}
				delete(c.Login, host)
				return nil
			}); err != nil {
				return err
			}
			_ = login.AppendEvent(a.Home, login.Event{
				Event:  "login.revoke",
				Site:   host,
				Status: "revoked",
				Agent:  a.Resolver.CurrentAgent(),
				PID:    os.Getpid(),
			})
			fmt.Fprintf(cmd.OutOrStdout(), "revoked %s\n", host)
			return nil
		},
	}
}

func newLoginSitesCmd(a *app.App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sites",
		Short: "List approved login sites (never values)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			hosts := make([]string, 0, len(a.Config.Login))
			for host := range a.Config.Login {
				hosts = append(hosts, host)
			}
			sort.Strings(hosts)
			if asJSON {
				type siteJSON struct {
					Host       string   `json:"host"`
					Credential string   `json:"credential"`
					Origin     string   `json:"origin,omitempty"`
					OTP        bool     `json:"otp"`
					Username   bool     `json:"username"`
					Auto       bool     `json:"auto"`
					ApprovedAt string   `json:"approved_at,omitempty"`
					OTPPath    []string `json:"otp_path,omitempty"`
				}
				payload := struct {
					V     int        `json:"v"`
					Sites []siteJSON `json:"sites"`
				}{V: 1, Sites: []siteJSON{}}
				for _, host := range hosts {
					s := a.Config.Login[host]
					payload.Sites = append(payload.Sites, siteJSON{
						Host:       host,
						Credential: s.Credential,
						Origin:     s.Origin,
						OTP:        s.OTP != "",
						Username:   s.Username != "",
						Auto:       s.AutoEnabled(),
						ApprovedAt: s.ApprovedAt,
						OTPPath:    s.OTPPath,
					})
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				return enc.Encode(payload)
			}
			if len(hosts) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no approved login sites")
				return nil
			}
			for _, host := range hosts {
				s := a.Config.Login[host]
				auto := "auto"
				if !s.AutoEnabled() {
					auto = "ask"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s  credential=%s  origin=%s  %s\n", host, s.Credential, s.Origin, auto)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON list")
	return cmd
}

func newLoginStatusCmd(a *app.App) *cobra.Command {
	var siteFlag, cdpURL string
	var asJSON, allowHTTP bool
	cmd := &cobra.Command{
		Use:   "status",
		Short: "Read whether the approved page is signed in (never reads a secret)",
		Long: "Read the approved page through CDP and report signed_in, signed_out,\n" +
			"mfa_prompt, captcha or unknown. The command never reads a stored\n" +
			"credential, never types into the page and never prints page text.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(siteFlag)
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if cdpURL == "" {
				return fmt.Errorf("--cdp is required: %w", kcerrors.ErrUsage)
			}
			ctx := readCtx(cmd, "login")
			target, err := login.ResolveCDP(ctx, cdpURL, host, allowHTTP)
			if err != nil {
				return err
			}
			site, approved := a.Config.Login[host]
			if !approved {
				printSession(cmd, login.Session{State: login.SessionNeedsApproval, Site: host}, asJSON)
				return fmt.Errorf("%s is not approved; run 'kc login approve %s --credential NAME' as the user: %w", host, host, kcerrors.ErrBlocked)
			}
			if site.Origin != "" {
				if err := login.MatchOrigin(host, site.Origin, true); err != nil {
					return fmt.Errorf("approved origin for %s is invalid; re-run approve --force: %w", host, kcerrors.ErrUsage)
				}
			}
			session, err := login.Observe(ctx, login.Options{
				Site:      login.Site{Host: host, Origin: site.Origin},
				CDPURL:    target,
				AllowHTTP: allowHTTP,
			})
			if session.Site == "" {
				session.Site = host
			}
			printSession(cmd, session, asJSON)
			_ = login.AppendEvent(a.Home, login.Event{
				Event:  "login.status",
				Site:   host,
				Status: string(session.State),
				Agent:  a.Resolver.CurrentAgent(),
				PID:    os.Getpid(),
			})
			if err != nil {
				return err
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&siteFlag, "site", "", "Approved site host (for example github.com)")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL, or a loopback HTTP endpoint such as http://127.0.0.1:9222")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON result")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow http for localhost development sites")
	return cmd
}

func printSession(cmd *cobra.Command, s login.Session, asJSON bool) {
	if asJSON {
		payload := struct {
			V      int    `json:"v"`
			Status string `json:"status"`
			Site   string `json:"site,omitempty"`
		}{V: 1, Status: string(s.State), Site: s.Site}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", s.State, s.Site)
}

func printLoginResult(cmd *cobra.Command, res login.Result, asJSON bool) {
	if asJSON {
		payload := struct {
			V      int    `json:"v"`
			Status string `json:"status"`
			Site   string `json:"site,omitempty"`
			Reason string `json:"reason,omitempty"`
			Step   string `json:"step,omitempty"`
		}{V: 1, Status: string(res.Status), Site: res.Site, Reason: res.Reason, Step: res.Step}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	if res.Reason != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s (%s)\n", res.Status, res.Site, res.Reason)
		return
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", res.Status, res.Site)
}

// loginOTPEntryName resolves the seed entry for a site. The default is
// derived from the canonical credential so an alias and its canonical name
// share one seed; an explicit --otp/site.OTP value is canonicalised too.
func loginOTPEntryName(a *app.App, site login.Site) string {
	name := site.OTP
	if name == "" {
		name = a.Resolver.CanonicalName(site.Credential) + ".otp"
	}
	return a.Resolver.CanonicalName(name)
}

func printLoginPlan(cmd *cobra.Command, site login.Site, username string, waitOTP, asJSON bool) {
	if asJSON {
		payload := struct {
			V          int    `json:"v"`
			Status     string `json:"status"`
			Site       string `json:"site"`
			Credential string `json:"credential"`
			Username   bool   `json:"username"`
			OTP        bool   `json:"otp"`
			Origin     string `json:"origin,omitempty"`
		}{V: 1, Status: "dry_run", Site: site.Host, Credential: site.Credential, Username: username != "", OTP: waitOTP, Origin: site.Origin}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	otp := "no"
	if waitOTP {
		otp = "yes"
	}
	fmt.Fprintf(cmd.OutOrStdout(), "dry_run %s credential=%s username=%t otp=%s\n", site.Host, site.Credential, username != "", otp)
}
