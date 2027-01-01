package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strconv"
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
	var siteFlag, cdpURL, username, otpName, account string
	var asJSON, dryRun, allowHTTP, identifierOnly bool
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
			if err := login.ValidAccount(account); account != "" && err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			key := login.ApprovalKey(host, account)
			ctx := readCtx(cmd, "login")
			site, approved := a.Config.Login[key]
			if !approved {
				res := login.Result{Status: login.StatusNeedsApproval, Site: host, Account: account, Reason: "not_approved"}
				printLoginResult(cmd, res, asJSON)
				return fmt.Errorf("%s is not approved; run 'kc login approve %s --credential NAME': %w", key, host, kcerrors.ErrBlocked)
			}
			if !site.AutoEnabled() {
				if !interactive.IsTerminal(os.Stdin) {
					res := login.Result{Status: login.StatusNeedsApproval, Site: host, Account: account, Reason: "approval_required"}
					printLoginResult(cmd, res, asJSON)
					return fmt.Errorf("%s requires a human approval for this run: %w", key, kcerrors.ErrBlocked)
				}
				fmt.Fprintf(cmd.ErrOrStderr(), "approve %s for this run? [y/N] ", key)
				line, _ := bufio.NewReader(os.Stdin).ReadString('\n')
				if !strings.HasPrefix(strings.ToLower(strings.TrimSpace(line)), "y") {
					res := login.Result{Status: login.StatusNeedsApproval, Site: host, Account: account, Reason: "approval_required"}
					printLoginResult(cmd, res, asJSON)
					return fmt.Errorf("%s was not approved for this run: %w", key, kcerrors.ErrBlocked)
				}
			}
			if site.Origin != "" {
				if err := login.MatchOrigin(host, site.Origin, true); err != nil {
					return fmt.Errorf("approved origin for %s is invalid; re-run approve --force: %w", host, kcerrors.ErrUsage)
				}
			}

			entry := login.Site{
				Host:       host,
				Account:    account,
				Credential: site.Credential,
				OTP:        site.OTP,
				Origin:     site.Origin,
				Username:   site.Username,
				OTPPath:    site.OTPPath,
				OTPAfter:   site.OTPAfter,
			}
			if otpName != "" {
				entry.OTP = otpName
			}
			if entry.Credential == "" {
				return fmt.Errorf("approved site %s has no credential; re-approve it: %w", host, kcerrors.ErrUsage)
			}

			if identifierOnly {
				if cmd.Flags().Changed("username") || cmd.Flags().Changed("otp") || allowHTTP || !strings.HasPrefix(entry.Origin, "https://") || (!dryRun && login.PageTargetID(cdpURL) == "") {
					return fmt.Errorf("identifier-only requires a pinned HTTPS origin and page target without overrides: %w", kcerrors.ErrUsage)
				}
				if !a.Resolver.PolicyAllowed(a.Resolver.CanonicalName(entry.Credential)) {
					return kcerrors.ErrDenied
				}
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
			if !identifierOnly {
				events, err := login.ReadEvents(a.Home, 4000)
				if err != nil {
					return kcerrors.ErrBlocked
				}
				if rejectedBeforeObservation(events, key, entry.Credential) {
					printLoginResult(cmd, login.Result{Site: host, Account: account, Status: login.StatusDenied, Reason: "previous_rejection"}, asJSON)
					return fmt.Errorf("the stored login was rejected; correct it before retrying: %w", kcerrors.ErrBlocked)
				}
			}
			target, err := login.ResolveCDP(ctx, cdpURL, host, allowHTTP)
			if err != nil {
				return err
			}

			if identifierOnly {
				res, runErr := login.Run(ctx, login.Options{Site: entry, CDPURL: target, Username: resolvedUser, IdentifierOnly: true})
				res.Account = account
				printLoginResult(cmd, res, asJSON)
				_ = login.AppendEvent(a.Home, login.Event{Event: "login.identifier", Site: key, Credential: entry.Credential,
					Status: string(res.Status), Reason: res.Reason, Agent: a.Resolver.CurrentAgent(), PID: os.Getpid()})
				if runErr != nil {
					return runErr
				}
				if res.Status != login.StatusIdentifierEntered {
					return kcerrors.ErrBlocked
				}
				return nil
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
				// Record what the lookup did, never a value or a code. A run
				// that reports otp_missing can then be told apart from one whose
				// seed exists but failed to parse or resolve.
				record := func(status string, err error) {
					ev := login.Event{
						Event:      "login.otp",
						Site:       key,
						Credential: otpEntryName,
						Status:     status,
						Agent:      a.Resolver.CurrentAgent(),
						PID:        os.Getpid(),
					}
					if err != nil {
						ev.Reason = "code=" + strconv.Itoa(kcerrors.Code(err))
					}
					_ = login.AppendEvent(a.Home, ev)
				}
				seed, _, err := a.Resolver.Get(middleware.WithCommand(otpCtx, "login"), otpEntryName)
				if err != nil {
					record(otpLookupStatus(err), err)
					if kcerrors.Code(err) == kcerrors.ExitNotFound {
						return "", false, nil
					}
					return "", false, err
				}
				defer login.Zero(seed)
				cfg, err := totp.Parse(string(seed))
				if err != nil {
					record("invalid_seed", err)
					return "", false, fmt.Errorf("one-time code entry is not a valid seed")
				}
				code, err := otputil.CodeFor(a.Home, otputil.StateKey(a, otpEntryName), cfg, time.Now(), false)
				if err != nil {
					record("code_failed", err)
					return "", false, err
				}
				record("ok", nil)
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
			result.Account = account
			printLoginResult(cmd, result, asJSON)
			_ = login.AppendEvent(a.Home, login.Event{
				Event:      "login.fill",
				Site:       key,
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
	cmd.Flags().StringVar(&account, "account", "", "Approved account label on that site")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL, or a loopback HTTP endpoint such as http://127.0.0.1:9222")
	cmd.Flags().StringVar(&username, "username", "", "Username override for this fill")
	cmd.Flags().StringVar(&otpName, "otp", "", "One-time-code entry override for this fill")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON result")
	cmd.Flags().BoolVar(&identifierOnly, "identifier-only", false, "Enter the approved identifier only, without submitting or resolving the password or OTP")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "Show the plan without reading the secret or connecting")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow http for localhost development sites")
	cmd.Flags().DurationVar(&otpWait, "otp-wait", 6*time.Second, "How long to wait for a second-step code field")
	cmd.Flags().DurationVar(&outcomeWait, "outcome-wait", 2*time.Second, "How long to look for a post-submit verdict")

	cmd.AddCommand(newLoginApproveCmd(a), newLoginRevokeCmd(a), newLoginSitesCmd(a), newLoginStatusCmd(a), newLoginInventoryCmd(a))
	return cmd
}

func newLoginApproveCmd(a *app.App) *cobra.Command {
	var credential, otp, origin, username, account string
	var otpPath, otpAfter, sessionHosts []string
	var noAuto, yes, allowHTTP, force bool
	cmd := &cobra.Command{
		Use:   "approve HOST",
		Short: "Approve one site for agent logins",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if strings.TrimSpace(credential) == "" {
				return fmt.Errorf("--credential is required: %w", kcerrors.ErrUsage)
			}
			if account != "" {
				if err := login.ValidAccount(account); err != nil {
					return fmt.Errorf("--account %v: %w", err, kcerrors.ErrUsage)
				}
			}
			key := login.ApprovalKey(host, account)
			if len(otpPath) > 5 {
				return fmt.Errorf("--otp-path accepts at most 5 steps: %w", kcerrors.ErrUsage)
			}
			for i := range otpPath {
				otpPath[i] = strings.TrimSpace(otpPath[i])
				if otpPath[i] == "" || len(otpPath[i]) > 80 {
					return fmt.Errorf("--otp-path step %d must be 1-80 characters: %w", i+1, kcerrors.ErrUsage)
				}
			}
			if len(otpAfter) > 5 {
				return fmt.Errorf("--otp-after accepts at most 5 steps: %w", kcerrors.ErrUsage)
			}
			for i := range otpAfter {
				otpAfter[i] = strings.TrimSpace(otpAfter[i])
				if otpAfter[i] == "" || len(otpAfter[i]) > 80 {
					return fmt.Errorf("--otp-after step %d must be 1-80 characters: %w", i+1, kcerrors.ErrUsage)
				}
			}
			if len(sessionHosts) > 5 {
				return fmt.Errorf("--session-host accepts at most 5 hosts: %w", kcerrors.ErrUsage)
			}
			for i := range sessionHosts {
				normalized, verr := login.NormalizeHostName(sessionHosts[i])
				if verr != nil {
					return fmt.Errorf("--session-host: %v: %w", verr, kcerrors.ErrUsage)
				}
				if normalized == host {
					return fmt.Errorf("--session-host %s is the approved site itself: %w", normalized, kcerrors.ErrUsage)
				}
				sessionHosts[i] = normalized
			}
			var saved config.LoginSite
			if err := a.UpdateConfig(func(c *config.Config) error {
				if c.Login == nil {
					c.Login = map[string]config.LoginSite{}
				}
				existing, exists := c.Login[key]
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
					return fmt.Errorf("%s is already approved with a different credential or origin; pass --force to change it: %w", key, kcerrors.ErrUsage)
				}
				if !yes && !interactive.IsTerminal(os.Stdin) {
					return fmt.Errorf("run approval in a terminal (or pass --yes explicitly): %w", kcerrors.ErrUsage)
				}
				auto := true
				if exists && existing.Auto != nil {
					auto = existing.AutoEnabled()
				}
				if cmd.Flags().Changed("no-auto") {
					auto = !noAuto
				}
				entry := config.LoginSite{
					Credential:   wantCredential,
					OTP:          strings.TrimSpace(otp),
					Origin:       useOrigin,
					Username:     strings.TrimSpace(username),
					ApprovedAt:   time.Now().UTC().Format(time.RFC3339),
					Auto:         &auto,
					OTPPath:      otpPath,
					OTPAfter:     otpAfter,
					SessionHosts: sessionHosts,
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
					if !cmd.Flags().Changed("otp-after") {
						entry.OTPAfter = existing.OTPAfter
					}
					if !cmd.Flags().Changed("session-host") {
						entry.SessionHosts = existing.SessionHosts
					}
				}
				c.Login[key] = entry
				saved = entry
				return nil
			}); err != nil {
				return err
			}
			// A recorded code entry that is not in the store can only fail
			// later as otp_missing, after a password was already submitted.
			// Name it now, while the person is still in the terminal.
			if saved.OTP != "" {
				name := loginOTPEntryName(a, login.Site{Credential: saved.Credential, OTP: saved.OTP})
				if _, ok, err := secretmeta.Stored(cmd.Context(), a.Resolver, name); err == nil && !ok {
					fmt.Fprintf(cmd.ErrOrStderr(),
						"warning: one-time-code entry %s is not stored; a two-factor step will report otp_missing\n", name)
				}
			}
			_ = login.AppendEvent(a.Home, login.Event{
				Event:      "login.approve",
				Site:       key,
				Credential: strings.TrimSpace(credential),
				Status:     "approved",
				Agent:      a.Resolver.CurrentAgent(),
				PID:        os.Getpid(),
			})
			fmt.Fprintf(cmd.OutOrStdout(), "approved %s -> %s\n", key, strings.TrimSpace(credential))
			accountFlag := ""
			if account != "" {
				accountFlag = " --account " + account
			}
			fmt.Fprintf(cmd.OutOrStdout(), "next: kc login --site %s%s --cdp ws://127.0.0.1:PORT/devtools/page/ID\n", host, accountFlag)
			return nil
		},
	}
	cmd.Flags().StringVar(&credential, "credential", "", "Stored secret name to fill")
	cmd.Flags().StringVar(&account, "account", "", "Account label when a site has more than one login")
	cmd.Flags().StringVar(&otp, "otp", "", "Stored one-time-code entry (default NAME.otp)")
	cmd.Flags().StringVar(&origin, "origin", "", "Approved origin (default https://HOST)")
	cmd.Flags().StringVar(&username, "username", "", "Username to fill (default from login metadata)")
	cmd.Flags().StringArrayVar(&otpPath, "otp-path", nil, "Visible control text to click, in order, to reveal the code field")
	cmd.Flags().StringArrayVar(&otpAfter, "otp-after", nil, "Visible control text to click, in order, after the password when a method picker hides the code field")
	cmd.Flags().StringArrayVar(&sessionHosts, "session-host", nil, "Extra host where a read-only session check may read the signed-in page")
	cmd.Flags().BoolVar(&noAuto, "no-auto", false, "Ask for a human approval on every fill")
	cmd.Flags().BoolVar(&yes, "yes", false, "Approve without a terminal prompt (for the user's scripts)")
	cmd.Flags().BoolVar(&force, "force", false, "Change an existing approval (including its origin)")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow an http localhost origin")
	return cmd
}

func newLoginRevokeCmd(a *app.App) *cobra.Command {
	var account string
	cmd := &cobra.Command{
		Use:   "revoke HOST",
		Short: "Remove a site from the login allowlist",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := login.NormalizeHost(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if account != "" {
				if err := login.ValidAccount(account); err != nil {
					return fmt.Errorf("--account %v: %w", err, kcerrors.ErrUsage)
				}
			}
			key := login.ApprovalKey(host, account)
			if err := a.UpdateConfig(func(c *config.Config) error {
				if _, ok := c.Login[key]; !ok {
					return fmt.Errorf("%s is not approved: %w", key, kcerrors.ErrNotFound)
				}
				delete(c.Login, key)
				return nil
			}); err != nil {
				return err
			}
			_ = login.AppendEvent(a.Home, login.Event{
				Event:  "login.revoke",
				Site:   key,
				Status: "revoked",
				Agent:  a.Resolver.CurrentAgent(),
				PID:    os.Getpid(),
			})
			fmt.Fprintf(cmd.OutOrStdout(), "revoked %s\n", key)
			return nil
		},
	}
	cmd.Flags().StringVar(&account, "account", "", "Account label to revoke")
	return cmd
}

// siteIssue is one broken reference in an approval. It names the entry that
// cannot be resolved, never a value.
type siteIssue struct {
	Site string `json:"site"`
	Kind string `json:"kind"`
	Name string `json:"name,omitempty"`
}

// approvalIssues checks that every entry an approval names still exists in the
// store. A dangling reference is otherwise only discovered after a password was
// already submitted, as otp_missing or a resolver error.
func approvalIssues(ctx context.Context, a *app.App) (map[string][]siteIssue, error) {
	// List reads names only and skips network backends, so an approval check
	// stays offline. StoredItems would need a metadata-capable backend and
	// silently reports every name as missing otherwise.
	items, err := a.Resolver.List(ctx)
	if err != nil {
		return nil, err
	}
	stored := make(map[string]bool, len(items))
	for _, it := range items {
		stored[strings.ToLower(it.Name)] = true
	}
	has := func(name string) bool {
		return stored[strings.ToLower(a.Resolver.CanonicalName(name))]
	}
	issues := map[string][]siteIssue{}
	for key, site := range a.Config.Login {
		var list []siteIssue
		if strings.TrimSpace(site.Credential) == "" {
			list = append(list, siteIssue{Site: key, Kind: "credential_not_set"})
		} else if !has(site.Credential) {
			list = append(list, siteIssue{Site: key, Kind: "credential_missing", Name: site.Credential})
		}
		otpName := loginOTPEntryName(a, login.Site{Credential: site.Credential, OTP: site.OTP})
		if site.OTP != "" && !has(otpName) {
			list = append(list, siteIssue{Site: key, Kind: "otp_missing", Name: otpName})
		}
		if len(site.OTPAfter) > 0 && site.OTP == "" {
			list = append(list, siteIssue{Site: key, Kind: "otp_after_without_otp"})
		}
		if site.Origin == "" {
			list = append(list, siteIssue{Site: key, Kind: "origin_not_set"})
		}
		if len(list) > 0 {
			issues[key] = list
		}
	}
	return issues, nil
}

func newLoginSitesCmd(a *app.App) *cobra.Command {
	var asJSON, check bool
	cmd := &cobra.Command{
		Use:   "sites",
		Short: "List approved login sites (never values)",
		Long: "List the approved login sites, with the stored entry names they\n" +
			"point at. --check also resolves each name against the store and reports\n" +
			"references that no longer exist. It prints no values.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			hosts := make([]string, 0, len(a.Config.Login))
			for host := range a.Config.Login {
				hosts = append(hosts, host)
			}
			sort.Strings(hosts)

			var issues map[string][]siteIssue
			if check {
				var err error
				issues, err = approvalIssues(cmd.Context(), a)
				if err != nil {
					return err
				}
			}
			stateOf := func(site string, name, kind string) string {
				if !check {
					return ""
				}
				for _, it := range issues[site] {
					if it.Kind == kind {
						return "missing"
					}
				}
				return "ok"
			}

			if asJSON {
				type siteJSON struct {
					Host       string   `json:"host"`
					Account    string   `json:"account,omitempty"`
					Credential string   `json:"credential"`
					Origin     string   `json:"origin,omitempty"`
					OTP        bool     `json:"otp"`
					OTPName    string   `json:"otp_name,omitempty"`
					Username   bool     `json:"username"`
					Auto       bool     `json:"auto"`
					ApprovedAt string   `json:"approved_at,omitempty"`
					OTPPath    []string `json:"otp_path,omitempty"`
					OTPAfter   []string `json:"otp_after,omitempty"`
					Session    []string `json:"session_hosts,omitempty"`
					// CredentialState and OTPState are present only with --check.
					CredentialState string `json:"credential_state,omitempty"`
					OTPState        string `json:"otp_state,omitempty"`
				}
				payload := struct {
					V      int         `json:"v"`
					Sites  []siteJSON  `json:"sites"`
					Issues []siteIssue `json:"issues,omitempty"`
				}{V: 1, Sites: []siteJSON{}}
				for _, key := range hosts {
					host, account := login.SplitApprovalKey(key)
					s := a.Config.Login[key]
					row := siteJSON{
						Host:       host,
						Account:    account,
						Credential: s.Credential,
						Origin:     s.Origin,
						OTP:        s.OTP != "",
						Username:   s.Username != "",
						Auto:       s.AutoEnabled(),
						ApprovedAt: s.ApprovedAt,
						OTPPath:    s.OTPPath,
						OTPAfter:   s.OTPAfter,
						Session:    s.SessionHosts,
					}
					if s.OTP != "" {
						row.OTPName = loginOTPEntryName(a, login.Site{Credential: s.Credential, OTP: s.OTP})
					}
					if check {
						row.CredentialState = stateOf(key, s.Credential, "credential_missing")
						if s.OTP != "" {
							row.OTPState = stateOf(key, row.OTPName, "otp_missing")
						} else {
							row.OTPState = "none"
						}
					}
					payload.Sites = append(payload.Sites, row)
				}
				for _, key := range sortedIssueSites(issues) {
					payload.Issues = append(payload.Issues, issues[key]...)
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(payload); err != nil {
					return err
				}
			} else {
				if len(hosts) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "no approved login sites")
					return nil
				}
				for _, key := range hosts {
					s := a.Config.Login[key]
					auto := "auto"
					if !s.AutoEnabled() {
						auto = "ask"
					}
					line := fmt.Sprintf("%s  credential=%s", key, s.Credential)
					if check {
						line += " (" + stateOf(key, s.Credential, "credential_missing") + ")"
						if s.OTP != "" {
							line += fmt.Sprintf("  otp=%s (%s)", loginOTPEntryName(a, login.Site{Credential: s.Credential, OTP: s.OTP}), stateOf(key, s.OTP, "otp_missing"))
						}
					}
					line += fmt.Sprintf("  origin=%s  %s", s.Origin, auto)
					fmt.Fprintln(cmd.OutOrStdout(), line)
				}
			}

			if !check {
				return nil
			}
			total := 0
			for _, list := range issues {
				total += len(list)
			}
			if total == 0 {
				return nil
			}
			for _, key := range sortedIssueSites(issues) {
				for _, it := range issues[key] {
					if !asJSON {
						fmt.Fprintf(cmd.OutOrStdout(), "issue %s: %s %s\n", it.Site, it.Kind, it.Name)
					}
				}
			}
			return fmt.Errorf("%d approval reference(s) cannot be resolved; fix them or revoke the site: %w", total, kcerrors.ErrBlocked)
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON list")
	cmd.Flags().BoolVar(&check, "check", false, "Resolve each approved entry name against the store")
	return cmd
}

func sortedIssueSites(issues map[string][]siteIssue) []string {
	keys := make([]string, 0, len(issues))
	for key := range issues {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func newLoginStatusCmd(a *app.App) *cobra.Command {
	var siteFlag, cdpURL, account string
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
			if account != "" {
				if err := login.ValidAccount(account); err != nil {
					return fmt.Errorf("--account %v: %w", err, kcerrors.ErrUsage)
				}
			}
			key := login.ApprovalKey(host, account)
			if cdpURL == "" {
				return fmt.Errorf("--cdp is required: %w", kcerrors.ErrUsage)
			}
			ctx := readCtx(cmd, "login")
			target, err := login.ResolveCDP(ctx, cdpURL, host, allowHTTP)
			if err != nil {
				return err
			}
			site, approved := a.Config.Login[key]
			if !approved {
				printSession(cmd, login.Session{State: login.SessionNeedsApproval, Site: host, Account: account}, asJSON)
				return fmt.Errorf("%s is not approved; run 'kc login approve %s --credential NAME': %w", key, host, kcerrors.ErrBlocked)
			}
			if site.Origin != "" {
				if err := login.MatchOrigin(host, site.Origin, true); err != nil {
					return fmt.Errorf("approved origin for %s is invalid; re-run approve --force: %w", host, kcerrors.ErrUsage)
				}
			}
			session, err := login.Observe(ctx, login.Options{
				Site:      approvalSite(host, account, site),
				CDPURL:    target,
				AllowHTTP: allowHTTP,
			})
			if session.Site == "" {
				session.Site = host
			}
			session.Account = account
			printSession(cmd, session, asJSON)
			_ = login.AppendEvent(a.Home, login.Event{
				Event:  "login.status",
				Site:   key,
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
	cmd.Flags().StringVar(&account, "account", "", "Approved account label on that site")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL, or a loopback HTTP endpoint such as http://127.0.0.1:9222")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON result")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow http for localhost development sites")
	return cmd
}

func printSession(cmd *cobra.Command, s login.Session, asJSON bool) {
	if asJSON {
		payload := struct {
			V            int    `json:"v"`
			Status       string `json:"status"`
			Site         string `json:"site,omitempty"`
			Account      string `json:"account,omitempty"`
			Reason       string `json:"reason,omitempty"`
			ObservedHost string `json:"observed_host,omitempty"`
		}{V: 1, Status: string(s.State), Site: s.Site, Account: s.Account, Reason: s.Reason, ObservedHost: s.ObservedHost}
		enc := json.NewEncoder(cmd.OutOrStdout())
		enc.SetIndent("", "  ")
		_ = enc.Encode(payload)
		return
	}
	where := s.Site
	if s.Account != "" {
		where += "#" + s.Account
	}
	if s.ObservedHost != "" {
		where += " observed=" + s.ObservedHost
	}
	if s.Reason != "" {
		fmt.Fprintf(cmd.OutOrStdout(), "%s %s (%s)\n", s.State, where, s.Reason)
		return
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s %s\n", s.State, where)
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
// otpLookupStatus names the outcome of one one-time-code lookup so a run that
// reports otp_missing can be told apart from a broken store or a denied read.
// It never carries a value.
func otpLookupStatus(err error) string {
	if err == nil {
		return "ok"
	}
	if kcerrors.Code(err) == kcerrors.ExitNotFound {
		return "missing"
	}
	return "lookup_failed"
}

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
			Account    string `json:"account,omitempty"`
			Credential string `json:"credential"`
			Username   bool   `json:"username"`
			OTP        bool   `json:"otp"`
			Origin     string `json:"origin,omitempty"`
		}{V: 1, Status: "dry_run", Site: site.Host, Account: site.Account, Credential: site.Credential, Username: username != "", OTP: waitOTP, Origin: site.Origin}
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

// approvalSite builds the observation target for one approval. It carries every
// field a read-only check needs: the origin to verify, the extra session hosts
// the human approved, and the account label for the result.
func approvalSite(host, account string, site config.LoginSite) login.Site {
	return login.Site{
		Host:         host,
		Account:      account,
		Origin:       site.Origin,
		SessionHosts: site.SessionHosts,
	}
}
