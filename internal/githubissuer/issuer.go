// Package githubissuer leases the one approved private-repository read token.
package githubissuer

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	MainRef       = "refs/heads/main"
	refreshBefore = 5 * time.Minute
)

var repositoryName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9_.-]{1,100}$`)

// ValidRepository accepts a canonical owner/name, never a URL or ref.
func ValidRepository(name string) bool {
	_, repo, _ := strings.Cut(name, "/")
	return repositoryName.MatchString(name) && repo != "." && repo != ".." &&
		!strings.HasSuffix(strings.ToLower(repo), ".git")
}

var (
	ErrHold        = errors.New("issuer requires reconciliation")
	ErrUnavailable = errors.New("issuer unavailable")
	ErrRejected    = errors.New("issuer credential or scope rejected")
	ErrClock       = errors.New("issuer clock unverified")
)

type Lease struct {
	Token          string    `json:"token"`
	Expires        time.Time `json:"expires_at"`
	ID             string    `json:"lease_id"`
	AppID          int64     `json:"app_id"`
	InstallationID int64     `json:"installation_id"`
	Scope          Scope     `json:"verified_scope"`
}

// Scope records the successful installation, mint and repository checks.
type Scope struct {
	AccountID    int64  `json:"account_id"`
	RepositoryID int64  `json:"repository_id"`
	Repository   string `json:"repository"`
	Private      bool   `json:"private"`
	Contents     string `json:"contents"`
	Metadata     string `json:"metadata"`
}

func (s Scope) Valid() bool {
	return s.AccountID > 0 && s.RepositoryID > 0 && ValidRepository(s.Repository) &&
		s.Private && s.Contents == "read" && s.Metadata == "read"
}

func (s Scope) owner() string {
	owner, _, _ := strings.Cut(s.Repository, "/")
	return owner
}

type issuerAPI interface {
	prepare(context.Context) (string, error)
	mint(context.Context, string) (Lease, error)
	verify(context.Context, Lease) error
}

// journal is owner-owned. A pending issuance survives supervisor restart.
type journal interface {
	check() error
	begin() error
	complete() error
}

type flight struct {
	expected string
	done     chan struct{}
	lease    Lease
	err      error
}

type Broker struct {
	api     issuerAPI
	journal journal
	now     func() time.Time
	active  func() bool
	mu      sync.Mutex
	pending *flight
	cached  Lease
	held    bool
}

func (b *Broker) acquire(ctx context.Context) (Lease, error) {
	return b.acquireMatching(ctx, "")
}

func (b *Broker) acquireMatching(ctx context.Context, expected string) (Lease, error) {
	for ctx.Err() == nil {
		b.mu.Lock()
		f := b.pending
		if f == nil {
			f = &flight{expected: expected, done: make(chan struct{})}
			b.pending = f
			// A departing client cannot cancel an issuance after it starts.
			go b.run(f)
		}
		b.mu.Unlock()
		select {
		case <-ctx.Done():
			return Lease{}, ErrUnavailable
		case <-f.done:
			if f.expected == expected {
				return f.lease, f.err
			}
		}
	}
	return Lease{}, ErrUnavailable
}

func (b *Broker) run(f *flight) {
	ctx, cancel := context.WithTimeout(context.Background(), 28*time.Second)
	defer cancel()
	f.lease, f.err = b.acquireOne(ctx, f.expected)
	b.mu.Lock()
	close(f.done)
	b.pending = nil
	b.mu.Unlock()
}

// drain must run after the listener stopped and its clients drained.
func (b *Broker) drain() {
	b.mu.Lock()
	f := b.pending
	b.mu.Unlock()
	if f != nil {
		<-f.done
	}
}

func (b *Broker) registrationAvailable() bool {
	return b.active == nil || b.active()
}

func (b *Broker) acquireOne(ctx context.Context, expected string) (Lease, error) {
	if b.held || b.journal.check() != nil {
		return Lease{}, ErrHold
	}
	if !b.registrationAvailable() {
		return Lease{}, ErrRejected
	}
	if expected != "" && (b.cached.ID != expected || !b.cached.Expires.After(b.now().Add(time.Minute))) {
		return Lease{}, ErrRejected
	}
	// An issued token can outlive its signing key. Revalidate the App
	// credential and installation before returning even a cached token.
	jwt, err := b.api.prepare(ctx)
	if err != nil {
		if errors.Is(err, ErrRejected) {
			b.hold()
		}
		return Lease{}, err
	}
	if b.cached.Expires.After(b.now()) {
		// Check even near expiry. A rejected lease must not cause a replacement.
		if err := b.api.verify(ctx, b.cached); err != nil {
			if errors.Is(err, ErrRejected) {
				b.hold()
			}
			return Lease{}, err
		}
		if !b.registrationAvailable() {
			return Lease{}, ErrRejected
		}
		if expected != "" {
			if !b.cached.Expires.After(b.now().Add(time.Minute)) {
				return Lease{}, ErrRejected
			}
			return b.cached, nil
		}
		if b.cached.Expires.After(b.now().Add(refreshBefore)) {
			return b.cached, nil
		}
	}
	if expected != "" || !b.registrationAvailable() {
		return Lease{}, ErrRejected
	}
	if b.journal.begin() != nil {
		return Lease{}, ErrHold
	}
	if !b.registrationAvailable() {
		return Lease{}, ErrHold
	}
	lease, err := b.api.mint(ctx, jwt)
	if err != nil {
		return Lease{}, ErrHold
	}
	if err = b.api.verify(ctx, lease); err != nil {
		return Lease{}, ErrHold
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return Lease{}, ErrHold
	}
	lease.ID = hex.EncodeToString(nonce[:])
	if !b.registrationAvailable() {
		return Lease{}, ErrHold
	}
	if b.journal.complete() != nil {
		b.hold()
		return Lease{}, ErrHold
	}
	b.cached = lease
	return lease, nil
}

func (b *Broker) hold() {
	b.held = true
	_ = b.journal.begin()
	b.cached = Lease{}
}

type PreflightResult struct {
	Status         string `json:"status"`
	AppID          int64  `json:"app_id"`
	InstallationID int64  `json:"installation_id"`
	CallerUID      uint32 `json:"caller_uid"`
	IssuerUID      uint32 `json:"issuer_uid"`
	BootSHA256     string `json:"boot_sha256"`
	Scope
	Socket              string `json:"issuer_socket"`
	AuthorizesExecution bool   `json:"authorizes_execution"`
}

func validLeaseID(id string) bool {
	_, err := hex.DecodeString(id)
	return err == nil && len(id) == 32
}
