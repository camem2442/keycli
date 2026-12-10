package servecmd

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"sort"
	"syscall"
	"time"

	"github.com/camem2442/keycli/internal/app"
	"github.com/camem2442/keycli/internal/broker"
	"github.com/camem2442/keycli/internal/derive"
	"github.com/camem2442/keycli/internal/kcerrors"
	"github.com/camem2442/keycli/internal/middleware/audit"
	"github.com/spf13/cobra"
)

const (
	// DefaultTTL keeps a stray terminal from leaving a reachable broker behind.
	DefaultTTL = 15 * time.Minute
	// MaxTTL is the hard upper bound regardless of flags.
	MaxTTL = time.Hour
	// MaxPurposes bounds how much one serve run can expose.
	MaxPurposes = 16
)

type serveOptions struct {
	Listen    string
	Purposes  []string
	TTL       time.Duration
	TokenFile string
	CertFile  string
	KeyFile   string
}

// NewServeCmd builds `kc serve`.
func NewServeCmd(a *app.App) *cobra.Command {
	opts := serveOptions{}
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve owner-approved derivation purposes on loopback",
		Long: `Serves the derivation purposes declared in ~/.config/kc/config.toml
([derive."name"] with key and material) so another host can obtain the derived
value without receiving the secret.

Every request needs the bearer token written to --token-file (0600). Requests
for a purpose that was not passed as --purpose are refused; unknown keys and
caller-chosen messages are impossible by design. The server stops at --ttl
(default 15m, max 1h) and the token file is removed on exit.

Loopback only by default. A non-loopback --listen is refused unless both
--tls-cert and --tls-key are set; terminate TLS in front of the broker rather
than exposing plaintext.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return runServe(cmd.Context(), a, opts)
		},
	}
	cmd.Flags().StringVar(&opts.Listen, "listen", "127.0.0.1:0", "listen address (loopback unless TLS is configured)")
	cmd.Flags().StringSliceVar(&opts.Purposes, "purpose", nil, "purpose name to expose (repeatable, required)")
	cmd.Flags().DurationVar(&opts.TTL, "ttl", DefaultTTL, "how long the broker stays up (max 1h)")
	cmd.Flags().StringVar(&opts.TokenFile, "token-file", "", "bearer token file (default ~/.kc/serve.token)")
	cmd.Flags().StringVar(&opts.CertFile, "tls-cert", "", "TLS certificate chain for a non-loopback listen")
	cmd.Flags().StringVar(&opts.KeyFile, "tls-key", "", "TLS private key for a non-loopback listen")
	return cmd
}

func runServe(ctx context.Context, a *app.App, opts serveOptions) error {
	if len(opts.Purposes) == 0 {
		return fmt.Errorf("%w: at least one --purpose is required", kcerrors.ErrUsage)
	}
	if len(opts.Purposes) > MaxPurposes {
		return fmt.Errorf("%w: at most %d purposes", kcerrors.ErrUsage, MaxPurposes)
	}
	if opts.TTL <= 0 || opts.TTL > MaxTTL {
		return fmt.Errorf("%w: --ttl must be between 1s and %s", kcerrors.ErrUsage, MaxTTL)
	}

	host, _, err := net.SplitHostPort(opts.Listen)
	if err != nil {
		return fmt.Errorf("%w: invalid --listen: %v", kcerrors.ErrUsage, err)
	}
	tlsConfigured := opts.CertFile != "" || opts.KeyFile != ""
	if !isLoopback(host) && !(opts.CertFile != "" && opts.KeyFile != "") {
		return fmt.Errorf("%w: refusing non-loopback --listen without --tls-cert and --tls-key", kcerrors.ErrUsage)
	}
	if (opts.CertFile == "") != (opts.KeyFile == "") {
		return fmt.Errorf("%w: --tls-cert and --tls-key must be set together", kcerrors.ErrUsage)
	}
	if tlsConfigured && !isLoopback(host) {
		// Keep the warning explicit: TLS in-process is allowed, but a proxy that
		// owns the certificate is the supported shape.
		fmt.Fprintln(os.Stderr, "kc: serving TLS directly; prefer a proxy that terminates TLS")
	}

	purposes := make(map[string]derive.Spec, len(opts.Purposes))
	for _, name := range opts.Purposes {
		spec, err := derive.Lookup(a.Config, name)
		if err != nil {
			return fmt.Errorf("%w: serve purpose %q: %v", kcerrors.ErrDenied, name, err)
		}
		purposes[spec.Purpose] = spec
	}

	token, err := newToken()
	if err != nil {
		return err
	}
	tokenPath := opts.TokenFile
	if tokenPath == "" {
		tokenPath = filepath.Join(a.Home, ".kc", "serve.token")
	}
	if err := writeTokenFile(tokenPath, token); err != nil {
		return err
	}
	defer func() { _ = os.Remove(tokenPath) }()

	ln, err := net.Listen("tcp", opts.Listen)
	if err != nil {
		return err
	}
	if tlsConfigured {
		cert, err := tls.LoadX509KeyPair(opts.CertFile, opts.KeyFile)
		if err != nil {
			_ = ln.Close()
			return err
		}
		ln = tls.NewListener(ln, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	}

	writer := audit.NewWriter(a.Home, a.Config, func(msg string) { fmt.Fprintln(os.Stderr, msg) })
	srv := &http.Server{
		Handler: (&broker.Server{
			Token:    token,
			Purposes: purposes,
			Getter:   a.Resolver,
			Audit:    writer,
		}).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	ctx, stop := signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, opts.TTL)
	defer cancel()

	fmt.Fprintf(os.Stderr, "kc: serving %s on %s (token file %s, ttl %s)\n",
		joinNames(purposes), ln.Addr().String(), tokenPath, opts.TTL)

	if err := broker.Serve(ctx, srv, ln); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func newToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// writeTokenFile creates the token file exclusively: a leftover file means a
// previous run's token is still usable, so silently overwriting it would extend
// that token's life.
func writeTokenFile(path, token string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("serve: token file %s: %w", path, err)
	}
	defer f.Close()
	if _, err := f.WriteString(token + "\n"); err != nil {
		return err
	}
	return f.Sync()
}

func joinNames(purposes map[string]derive.Spec) string {
	names := make([]string, 0, len(purposes))
	for name := range purposes {
		names = append(names, name)
	}
	sort.Strings(names)
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ","
		}
		out += n
	}
	return out
}
