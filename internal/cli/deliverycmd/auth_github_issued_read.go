package deliverycmd

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/githubissuer"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

const issuedReadSchema = "keycli.github-issued-read.v1"
const freshnessWindow = 90 * time.Second

type issuedReadTarget struct {
	AppID          int64  `json:"app_id"`
	InstallationID int64  `json:"installation_id"`
	IssuerUID      uint32 `json:"issuer_uid"`
	Socket         string `json:"issuer_socket"`
	BootSHA256     string `json:"boot_sha256"`
	ExpectedSHA    string `json:"expected_sha"`
	CallerUID      uint32 `json:"caller_uid"`
	githubissuer.Scope
}

type issuedReadReceipt struct {
	Schema string `json:"schema"`
	Status string `json:"status"`
	issuedReadTarget
	Ref             string    `json:"ref"`
	LeaseID         string    `json:"lease_id"`
	ExpiresAt       time.Time `json:"expires_at"`
	APIObservedAt   time.Time `json:"api_observed_at"`
	GitObservedAt   time.Time `json:"git_observed_at"`
	APISHA          string    `json:"api_sha"`
	GitSHA          string    `json:"git_sha"`
	WriteAuthorized bool      `json:"write_authorized"`
}

func exactHex(value string, size int) bool {
	decoded, err := hex.DecodeString(value)
	return err == nil && len(decoded) == size && hex.EncodeToString(decoded) == value
}

func (t issuedReadTarget) valid() bool {
	return t.AppID > 0 && t.InstallationID > 0 && t.IssuerUID != 0 &&
		t.CallerUID != 0 && t.IssuerUID != t.CallerUID && t.Scope.Valid() && filepath.IsAbs(t.Socket) &&
		filepath.Clean(t.Socket) == t.Socket && exactHex(t.BootSHA256, 32) && exactHex(t.ExpectedSHA, 20)
}

func newGitHubIssuedReadCmd() *cobra.Command {
	var verify, checkBinding, revalidate bool
	var bindingPath string
	var expectedReceiptDigest string
	cmd := &cobra.Command{
		Use:   "github-issued-read",
		Short: "Read the configured repository main through API and Git with the same issuer lease",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			binding, digest, err := loadGitHubBinding(bindingPath)
			if err != nil {
				return err
			}
			target := binding.issuedReadTarget
			if checkBinding {
				if verify || revalidate || expectedReceiptDigest != "" {
					return fmt.Errorf("%w: check-binding accepts no receipt options", kcerrors.ErrUsage)
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(struct {
					Status              string `json:"status"`
					BindingSHA256       string `json:"binding_sha256"`
					AuthorizesExecution bool   `json:"authorizes_execution"`
				}{"binding_format_verified", digest, false})
			}
			if revalidate && !verify {
				return fmt.Errorf("%w: revalidate-lease requires verify-receipt", kcerrors.ErrUsage)
			}
			if verify != (expectedReceiptDigest != "") || (verify && !exactHex(expectedReceiptDigest, sha256.Size)) {
				return fmt.Errorf("%w: receipt verification requires an independently obtained SHA-256", kcerrors.ErrUsage)
			}
			currentBoot, err := githubissuer.BootDigest()
			if err != nil || currentBoot != target.BootSHA256 || uint32(os.Geteuid()) != target.CallerUID {
				return fmt.Errorf("%w: caller or boot mismatch", kcerrors.ErrDenied)
			}
			if verify {
				receipt, err := checkIssuedRead(cmd.InOrStdin(), target, time.Now(), expectedReceiptDigest)
				if err != nil {
					return err
				}
				if revalidate {
					lease, err := githubissuer.ReacquireFor(cmd.Context(), target.Socket, target.IssuerUID,
						target.AppID, target.InstallationID, target.Scope, receipt.LeaseID)
					if err != nil {
						return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, issuerFailure(err))
					}
					if !receipt.matchesLease(lease) || !receipt.valid(target, time.Now()) {
						return fmt.Errorf("%w: issued read lease or receipt is no longer valid", kcerrors.ErrDenied)
					}
				}
				return json.NewEncoder(cmd.OutOrStdout()).Encode(receipt)
			}
			lease, err := githubissuer.AcquireFor(cmd.Context(), target.Socket, target.IssuerUID, target.AppID, target.InstallationID, target.Scope)
			if err != nil {
				return fmt.Errorf("%w: %s", kcerrors.ErrBlocked, issuerFailure(err))
			}
			receipt, err := observeIssuedRead(cmd.Context(), target, lease, time.Now,
				githubissuer.ReadMain, func(ctx context.Context, leaseID string) (string, error) {
					return readIssuedGit(ctx, target, leaseID)
				})
			if err != nil {
				return err
			}
			return json.NewEncoder(cmd.OutOrStdout()).Encode(receipt)
		},
	}
	cmd.Flags().StringVar(&bindingPath, "binding", "", "Trusted GitHub issuer binding JSON (required)")
	cmd.Flags().BoolVar(&checkBinding, "check-binding", false, "Validate a binding offline without checking the current host or requesting a lease")
	cmd.Flags().BoolVar(&verify, "verify-receipt", false, "Check an existing observation on stdin")
	cmd.Flags().BoolVar(&revalidate, "revalidate-lease", false, "Revalidate the same lease with the issuer when checking a receipt; never request a replacement")
	cmd.Flags().StringVar(&expectedReceiptDigest, "receipt-sha256", "", "Expected SHA-256 of the original stdout from the trusted execution result")
	return cmd
}

func observeIssuedRead(ctx context.Context, target issuedReadTarget, lease githubissuer.Lease,
	now func() time.Time, readAPI func(context.Context, githubissuer.Lease) (string, error),
	readGit func(context.Context, string) (string, error)) (issuedReadReceipt, error) {
	if lease.AppID != target.AppID || lease.InstallationID != target.InstallationID ||
		!exactHex(lease.ID, 16) || lease.Scope != target.Scope {
		return issuedReadReceipt{}, fmt.Errorf("%w: issuer app, installation, lease or scope mismatch", kcerrors.ErrDenied)
	}
	apiSHA, err := readAPI(ctx, lease)
	if err != nil {
		return issuedReadReceipt{}, fmt.Errorf("%w: %s", kcerrors.ErrBlocked, issuerFailure(err))
	}
	apiObservedAt := now().UTC()
	if apiSHA != target.ExpectedSHA {
		return issuedReadReceipt{}, fmt.Errorf("%w: API main SHA mismatch", kcerrors.ErrDenied)
	}
	gitSHA, err := readGit(ctx, lease.ID)
	if err != nil {
		return issuedReadReceipt{}, err
	}
	if gitSHA != apiSHA {
		return issuedReadReceipt{}, fmt.Errorf("%w: Git main SHA mismatch", kcerrors.ErrDenied)
	}
	receipt := issuedReadReceipt{Schema: issuedReadSchema, Status: "read_verified", issuedReadTarget: target,
		Ref: githubissuer.MainRef, LeaseID: lease.ID, ExpiresAt: lease.Expires,
		APIObservedAt: apiObservedAt, GitObservedAt: now().UTC(), APISHA: apiSHA, GitSHA: gitSHA}
	if !receipt.valid(target, now()) {
		return issuedReadReceipt{}, kcerrors.ErrBlocked
	}
	return receipt, nil
}

func readIssuedGit(ctx context.Context, target issuedReadTarget, leaseID string) (string, error) {
	tmp, err := os.MkdirTemp("", "kc-bound-git-")
	if err != nil {
		return "", kcerrors.ErrBlocked
	}
	defer os.RemoveAll(tmp)
	home, err := os.UserHomeDir()
	if err != nil {
		return "", kcerrors.ErrBlocked
	}
	configPath, err := filepath.Abs(config.ConfigPath(home))
	if err != nil {
		return "", kcerrors.ErrBlocked
	}
	exe, err := os.Executable()
	if err != nil {
		return "", kcerrors.ErrBlocked
	}

	proof := filepath.Join(tmp, "lease-match")
	run := issuerGitBoundProbe(exe, target.Socket, target.IssuerUID, tmp, configPath, leaseID, proof)
	status, gitSHA := checkGitHubGit(ctx, run, target.Repository, githubissuer.MainRef, target.ExpectedSHA)
	if status != "head_readable" {
		return "", fmt.Errorf("%w: Git main status %s", kcerrors.ErrBlocked, status)
	}
	matched, err := os.ReadFile(proof)
	if err != nil || string(matched) != leaseID {
		return "", fmt.Errorf("%w: Git did not attest the matching helper lease", kcerrors.ErrBlocked)
	}
	return gitSHA, nil
}

func (r issuedReadReceipt) matchesLease(lease githubissuer.Lease) bool {
	return r.LeaseID == lease.ID && r.AppID == lease.AppID && r.InstallationID == lease.InstallationID &&
		r.Scope == lease.Scope && r.ExpiresAt.Equal(lease.Expires)
}

func (r issuedReadReceipt) valid(t issuedReadTarget, now time.Time) bool {
	return t.valid() && r.Schema == issuedReadSchema && r.Status == "read_verified" && r.issuedReadTarget == t &&
		r.Ref == githubissuer.MainRef && exactHex(r.LeaseID, 16) && !r.WriteAuthorized &&
		r.APISHA == t.ExpectedSHA && r.GitSHA == t.ExpectedSHA &&
		!r.APIObservedAt.IsZero() && !r.GitObservedAt.Before(r.APIObservedAt) &&
		!r.GitObservedAt.After(now) && now.Sub(r.APIObservedAt) <= freshnessWindow &&
		r.ExpiresAt.After(now.Add(time.Minute)) && r.ExpiresAt.Before(r.APIObservedAt.Add(62*time.Minute))
}

func checkIssuedRead(in io.Reader, t issuedReadTarget, now time.Time, expectedDigest string) (issuedReadReceipt, error) {
	var receipt issuedReadReceipt
	raw, err := io.ReadAll(io.LimitReader(in, 8193))
	if err != nil || len(raw) > 8192 {
		return receipt, kcerrors.ErrDenied
	}
	digest := sha256.Sum256(raw)
	if hex.EncodeToString(digest[:]) != expectedDigest {
		return receipt, fmt.Errorf("%w: issued read receipt digest mismatch", kcerrors.ErrDenied)
	}
	// Require the native canonical encoding. This also rejects unknown,
	// duplicate and omitted keys even when they decode to a zero value.
	if err := json.Unmarshal(raw, &receipt); err != nil {
		return receipt, kcerrors.ErrDenied
	}
	canonical, err := json.Marshal(receipt)
	if err != nil || (string(raw) != string(canonical) && string(raw) != string(canonical)+"\n") ||
		!receipt.valid(t, now) {
		return receipt, errors.Join(kcerrors.ErrDenied, errors.New("invalid or stale issued read receipt"))
	}
	return receipt, nil
}
