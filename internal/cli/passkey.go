package cli

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/cdp"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/interactive"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/passkey"
	"github.com/spf13/cobra"
)

func newPasskeyCmd(a *app.App) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "passkey",
		Short: "Register and use WebAuthn passkeys without exposing the key",
		Long: "Sign in with passkeys for relying parties approved by 'kc passkey approve'.\n" +
			"The private key stays in the keycli store; the command prints a status\n" +
			"line and never the key, signature or user handle.",
		Args: cobra.NoArgs,
	}
	cmd.AddCommand(newPasskeyApproveCmd(a))
	cmd.AddCommand(newPasskeyRevokeCmd(a))
	cmd.AddCommand(newPasskeySitesCmd(a))
	cmd.AddCommand(newPasskeyListCmd(a))
	cmd.AddCommand(newPasskeyRegisterCmd(a))
	cmd.AddCommand(newPasskeyLoginCmd(a))
	return cmd
}

func newPasskeyApproveCmd(a *app.App) *cobra.Command {
	var origin, username string
	var noAuto, yes, force, allowHTTP bool
	cmd := &cobra.Command{
		Use:   "approve HOST",
		Short: "Approve one relying party for agent passkeys (human action)",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := passkey.NormalizeRP(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if !yes && !interactive.IsTerminal(os.Stdin) {
				return fmt.Errorf("approval must be run by the user in a terminal (or pass --yes explicitly): %w", kcerrors.ErrUsage)
			}
			var entry config.PasskeySite
			if err := a.UpdateConfig(func(c *config.Config) error {
				existing, exists := c.Passkey[host]
				if exists && !force {
					return fmt.Errorf("%s is already approved; pass --force to change the approved origin: %w", host, kcerrors.ErrUsage)
				}
				useOrigin := origin
				if !cmd.Flags().Changed("origin") && exists && existing.Origin != "" {
					useOrigin = existing.Origin
				}
				useName := username
				if exists && !cmd.Flags().Changed("username") {
					useName = existing.UserName
				}
				auto := true
				if exists && existing.Auto != nil {
					auto = existing.AutoEnabled()
				}
				if cmd.Flags().Changed("no-auto") {
					auto = !noAuto
				}
				var err error
				entry, err = passkey.SetApproval(c, host, useOrigin, useName, &auto, allowHTTP)
				if err != nil {
					return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
				}
				return nil
			}); err != nil {
				return err
			}
			_ = passkey.AppendEvent(a.Home, passkey.Event{
				Event:  "passkey.approve",
				Site:   host,
				Status: "approved",
				Agent:  a.Resolver.CurrentAgent(),
				PID:    os.Getpid(),
			})
			fmt.Fprintf(cmd.OutOrStdout(), "approved %s -> %s\n", host, entry.Origin)
			fmt.Fprintf(cmd.OutOrStdout(), "next: kc passkey register --site %s --cdp ws://127.0.0.1:PORT/devtools/page/ID\n", host)
			return nil
		},
	}
	cmd.Flags().StringVar(&origin, "origin", "", "Approved origin (default https://HOST)")
	cmd.Flags().StringVar(&username, "username", "", "Default user name for registrations")
	cmd.Flags().BoolVar(&noAuto, "no-auto", false, "Ask for a human approval on every signature")
	cmd.Flags().BoolVar(&yes, "yes", false, "Approve without a terminal prompt (for the user's scripts)")
	cmd.Flags().BoolVar(&force, "force", false, "Change an existing approval (including its origin)")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow an http localhost origin")
	return cmd
}

func newPasskeyRevokeCmd(a *app.App) *cobra.Command {
	return &cobra.Command{
		Use:   "revoke HOST",
		Short: "Remove a relying party from the passkey allowlist",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			host, err := passkey.NormalizeRP(args[0])
			if err != nil {
				return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
			}
			if err := a.UpdateConfig(func(c *config.Config) error {
				if !passkey.Revoke(c, host) {
					return fmt.Errorf("%s is not approved: %w", host, kcerrors.ErrNotFound)
				}
				return nil
			}); err != nil {
				return err
			}
			_ = passkey.AppendEvent(a.Home, passkey.Event{
				Event:  "passkey.revoke",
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

func newPasskeySitesCmd(a *app.App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "sites",
		Short: "List approved relying parties (never keys)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			type siteJSON struct {
				Site       string `json:"site"`
				Origin     string `json:"origin"`
				UserName   string `json:"username,omitempty"`
				ApprovedAt string `json:"approved_at,omitempty"`
				Auto       bool   `json:"auto"`
			}
			hosts := make([]string, 0, len(a.Config.Passkey))
			for host := range a.Config.Passkey {
				hosts = append(hosts, host)
			}
			sort.Strings(hosts)
			out := make([]siteJSON, 0, len(hosts))
			for _, host := range hosts {
				site := a.Config.Passkey[host]
				out = append(out, siteJSON{
					Site:       host,
					Origin:     site.Origin,
					UserName:   site.UserName,
					ApprovedAt: site.ApprovedAt,
					Auto:       site.AutoEnabled(),
				})
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				return enc.Encode(map[string]any{"v": 1, "sites": out})
			}
			if len(out) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no approved passkey sites")
				return nil
			}
			for _, s := range out {
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\n", s.Site, s.Origin)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print versioned JSON")
	return cmd
}

func newPasskeyListCmd(a *app.App) *cobra.Command {
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List stored passkey credentials (no key material)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			type credentialJSON struct {
				Site       string `json:"site"`
				UserName   string `json:"user_name,omitempty"`
				Credential string `json:"credential"`
				SignCount  int64  `json:"sign_count"`
				CreatedAt  string `json:"created_at,omitempty"`
				UsedAt     string `json:"last_used_at,omitempty"`
				Suspect    bool   `json:"suspect,omitempty"`
			}
			f, err := passkey.Load(a.Home)
			if err != nil {
				return err
			}
			items := make([]credentialJSON, 0, len(f.Credentials))
			for _, c := range f.Credentials {
				items = append(items, credentialJSON{
					Site:       c.RPID,
					UserName:   c.UserName,
					Credential: passkey.Prefix(c.CredentialID),
					SignCount:  c.SignCount,
					CreatedAt:  c.CreatedAt,
					UsedAt:     c.LastUsedAt,
					Suspect:    c.Suspect,
				})
			}
			if asJSON {
				enc := json.NewEncoder(cmd.OutOrStdout())
				return enc.Encode(map[string]any{"v": 1, "credentials": items})
			}
			if len(items) == 0 {
				fmt.Fprintln(cmd.OutOrStdout(), "no stored passkey credentials")
				return nil
			}
			for _, c := range items {
				state := ""
				if c.Suspect {
					state = "\tsuspect"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s\t%s\t%s\t%d%s\n", c.Site, c.UserName, c.Credential, c.SignCount, state)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print versioned JSON")
	return cmd
}

func newPasskeyRegisterCmd(a *app.App) *cobra.Command {
	var siteFlag, cdpURL, userName string
	var asJSON, allowHTTP bool
	cmd := &cobra.Command{
		Use:   "register",
		Short: "Create a passkey on an approved page and store the key",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPasskeyOp(cmd, a, "register", siteFlag, cdpURL, userName, asJSON, allowHTTP)
		},
	}
	cmd.Flags().StringVar(&siteFlag, "site", "", "Approved relying party (for example github.com)")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL (loopback only)")
	cmd.Flags().StringVar(&userName, "user-name", "", "User name for the new credential")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print versioned JSON")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow an http localhost origin")
	_ = cmd.MarkFlagRequired("site")
	_ = cmd.MarkFlagRequired("cdp")
	return cmd
}

func newPasskeyLoginCmd(a *app.App) *cobra.Command {
	var siteFlag, cdpURL, userName string
	var asJSON, allowHTTP bool
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Sign in with a stored passkey for an approved page",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runPasskeyOp(cmd, a, "login", siteFlag, cdpURL, userName, asJSON, allowHTTP)
		},
	}
	cmd.Flags().StringVar(&siteFlag, "site", "", "Approved relying party (for example github.com)")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Chrome DevTools page WebSocket URL (loopback only)")
	cmd.Flags().StringVar(&userName, "user-name", "", "Stored user name to use")
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print versioned JSON")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow an http localhost origin")
	_ = cmd.MarkFlagRequired("site")
	_ = cmd.MarkFlagRequired("cdp")
	return cmd
}

// resolverSecrets adapts the resolver (policy + audit aware) for the broker.
type resolverSecrets struct {
	app *app.App
}

func (r resolverSecrets) Get(ctx context.Context, name string) ([]byte, error) {
	value, _, err := r.app.Resolver.Get(ctx, name)
	return value, err
}

func (r resolverSecrets) Set(ctx context.Context, name string, value []byte) error {
	return r.app.Resolver.Set(ctx, name, value, backend.Meta{})
}

func runPasskeyOp(cmd *cobra.Command, a *app.App, op, rawSite, cdpURL, userName string, asJSON, allowHTTP bool) error {
	host, err := passkey.NormalizeRP(rawSite)
	if err != nil {
		return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
	}
	if err := cdp.ValidateURL(cdpURL); err != nil {
		return fmt.Errorf("%v: %w", err, kcerrors.ErrUsage)
	}
	ctx, cancel := context.WithTimeout(cmd.Context(), 60*time.Second)
	defer cancel()
	client, err := cdp.Dial(ctx, cdpURL)
	if err != nil {
		return fmt.Errorf("browser is not reachable: %w", kcerrors.ErrBlocked)
	}
	defer client.Close()

	origin, err := passkey.BrowserOrigin(ctx, client)
	if err != nil {
		return fmt.Errorf("browser origin is not readable: %w", kcerrors.ErrBlocked)
	}
	consent := func(host string) error {
		if !interactive.IsTerminal(os.Stdin) {
			// Not a refusal: a human can still finish the step.
			return passkey.ErrConsentRequired
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "sign with a passkey for %s? [y/N] ", host)
		line, readErr := bufio.NewReader(os.Stdin).ReadString('\n')
		if readErr != nil {
			return passkey.ErrConsentRequired
		}
		switch strings.ToLower(strings.TrimSpace(line)) {
		case "y", "yes":
			return nil
		default:
			return passkey.ErrConsentDeclined
		}
	}
	gate := func() error {
		_, gateErr := passkey.Authorize(a.Config, host, origin, allowHTTP, consent)
		return gateErr
	}
	deps := passkey.Deps{
		Home:      a.Home,
		Secrets:   resolverSecrets{app: a},
		Origin:    origin,
		Authorize: gate,
	}
	var res passkey.Result
	if op == "register" {
		res, err = passkey.Register(ctx, client, passkey.Options{Site: host, UserName: userName}, deps)
	} else {
		res, err = passkey.Login(ctx, client, passkey.Options{Site: host, UserName: userName}, deps)
	}
	if err != nil && errors.Is(err, kcerrors.ErrDenied) {
		res.Status, res.Reason = passkey.StatusDenied, "policy_denied"
	}
	event := "passkey." + op
	_ = passkey.AppendEvent(a.Home, passkey.Event{
		Event:      event,
		Site:       host,
		Credential: res.Credential,
		Status:     string(res.Status),
		Reason:     res.Reason,
		Agent:      a.Resolver.CurrentAgent(),
		PID:        os.Getpid(),
	})
	printPasskeyResult(cmd, res, asJSON)
	switch res.ExitCode() {
	case 0:
		return nil
	case 3:
		if err != nil {
			return fmt.Errorf("%v: %w", err, kcerrors.ErrBlocked)
		}
		return fmt.Errorf("%s: %w", res.Reason, kcerrors.ErrBlocked)
	case 5:
		return fmt.Errorf("%s: %w", res.Reason, kcerrors.ErrDenied)
	default:
		if err != nil {
			return err
		}
		return fmt.Errorf("%s", res.Reason)
	}
}

func printPasskeyResult(cmd *cobra.Command, res passkey.Result, asJSON bool) {
	if asJSON {
		enc := json.NewEncoder(cmd.OutOrStdout())
		_ = enc.Encode(res)
		return
	}
	line := string(res.Status)
	if res.Site != "" {
		line += "\t" + res.Site
	}
	if res.Credential != "" {
		line += "\t" + res.Credential
	}
	if res.Reason != "" {
		line += "\t" + res.Reason
	}
	fmt.Fprintln(cmd.OutOrStdout(), line)
}
