package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/spf13/cobra"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/login"
)

// inventoryLast is the newest recorded run for one approval.
type inventoryLast struct {
	TS         string `json:"ts,omitempty"`
	Event      string `json:"event,omitempty"`
	Status     string `json:"status,omitempty"`
	Reason     string `json:"reason,omitempty"`
	AgeSeconds *int64 `json:"age_seconds,omitempty"`
}

// inventoryLive is a read-only observation made during this command.
type inventoryLive struct {
	Status       string `json:"status"`
	Reason       string `json:"reason,omitempty"`
	ObservedHost string `json:"observed_host,omitempty"`
	At           string `json:"at"`
}

type inventoryRow struct {
	Host            string         `json:"host"`
	Account         string         `json:"account,omitempty"`
	Credential      string         `json:"credential"`
	CredentialState string         `json:"credential_state"`
	Origin          string         `json:"origin,omitempty"`
	OTP             bool           `json:"otp"`
	OTPName         string         `json:"otp_name,omitempty"`
	OTPState        string         `json:"otp_state"`
	OTPPath         []string       `json:"otp_path,omitempty"`
	OTPAfter        []string       `json:"otp_after,omitempty"`
	SessionHosts    []string       `json:"session_hosts,omitempty"`
	Auto            bool           `json:"auto"`
	Last            *inventoryLast `json:"last,omitempty"`
	State           string         `json:"state"`
	Live            *inventoryLive `json:"live,omitempty"`
	Needs           []string       `json:"needs,omitempty"`
}

// A read-only signed-out check cannot turn a rejected submission into
// an expired session. Keep the raw last event visible for troubleshooting.
func rejectedBeforeObservation(events []login.Event, key, credential string) bool {
	for i := len(events) - 1; i >= 0; i-- {
		ev := events[i]
		if ev.Site != key {
			continue
		}
		if ev.Event == "login.otp" {
			continue
		}
		if ev.Credential != "" && ev.Credential != credential {
			return false
		}
		switch ev.Event {
		case "login.status":
			if ev.Status == "signed_in" {
				return false
			}
			continue
		case "login.identifier", "login.approve":
			continue
		}
		return ev.Event == "login.fill" && ev.Status == "rejected" && ev.Credential == credential
	}
	return false
}

// newLoginInventoryCmd answers "what is approved, what is still stored, and how
// did the last run end" from local state only. The session itself lives in the
// browser, so a live read is optional and named as such.
func newLoginInventoryCmd(a *app.App) *cobra.Command {
	var asJSON, check, allowHTTP bool
	var siteFlag, account, cdpURL string
	var staleAfter time.Duration
	cmd := &cobra.Command{
		Use:   "inventory",
		Short: "Summarise approvals, stored entries and the last recorded outcome",
		Long: "Print one row per approved site: the stored entry names it points at,\n" +
			"whether those entries still exist, the last recorded run, and the action\n" +
			"that remains. It reads no page unless --cdp is given, and never prints a\n" +
			"secret or a page's text.",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			now := time.Now().UTC()
			issues, err := approvalIssues(cmd.Context(), a)
			if err != nil {
				return err
			}
			events, err := login.ReadEvents(a.Home, 4000)
			if err != nil {
				return err
			}

			keys := make([]string, 0, len(a.Config.Login))
			for key := range a.Config.Login {
				host, acc := login.SplitApprovalKey(key)
				if siteFlag != "" {
					want, verr := login.NormalizeHost(siteFlag)
					if verr != nil {
						return fmt.Errorf("%v: %w", verr, kcerrors.ErrUsage)
					}
					if host != want {
						continue
					}
				}
				if account != "" && acc != account {
					continue
				}
				keys = append(keys, key)
			}
			sort.Strings(keys)

			rows := make([]inventoryRow, 0, len(keys))
			counts := map[string]int{}
			needCount := 0
			for _, key := range keys {
				host, acc := login.SplitApprovalKey(key)
				s := a.Config.Login[key]
				row := inventoryRow{
					Host:            host,
					Account:         acc,
					Credential:      s.Credential,
					CredentialState: "ok",
					Origin:          s.Origin,
					OTP:             s.OTP != "",
					OTPState:        "none",
					OTPPath:         s.OTPPath,
					OTPAfter:        s.OTPAfter,
					SessionHosts:    s.SessionHosts,
					Auto:            s.AutoEnabled(),
				}
				if row.OTP {
					row.OTPName = loginOTPEntryName(a, login.Site{Credential: s.Credential, OTP: s.OTP})
					row.OTPState = "ok"
				}
				for _, it := range issues[key] {
					switch it.Kind {
					case "credential_missing", "credential_not_set":
						row.CredentialState = "missing"
					case "otp_missing":
						row.OTPState = "missing"
					}
					row.Needs = append(row.Needs, login.IntegrityNeedsAction(it.Kind)...)
				}

				last := login.LastEvent(events, key)
				row.State = login.Classify(last, now, staleAfter)
				if row.State != login.StateBlocked && rejectedBeforeObservation(events, key, s.Credential) {
					row.State = login.StateRejected
				}
				if last != nil {
					row.Last = &inventoryLast{TS: last.TS, Event: last.Event, Status: last.Status, Reason: last.Reason}
					if age, ok := login.EventAge(last, now); ok {
						secs := int64(age.Seconds())
						row.Last.AgeSeconds = &secs
					}
					row.Needs = append(row.Needs, login.NeedsAction(row.State, last.Reason)...)
				} else {
					row.Needs = append(row.Needs, login.NeedsAction(row.State, "")...)
				}
				// A missing credential is the stronger fact: the recorded
				// outcome cannot be acted on until the entry exists again.
				if row.CredentialState != "ok" {
					row.State = login.StateBlocked
				}
				if len(row.Needs) > 0 {
					needCount++
				}
				counts[row.State]++
				rows = append(rows, row)
			}

			if cdpURL != "" {
				if siteFlag == "" {
					return fmt.Errorf("--cdp needs --site so the observation has one approval to read: %w", kcerrors.ErrUsage)
				}
				if len(rows) != 1 {
					return fmt.Errorf("--cdp probes exactly one approval; %d matched: %w", len(rows), kcerrors.ErrUsage)
				}
				host, _ := login.SplitApprovalKey(keys[0])
				s := a.Config.Login[keys[0]]
				session, oerr := observeForInventory(cmd, a, host, account, s, cdpURL, allowHTTP)
				if oerr != nil {
					// An unreadable page is reported, not hidden: the row still
					// carries the reason so a caller can gate on it.
					rows[0].Live = &inventoryLive{Status: string(session.State), Reason: session.Reason, ObservedHost: session.ObservedHost, At: now.Format(time.RFC3339)}
				} else {
					rows[0].Live = &inventoryLive{Status: string(session.State), Reason: session.Reason, ObservedHost: session.ObservedHost, At: now.Format(time.RFC3339)}
					// Record the observation so the next inventory has a
					// timestamp for it. This is a status event, not a fill.
					_ = login.AppendEvent(a.Home, login.Event{
						Event:      "login.status",
						Site:       keys[0],
						Credential: s.Credential,
						Status:     string(session.State),
						Reason:     session.Reason,
						Agent:      a.Resolver.CurrentAgent(),
						PID:        os.Getpid(),
					})
					previous := rows[0].State
					switch session.State {
					case login.SessionSignedIn:
						rows[0].State = login.StateSignedIn
					case login.SessionSignedOut, login.SessionUnknown:
						if rows[0].CredentialState == "ok" {
							if rejectedBeforeObservation(events, keys[0], s.Credential) {
								rows[0].State = login.StateRejected
							} else if session.State == login.SessionSignedOut {
								rows[0].State = login.StateExpired
							}
						}
					case login.SessionCaptcha, login.SessionMFAPrompt:
						rows[0].State = login.StateBlocked
					}
					if previous != rows[0].State {
						counts[previous]--
						counts[rows[0].State]++
						if len(rows[0].Needs) > 0 {
							needCount--
						}
						rows[0].Needs = login.NeedsAction(rows[0].State, session.Reason)
						for _, it := range issues[keys[0]] {
							rows[0].Needs = append(rows[0].Needs, login.IntegrityNeedsAction(it.Kind)...)
						}
						if len(rows[0].Needs) > 0 {
							needCount++
						}
					}
				}
			}

			if asJSON {
				payload := struct {
					V           int            `json:"v"`
					GeneratedAt string         `json:"generated_at"`
					StaleAfter  string         `json:"stale_after"`
					Sites       []inventoryRow `json:"sites"`
					Issues      []siteIssue    `json:"issues,omitempty"`
					Counts      map[string]int `json:"counts"`
				}{
					V:           1,
					GeneratedAt: now.Format(time.RFC3339),
					StaleAfter:  staleAfter.String(),
					Sites:       rows,
					Counts:      counts,
				}
				for _, key := range sortedIssueSites(issues) {
					if siteFlag != "" {
						host, _ := login.SplitApprovalKey(key)
						want, _ := login.NormalizeHost(siteFlag)
						if host != want {
							continue
						}
					}
					payload.Issues = append(payload.Issues, issues[key]...)
				}
				enc := json.NewEncoder(cmd.OutOrStdout())
				enc.SetIndent("", "  ")
				if err := enc.Encode(payload); err != nil {
					return err
				}
			} else {
				if len(rows) == 0 {
					fmt.Fprintln(cmd.OutOrStdout(), "no approved login sites")
				}
				for _, row := range rows {
					where := row.Host
					if row.Account != "" {
						where += "#" + row.Account
					}
					age := "no run"
					if row.Last != nil {
						age = "last " + login.FormatAge(secondsToDuration(row.Last.AgeSeconds), row.Last.AgeSeconds != nil)
						if row.Last.Reason != "" {
							age += " (" + row.Last.Status + "/" + row.Last.Reason + ")"
						}
					}
					live := ""
					if row.Live != nil {
						live = "  live=" + row.Live.Status
						if row.Live.Reason != "" {
							live += "/" + row.Live.Reason
						}
						if row.Live.ObservedHost != "" {
							live += "@" + row.Live.ObservedHost
						}
					}
					fmt.Fprintf(cmd.OutOrStdout(), "%-34s %-12s credential=%s otp=%s  %s%s\n",
						where, row.State, row.CredentialState, row.OTPState, age, live)
					for _, need := range row.Needs {
						fmt.Fprintf(cmd.OutOrStdout(), "    needs: %s\n", need)
					}
				}
			}

			if check && needCount > 0 {
				return fmt.Errorf("%d approval(s) need action before the next run: %w", needCount, kcerrors.ErrBlocked)
			}
			return nil
		},
	}
	cmd.Flags().BoolVar(&asJSON, "json", false, "Print a versioned JSON report")
	cmd.Flags().BoolVar(&check, "check", false, "Exit non-zero when any approval needs action")
	cmd.Flags().StringVar(&siteFlag, "site", "", "Only this approved site host")
	cmd.Flags().StringVar(&account, "account", "", "Only this approved account label")
	cmd.Flags().StringVar(&cdpURL, "cdp", "", "Read the page once through CDP (needs --site)")
	cmd.Flags().BoolVar(&allowHTTP, "allow-http", false, "Allow http for localhost development sites")
	cmd.Flags().DurationVar(&staleAfter, "stale-after", 168*time.Hour, "Age after which a session claim is reported stale")
	return cmd
}

// observeForInventory performs one read-only observation for the selected
// approval. It mirrors `kc login status` but keeps the row's account filter.
func observeForInventory(cmd *cobra.Command, a *app.App, host, account string, s config.LoginSite, cdpURL string, allowHTTP bool) (login.Session, error) {
	ctx := readCtx(cmd, "login")
	target, err := login.ResolveCDP(ctx, cdpURL, host, allowHTTP)
	if err != nil {
		return login.Session{State: login.SessionUnknown, Site: host, Account: account, Reason: "cdp_unresolved"}, err
	}
	session, err := login.Observe(ctx, login.Options{
		Site:      approvalSite(host, account, s),
		CDPURL:    target,
		AllowHTTP: allowHTTP,
	})
	if session.Site == "" {
		session.Site = host
	}
	if session.Account == "" {
		session.Account = account
	}
	return session, err
}

func secondsToDuration(secs *int64) time.Duration {
	if secs == nil {
		return 0
	}
	return time.Duration(*secs) * time.Second
}
