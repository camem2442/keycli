package servecmd

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/broker"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/spf13/cobra"
)

const clientTimeout = 15 * time.Second

// NewDeriveCmd builds `kc derive`: the thin client for `kc serve`.
func NewDeriveCmd(a *app.App) *cobra.Command {
	var purpose string
	var endpoint string
	var tokenFile string
	var asJSON bool
	cmd := &cobra.Command{
		Use:   "derive",
		Short: "Ask a running kc serve broker for a derived value",
		Long: `Requests one owner-approved derivation purpose from a broker started with
kc serve. The broker returns only the derived hex value; the secret never
travels.

The broker URL is never inferred: pass --url explicitly (or KC_SERVE_URL). The
bearer token is read from --token-file (default ~/.kc/serve.token) and must not
be readable by other users.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if purpose == "" {
				return fmt.Errorf("%w: --purpose is required", kcerrors.ErrUsage)
			}
			url := endpoint
			if url == "" {
				url = os.Getenv("KC_SERVE_URL")
			}
			if url == "" {
				return fmt.Errorf("%w: --url (or KC_SERVE_URL) is required", kcerrors.ErrUsage)
			}
			token, err := readToken(tokenFile, a.Home)
			if err != nil {
				return err
			}
			hex, err := requestDerive(cmd.Context(), url, token, purpose)
			if err != nil {
				return err
			}
			if asJSON {
				return json.NewEncoder(os.Stdout).Encode(map[string]string{"purpose": strings.ToLower(purpose), "hex": hex})
			}
			fmt.Println(hex)
			return nil
		},
	}
	cmd.Flags().StringVar(&purpose, "purpose", "", "purpose name declared in the broker config (required)")
	cmd.Flags().StringVar(&endpoint, "url", "", "broker base URL, e.g. http://127.0.0.1:8787 (or KC_SERVE_URL)")
	cmd.Flags().StringVar(&tokenFile, "token-file", "", "bearer token file (default ~/.kc/serve.token)")
	cmd.Flags().BoolVar(&asJSON, "json", false, "print {\"purpose\":...,\"hex\":...} instead of the bare value")
	return cmd
}

// readToken refuses a token file any other user can read.
func readToken(path, home string) (string, error) {
	if path == "" {
		path = filepath.Join(home, ".kc", "serve.token")
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("%w: token file %s does not exist; start kc serve first", kcerrors.ErrBlocked, path)
		}
		return "", err
	}
	if info.Mode().Perm()&0o077 != 0 {
		return "", fmt.Errorf("%w: token file %s must be mode 0600", kcerrors.ErrDenied, path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", fmt.Errorf("%w: token file %s is empty", kcerrors.ErrBlocked, path)
	}
	return token, nil
}

func requestDerive(ctx context.Context, baseURL, token, purpose string) (string, error) {
	body, err := json.Marshal(map[string]string{"purpose": strings.ToLower(strings.TrimSpace(purpose))})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(baseURL, "/")+broker.PathDerive, bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	client := &http.Client{Timeout: clientTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", fmt.Errorf("%w: broker unreachable: %v", kcerrors.ErrBlocked, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", statusError(resp)
	}
	var out struct {
		Hex string `json:"hex"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, broker.MaxBodyBytes)).Decode(&out); err != nil {
		return "", err
	}
	if out.Hex == "" {
		return "", fmt.Errorf("%w: broker returned no value", kcerrors.ErrDenied)
	}
	return out.Hex, nil
}

// statusError maps broker refusals onto the CLI exit contract without echoing
// the response body.
func statusError(resp *http.Response) error {
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return fmt.Errorf("%w: broker rejected the token", kcerrors.ErrDenied)
	case http.StatusForbidden:
		return fmt.Errorf("%w: broker does not expose that purpose", kcerrors.ErrDenied)
	case http.StatusNotFound:
		return fmt.Errorf("%w: broker has no value for that purpose", kcerrors.ErrNotFound)
	case http.StatusConflict:
		return fmt.Errorf("%w: broker rejected the stored key material", kcerrors.ErrBlocked)
	default:
		return fmt.Errorf("%w: broker returned HTTP %d", kcerrors.ErrBlocked, resp.StatusCode)
	}
}
