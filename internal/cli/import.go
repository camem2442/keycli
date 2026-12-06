package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"

	"filippo.io/age"
	"github.com/camem2442/keycli/internal/agebundle"
	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/applecsv"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/opcsv"
	"github.com/camem2442/keycli/internal/secretmeta"
	"github.com/camem2442/keycli/internal/transferguard"
	"github.com/spf13/cobra"
)

func newImportCmd(a *app.App) *cobra.Command {
	var expectedDigest, verifiedRecipient, expectedName string
	var force bool
	var format, inputFile string
	var allowPlaintext, dryRun, keepOTP, keepNotes, includeArchived, report bool
	cmd := &cobra.Command{
		Use:   "import",
		Short: "Import an age bundle from stdin, or an Apple Passwords CSV, into the file store",
		RunE: func(cmd *cobra.Command, args []string) error {
			keepOTPForFormat := keepOTP
			if format == "1password-csv" && !cmd.Flags().Changed("keep-otp") {
				// A 1Password export is the migration path for its TOTP entries;
				// dropping them by default would make the replacement lossy.
				keepOTPForFormat = true
			}
			switch format {
			case "":
			case "csv":
				if cmd.Flags().Changed("expected-sha256") || cmd.Flags().Changed("verified-recipient") ||
					cmd.Flags().Changed("expected-name") {
					return fmt.Errorf("--expected-sha256, --verified-recipient and --expected-name apply to age bundles, not --format csv")
				}
				if includeArchived {
					return fmt.Errorf("--include-archived applies only to --format 1password-csv")
				}
				return importAppleCSV(cmd, a, inputFile, allowPlaintext, dryRun, keepOTPForFormat, keepNotes, report, force)
			case "1password-csv":
				if cmd.Flags().Changed("expected-sha256") || cmd.Flags().Changed("verified-recipient") ||
					cmd.Flags().Changed("expected-name") {
					return fmt.Errorf("--expected-sha256, --verified-recipient and --expected-name apply to age bundles, not --format 1password-csv")
				}
				return importOnePasswordCSV(cmd, a, inputFile, allowPlaintext, dryRun, keepOTPForFormat, keepNotes, includeArchived, report, force)
			default:
				return fmt.Errorf("unknown --format %q; supported: csv (Apple Passwords), 1password-csv", format)
			}
			if inputFile != "" || allowPlaintext || dryRun || keepOTP || keepNotes || includeArchived || report {
				return fmt.Errorf("--input-file, --allow-plaintext, --dry-run, --keep-otp, --keep-notes, --include-archived and --report apply only to CSV formats")
			}
			guarded := cmd.Flags().Changed("expected-sha256") || cmd.Flags().Changed("verified-recipient") || cmd.Flags().Changed("expected-name")
			if guarded && (expectedDigest == "" || verifiedRecipient == "" || expectedName == "") {
				return fmt.Errorf("guarded import requires --expected-sha256, --verified-recipient and --expected-name")
			}
			fs, err := a.FileStore(cmd.Context())
			if err != nil {
				return err
			}
			id, err := fs.LoadIdentityForImport()
			if err != nil {
				return err
			}
			if guarded {
				x, ok := id.(*age.X25519Identity)
				if !ok {
					return fmt.Errorf("guarded import requires an X25519 identity")
				}
				if err := transferguard.CheckRecipient(x.Recipient().String(), verifiedRecipient); err != nil {
					return err
				}
				data, err := transferguard.ReadVerified(os.Stdin, expectedDigest)
				if err != nil {
					return err
				}
				secrets, err := agebundle.Decrypt(bytes.NewReader(data), id)
				if err != nil {
					return err
				}
				canonicalName := a.Resolver.CanonicalName(expectedName)
				value, err := transferguard.SingleExpected(secrets, canonicalName)
				if err != nil {
					return err
				}
				return fs.SetIfAbsent(cmd.Context(), canonicalName, value, backend.Meta{})
			}
			secrets, err := agebundle.Decrypt(os.Stdin, id)
			if err != nil {
				return err
			}
			// An unguarded import used to overwrite existing names silently.
			// Refuse by default so a bundle cannot replace a live credential.
			items, err := a.Resolver.List(cmd.Context())
			if err != nil {
				return err
			}
			existing := make(map[string]bool, len(items))
			for _, it := range items {
				existing[strings.ToLower(it.Name)] = true
			}
			overwrites := overwriteCandidates(secrets, existing, a.Resolver.CanonicalName)
			if len(overwrites) > 0 && !force {
				return fmt.Errorf("refusing to overwrite %d existing secret(s): %s (re-run with --force)",
					len(overwrites), strings.Join(overwrites, ", "))
			}
			if len(overwrites) > 0 {
				fmt.Fprintf(cmd.ErrOrStderr(), "kc: --force: overwriting %d existing secret(s): %s\n",
					len(overwrites), strings.Join(overwrites, ", "))
			}
			stored, err := secretmeta.StoredAll(cmd.Context(), a.Resolver)
			if err != nil {
				return err
			}
			// Names that already existed are only written with --force. New names
			// are created atomically: the pre-flight list above is not held under
			// the store lock, so a concurrent writer can otherwise create a name
			// between the check and the set and be silently overwritten.
			fresh := make(map[string][]byte, len(secrets))
			for name, val := range secrets {
				canonical := a.Resolver.CanonicalName(name)
				if existing[strings.ToLower(canonical)] {
					prev, ok := stored[secretmeta.Key(a.Resolver, name)]
					meta := secretmeta.Preserve(prev, ok, backend.Meta{})
					if err := a.Resolver.Set(cmd.Context(), canonical, val, meta); err != nil {
						return err
					}
					continue
				}
				fresh[canonical] = val
			}
			if err := createImports(cmd.Context(), fs, fresh); err != nil {
				return err
			}
			// The bundle carries no expiry, so ownership must be explicit.
			fmt.Fprintf(cmd.ErrOrStderr(),
				"kc: imported %d secret(s) with no expiry — record rotation ownership; `kc ls` shows expires\n", len(secrets))
			return nil
		},
	}
	cmd.Flags().StringVar(&expectedDigest, "expected-sha256", "", "independently verified SHA-256 of bundle")
	cmd.Flags().StringVar(&verifiedRecipient, "verified-recipient", "", "receiver public recipient independently verified by operator")
	cmd.Flags().StringVar(&expectedName, "expected-name", "", "single expected secret name; existing values are not overwritten")
	cmd.Flags().BoolVar(&force, "force", false, "Allow an unguarded import to overwrite existing secret names")
	cmd.Flags().StringVar(&format, "format", "", "csv (Apple Passwords) or 1password-csv instead of an age bundle")
	cmd.Flags().StringVar(&inputFile, "input-file", "", "with a CSV format: read this file instead of stdin")
	cmd.Flags().BoolVar(&allowPlaintext, "allow-plaintext", false, "with a CSV format: acknowledge that the input is unencrypted")
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "with a CSV format: print the names that would be imported, write nothing")
	cmd.Flags().BoolVar(&keepOTP, "keep-otp", false, "with a CSV format: store each verification code as NAME.otp (default on for 1password-csv)")
	cmd.Flags().BoolVar(&keepNotes, "keep-notes", false, "with CSV formats: also copy the Notes cell into kc metadata (readable by agents via ls --json)")
	cmd.Flags().BoolVar(&includeArchived, "include-archived", false, "with --format 1password-csv: import archived entries too (default skips them)")
	cmd.Flags().BoolVar(&report, "report", false, "with a CSV format: print a versioned JSON summary of counts on stdout")
	return cmd
}

// absentCreator is the atomic create used for imported names that did not
// exist when the bundle was checked.
type absentCreator interface {
	SetIfAbsent(ctx context.Context, name string, value []byte, meta backend.Meta) error
}

// createImports writes names that were absent at pre-flight time. It relies on
// the store's atomic create so a name added by a concurrent writer after the
// list is refused instead of overwritten.
func createImports(ctx context.Context, target absentCreator, values map[string][]byte) error {
	names := make([]string, 0, len(values))
	for name := range values {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := target.SetIfAbsent(ctx, name, values[name], backend.Meta{}); err != nil {
			return fmt.Errorf("refusing to overwrite %q created during import: %w", name, err)
		}
	}
	return nil
}

// csvPlan is one secret that a CSV import will write.
type csvPlan struct {
	name  string
	value []byte
	meta  backend.Meta
}

// importAppleCSV turns the six-column Apple Passwords CSV into secrets. The
// password column becomes the value; username, URL and the original notes
// become metadata. Verification codes are secrets too, so they are never
// copied into the note field — that field is readable through `kc ls --json`.
func importAppleCSV(cmd *cobra.Command, a *app.App, inputFile string, allowPlaintext, dryRun, keepOTP, keepNotes, report, force bool) error {
	if !allowPlaintext {
		return fmt.Errorf("csv input is plaintext; re-run with --allow-plaintext")
	}
	var r io.Reader = cmd.InOrStdin()
	if inputFile != "" {
		f, err := os.Open(inputFile)
		if err != nil {
			return fmt.Errorf("open csv input: %w", err)
		}
		defer f.Close()
		r = f
	}
	rows, err := applecsv.Parse(r)
	if err != nil {
		return err
	}
	return importCSVRows(cmd, a, rows, dryRun, keepOTP, keepNotes, report, force, "Apple Passwords", len(rows), 0)
}

// importOnePasswordCSV converts a 1Password 8 CSV export into the same plan
// the Apple importer uses. 1Password is a replacement target, not a backend:
// this is a one-way migration path.
func importOnePasswordCSV(cmd *cobra.Command, a *app.App, inputFile string, allowPlaintext, dryRun, keepOTP, keepNotes, includeArchived, report, force bool) error {
	if !allowPlaintext {
		return fmt.Errorf("csv input is plaintext; re-run with --allow-plaintext")
	}
	var r io.Reader = cmd.InOrStdin()
	if inputFile != "" {
		f, err := os.Open(inputFile)
		if err != nil {
			return fmt.Errorf("open csv input: %w", err)
		}
		defer f.Close()
		r = f
	}
	rows, err := opcsv.Parse(r)
	if err != nil {
		return err
	}
	converted, skippedArchived := onePasswordRows(rows, includeArchived)
	return importCSVRows(cmd, a, converted, dryRun, keepOTP, keepNotes, report, force, "1Password", len(rows), skippedArchived)
}

// onePasswordRows maps 1Password rows onto the Apple plan. A bare TOTP seed is
// wrapped in the otpauth form the existing TOTP parser expects.
func onePasswordRows(rows []opcsv.Row, includeArchived bool) ([]applecsv.Row, int) {
	out := make([]applecsv.Row, 0, len(rows))
	skipped := 0
	for _, row := range rows {
		if row.Archived && !includeArchived {
			skipped++
			continue
		}
		otp := strings.TrimSpace(row.OTP)
		if otp != "" && !applecsv.IsOTPAuth(otp) {
			otp = "otpauth://totp?secret=" + url.QueryEscape(otp)
		}
		out = append(out, applecsv.Row{
			Title:    row.Title,
			URL:      row.URL,
			Username: row.Username,
			Password: row.Password,
			Notes:    row.Notes,
			OTPAuth:  otp,
		})
	}
	return out, skipped
}

// importCSVRows writes a parsed CSV plan. source names the migration origin in
// operator messages; skippedArchived is 1Password-only.
func importCSVRows(cmd *cobra.Command, a *app.App, rows []applecsv.Row, dryRun, keepOTP, keepNotes, report, force bool, source string, totalRows, skippedArchived int) error {
	if skippedArchived > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "kc: %s: skipped %d archived entr(ies); use --include-archived to import them\n", source, skippedArchived)
	}
	items, err := a.Resolver.List(cmd.Context())
	if err != nil {
		return err
	}
	existing := make(map[string]bool, len(items))
	for _, it := range items {
		existing[strings.ToLower(it.Name)] = true
	}

	plans, stats := planCSVImport(rows, a.Resolver.CanonicalName, existing, keepOTP, keepNotes, source)
	stats.rows = totalRows
	stats.archived = skippedArchived
	if len(plans) == 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "kc: %s CSV에 가져올 항목이 없습니다 (건너뜀 %d행).\n", source, stats.skipped)
		printImportReport(cmd, source, stats, 0, dryRun, 0, report)
		return nil
	}
	conflicts := conflictNames(plans, existing)

	if dryRun {
		names := make([]string, 0, len(plans))
		for _, p := range plans {
			names = append(names, p.name)
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "kc: dry run: %d secret(s) would be written: %s\n",
			len(names), summarise(names, 20))
		if len(conflicts) > 0 {
			fmt.Fprintf(cmd.ErrOrStderr(),
				"kc: %d name(s) already exist and need --force: %s\n",
				len(conflicts), summarise(conflicts, 10))
		}
		reportCSVSkips(cmd, stats, keepOTP)
		printImportReport(cmd, source, stats, len(plans), true, len(conflicts), report)
		return nil
	}

	if len(conflicts) > 0 && !force {
		printImportReport(cmd, source, stats, len(plans), false, len(conflicts), report)
		return fmt.Errorf("refusing to overwrite %d existing secret(s): %s (re-run with --force)",
			len(conflicts), strings.Join(conflicts, ", "))
	}
	if len(conflicts) > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "kc: --force: overwriting %d existing secret(s): %s\n",
			len(conflicts), strings.Join(conflicts, ", "))
	}

	fs, err := a.FileStore(cmd.Context())
	if err != nil {
		return err
	}
	if err := writeCSVPlans(cmd.Context(), fs, plans, existing, force); err != nil {
		return err
	}
	fmt.Fprintf(cmd.ErrOrStderr(),
		"kc: imported %d secret(s) from %s CSV with no expiry — record rotation ownership; `kc ls` shows expires\n",
		len(plans), source)
	reportCSVSkips(cmd, stats, keepOTP)
	printImportReport(cmd, source, stats, len(plans), false, 0, report)
	fmt.Fprintf(cmd.ErrOrStderr(), "kc: delete the %s source CSV now that the import finished\n", source)
	return nil
}

type csvFileWriter interface {
	Set(context.Context, string, []byte, backend.Meta) error
	SetIfAbsent(context.Context, string, []byte, backend.Meta) error
}

func writeCSVPlans(ctx context.Context, fs csvFileWriter, plans []csvPlan, existing map[string]bool, force bool) error {
	for _, p := range plans {
		write := fs.SetIfAbsent
		// --force applies to conflicts identified before the write. A name
		// created since listing is not part of that set.
		if force && existing[strings.ToLower(p.name)] {
			write = fs.Set
		}
		if err := write(ctx, p.name, p.value, p.meta); err != nil {
			return fmt.Errorf("store %s: %w", p.name, err)
		}
	}
	return nil
}

type csvStats struct {
	rows       int
	archived   int
	skipped    int
	noPassword int
	otp        int
	otpStored  int
	renamed    int
}

// planCSVImport builds the write set: one secret per row with a password, an
// extra NAME.otp per row with a verification code when keepOTP is set.
//
// Names are canonicalised before the conflict check because Resolver.Set
// canonicalises on write: a title that matches an alias ("gh" → "github") must
// not slip past the --force guard. Suffixed names avoid names that already
// exist so a generated "name-2" never overwrites an entry nobody confirmed.
func planCSVImport(rows []applecsv.Row, canonical func(string) string, existing map[string]bool, keepOTP, keepNotes bool, source string) ([]csvPlan, csvStats) {
	var (
		plans []csvPlan
		stats csvStats
		used  = make(map[string]bool, len(rows))
	)
	for _, row := range rows {
		if row.Password == "" {
			stats.skipped++
			stats.noPassword++
			continue
		}
		base := applecsv.NameFromTitle(row.Title)
		canonicalBase := canonical(base)
		name := assignedName(base, canonical, existing, used)
		if name != canonicalBase {
			stats.renamed++
		}
		used[name] = true
		plans = append(plans, csvPlan{
			name:  name,
			value: []byte(row.Password),
			meta: backend.Meta{
				Kind:     "login",
				URL:      row.URL,
				Username: row.Username,
				Note:     csvNote(row, keepNotes),
			},
		})
		if !applecsv.IsOTPAuth(row.OTPAuth) {
			continue
		}
		if !keepOTP {
			stats.otp++
			continue
		}
		otpName := assignedName(name+".otp", canonical, existing, used)
		used[otpName] = true
		stats.otpStored++
		plans = append(plans, csvPlan{
			name:  otpName,
			value: []byte(row.OTPAuth),
			meta: backend.Meta{
				Kind: "otp",
				Note: "otpauth from " + source + " entry " + name,
			},
		})
	}
	return plans, stats
}

// assignedName returns the canonical name for a title. The first row that asks
// for a name gets it even when the store already holds it, so the caller can
// report it as a conflict; later rows and generated names step around both the
// file and the store.
func assignedName(base string, canonical func(string) string, existing, used map[string]bool) string {
	name := canonical(base)
	if !used[name] {
		return name
	}
	for i := 2; ; i++ {
		candidate := canonical(fmt.Sprintf("%s-%d", base, i))
		if !used[candidate] && !existing[candidate] {
			return candidate
		}
	}
}

// csvNote keeps the Notes cell only when asked: it is readable through
// `kc ls --json`, and people do keep recovery codes and seeds there.
func csvNote(row applecsv.Row, keepNotes bool) string {
	if keepNotes {
		return row.Notes
	}
	return ""
}

func conflictNames(plans []csvPlan, existing map[string]bool) []string {
	var out []string
	for _, p := range plans {
		if existing[strings.ToLower(p.name)] {
			out = append(out, p.name)
		}
	}
	sort.Strings(out)
	return out
}

// printImportReport writes a machine-readable summary. It contains counts only:
// no names, URLs, notes or values, so an agent can log it safely.
func printImportReport(cmd *cobra.Command, source string, stats csvStats, planned int, dryRun bool, conflicts int, asJSON bool) {
	if !asJSON {
		return
	}
	slug := strings.ToLower(strings.ReplaceAll(source, " ", "-"))
	payload := struct {
		V        int    `json:"v"`
		Source   string `json:"source"`
		DryRun   bool   `json:"dry_run"`
		Rows     int    `json:"rows"`
		Imported int    `json:"imported"`
		Skipped  struct {
			Archived          int `json:"archived"`
			NoPassword        int `json:"no_password"`
			VerificationCodes int `json:"verification_codes"`
		} `json:"skipped"`
		OTP struct {
			Stored    int `json:"stored"`
			NotStored int `json:"not_stored"`
		} `json:"otp"`
		Renamed   int `json:"renamed"`
		Conflicts int `json:"conflicts"`
	}{V: 1, Source: slug, DryRun: dryRun, Rows: stats.rows, Imported: planned, Renamed: stats.renamed, Conflicts: conflicts}
	payload.Skipped.Archived = stats.archived
	payload.Skipped.NoPassword = stats.noPassword
	payload.Skipped.VerificationCodes = stats.otp
	payload.OTP.Stored = stats.otpStored
	payload.OTP.NotStored = stats.otp
	enc := json.NewEncoder(cmd.OutOrStdout())
	enc.SetIndent("", "  ")
	_ = enc.Encode(payload)
}

func reportCSVSkips(cmd *cobra.Command, stats csvStats, keepOTP bool) {
	if stats.noPassword > 0 {
		fmt.Fprintf(cmd.ErrOrStderr(), "kc: skipped %d row(s) without a password\n", stats.noPassword)
	}
	if stats.otp > 0 && !keepOTP {
		fmt.Fprintf(cmd.ErrOrStderr(),
			"kc: %d verification code(s) were not imported; re-run with --keep-otp to store them as kind=otp NAME.otp entries\n",
			stats.otp)
	}
}

func summarise(names []string, limit int) string {
	if len(names) <= limit {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s, … (+%d)", strings.Join(names[:limit], ", "), len(names)-limit)
}

// overwriteCandidates returns the sorted canonical names in secrets that
// already exist in the store.
func overwriteCandidates(secrets map[string][]byte, existing map[string]bool, canon func(string) string) []string {
	var out []string
	for name := range secrets {
		c := canon(name)
		if existing[strings.ToLower(c)] {
			out = append(out, c)
		}
	}
	sort.Strings(out)
	return out
}
