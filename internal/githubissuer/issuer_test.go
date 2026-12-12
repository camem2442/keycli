package githubissuer

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type memoryJournal struct{ pending bool }

func (j *memoryJournal) check() error {
	if j.pending {
		return ErrHold
	}
	return nil
}
func (j *memoryJournal) begin() error {
	if j.pending {
		return ErrHold
	}
	j.pending = true
	return nil
}
func (j *memoryJournal) complete() error {
	j.pending = false
	return nil
}

type fixtureAPI struct {
	now                            func() time.Time
	started                        chan struct{}
	release                        chan struct{}
	prepareErr, mintErr, verifyErr error
	minted, verified               int
}

func (f *fixtureAPI) prepare(context.Context) (string, error) { return "fixture-jwt", f.prepareErr }
func (f *fixtureAPI) mint(ctx context.Context, _ string) (Lease, error) {
	f.minted++
	if f.started != nil {
		close(f.started)
		select {
		case <-f.release:
		case <-ctx.Done():
			return Lease{}, ctx.Err()
		}
	}
	return Lease{Token: "fixture", Expires: f.now().Add(time.Hour)}, f.mintErr
}
func (f *fixtureAPI) verify(_ context.Context, _ Lease) error {
	f.verified++
	return f.verifyErr
}

func TestLeaseLifecycle(t *testing.T) {
	now := time.Now()
	api := &fixtureAPI{now: func() time.Time { return now }}
	journal := &memoryJournal{}
	b := &Broker{api: api, journal: journal, now: api.now}
	ctx := context.Background()
	first, err := b.acquire(ctx)
	if err != nil || api.minted != 1 || journal.pending {
		t.Fatal("initial issuance did not settle")
	}
	again, err := b.acquire(ctx)
	if err != nil || first != again || api.minted != 1 || api.verified != 2 {
		t.Fatal("existing lease was not verified and reused")
	}
	now = first.Expires.Add(-4 * time.Minute)
	second, err := b.acquire(ctx)
	if err != nil || api.minted != 2 || !second.Expires.After(first.Expires) {
		t.Fatal("near-expiry lease did not renew")
	}
	now = second.Expires.Add(time.Second)
	third, err := b.acquire(ctx)
	if err != nil || api.minted != 3 || !third.Expires.After(second.Expires) {
		t.Fatal("expired lease did not renew")
	}
	api.verifyErr = ErrRejected
	if _, err := b.acquire(ctx); !errors.Is(err, ErrRejected) || !journal.pending {
		t.Fatal("revoked or scope-mismatched lease should latch")
	}
	reopened := &Broker{api: api, journal: journal, now: api.now}
	if _, err := reopened.acquire(ctx); !errors.Is(err, ErrHold) || api.minted != 3 {
		t.Fatal("revocation allowed another issuance after restart")
	}
}

func TestIssuanceIndeterminateNeverRetries(t *testing.T) {
	api := &fixtureAPI{now: time.Now, mintErr: ErrUnavailable}
	j := &memoryJournal{}
	original := &Broker{api: api, journal: j, now: api.now}
	if _, err := original.acquire(context.Background()); !errors.Is(err, ErrHold) || !j.pending {
		t.Fatal("uncertain mint did not latch")
	}
	api.mintErr = nil
	reopened := &Broker{api: api, journal: j, now: api.now}
	if _, err := reopened.acquire(context.Background()); !errors.Is(err, ErrHold) || api.minted != 1 {
		t.Fatal("uncertain mint was repeated")
	}
}

func TestConcurrentLeaseRequestsShareMint(t *testing.T) {
	api := &fixtureAPI{now: time.Now, started: make(chan struct{}), release: make(chan struct{})}
	b := &Broker{api: api, journal: &memoryJournal{}, now: api.now}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := b.acquire(ctx); done <- err }()
	<-api.started
	cancel()
	if err := <-done; !errors.Is(err, ErrUnavailable) {
		t.Fatalf("canceled request: %v", err)
	}
	var callers sync.WaitGroup
	for i := 0; i < 12; i++ {
		callers.Add(1)
		go func() {
			defer callers.Done()
			if l, err := b.acquire(context.Background()); err != nil || l.Token != "fixture" {
				t.Errorf("concurrent lease unavailable: %v", err)
			}
		}()
	}
	close(api.release)
	callers.Wait()
	if api.minted != 1 {
		t.Fatalf("mint requests = %d", api.minted)
	}
}

func TestBoundRevalidationCannotMintReplacement(t *testing.T) {
	now := time.Now()
	api := &fixtureAPI{now: func() time.Time { return now }}
	b := &Broker{api: api, journal: &memoryJournal{}, now: api.now}
	ctx := context.Background()

	first, err := b.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	now = first.Expires.Add(-2 * time.Minute)
	if reused, err := b.acquireMatching(ctx, first.ID); err != nil || reused != first {
		t.Fatal("bound probe should reuse within its shorter validity margin")
	}
	now = first.Expires
	if _, err := b.acquireMatching(ctx, first.ID); !errors.Is(err, ErrRejected) || api.minted != 1 {
		t.Fatal("bound probe minted after expiry")
	}
	second, err := b.acquire(ctx)
	if err != nil || second.ID == first.ID || api.minted != 2 {
		t.Fatal("ordinary acquire did not refresh")
	}
	if _, err := b.acquireMatching(ctx, first.ID); !errors.Is(err, ErrRejected) || api.minted != 2 {
		t.Fatal("a replaced lease was accepted or a new one was minted")
	}
}

func TestCachedLeaseHoldsAfterSignerRejection(t *testing.T) {
	api := &fixtureAPI{now: time.Now}
	journal := &memoryJournal{}
	b := &Broker{api: api, journal: journal, now: api.now}
	ctx := context.Background()
	first, err := b.acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}

	api.prepareErr = ErrUnavailable
	if _, err := b.acquireMatching(ctx, first.ID); !errors.Is(err, ErrUnavailable) || journal.pending {
		t.Fatal("transport failure must block without persisting provider rejection")
	}
	api.prepareErr = nil
	if same, err := b.acquireMatching(ctx, first.ID); err != nil || same != first || api.minted != 1 {
		t.Fatal("restored signer connection must verify the same token")
	}

	api.prepareErr = ErrRejected
	if _, err := b.acquireMatching(ctx, first.ID); !errors.Is(err, ErrRejected) || !journal.pending {
		t.Fatal("signer rejection must hold a still-valid cached token")
	}
	reopened := &Broker{api: api, journal: journal, now: api.now}
	api.prepareErr = nil
	if _, err := reopened.acquire(ctx); !errors.Is(err, ErrHold) || api.minted != 1 {
		t.Fatal("restart unexpectedly cleared the signing-key rejection")
	}
}

type hookedIssuerAPI struct {
	issuerAPI
	prepared func()
	verified func()
}

func (a hookedIssuerAPI) prepare(ctx context.Context) (string, error) {
	jwt, err := a.issuerAPI.prepare(ctx)
	if a.prepared != nil {
		a.prepared()
	}
	return jwt, err
}

func (a hookedIssuerAPI) verify(ctx context.Context, lease Lease) error {
	err := a.issuerAPI.verify(ctx, lease)
	if a.verified != nil {
		a.verified()
	}
	return err
}

func TestRegistrationWithdrawalDuringProviderRequests(t *testing.T) {
	for _, tc := range []struct {
		name       string
		beforeMint bool
		wantErr    error
		wantPosts  int
	}{
		{"during prepare", true, ErrRejected, 0},
		{"after POST before delivery", false, ErrHold, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			active := true
			base := &fixtureAPI{now: time.Now}
			api := hookedIssuerAPI{issuerAPI: base}
			withdraw := func() { active = false }
			if tc.beforeMint {
				api.prepared = withdraw
			} else {
				api.verified = withdraw
			}
			journal := &memoryJournal{}
			b := &Broker{api: api, journal: journal, now: base.now, active: func() bool { return active }}
			lease, err := b.acquire(context.Background())
			if !errors.Is(err, tc.wantErr) || lease.Token != "" || base.minted != tc.wantPosts ||
				journal.pending == tc.beforeMint {
				t.Fatalf("withdrawal err=%v, posted=%d, pending=%t", err, base.minted, journal.pending)
			}
		})
	}
}
