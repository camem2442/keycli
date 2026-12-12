package deliverycmd

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/camem2442/keycli/internal/githubissuer"
)

var fixtureIssuedScope = githubissuer.Scope{
	AccountID: 7001, RepositoryID: 6001, Repository: "example-owner/private-project",
	Private: true, Contents: "read", Metadata: "read",
}

func TestIssuedReadReceiptBindsIndependentObservations(t *testing.T) {
	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	target := issuedReadTarget{AppID: 11, InstallationID: 22, IssuerUID: 1004, Socket: "/tmp/fixture.sock",
		BootSHA256: strings.Repeat("a", 64), ExpectedSHA: strings.Repeat("b", 40), CallerUID: 1201, Scope: fixtureIssuedScope}
	lease := githubissuer.Lease{ID: strings.Repeat("c", 32), AppID: 11, InstallationID: 22,
		Token: "fixture-credential-not-for-output", Expires: now.Add(time.Hour),
		Scope: fixtureIssuedScope}

	for _, tc := range []struct {
		name                 string
		change               func(*githubissuer.Lease)
		apiSHA, gitSHA       string
		apiErr               error
		gitExpected, success bool
	}{
		{name: "exact same lease", apiSHA: target.ExpectedSHA, gitSHA: target.ExpectedSHA, gitExpected: true, success: true},
		{name: "API mismatch skips Git", apiSHA: strings.Repeat("d", 40)},
		{name: "API denied skips Git", apiErr: githubissuer.ErrRejected},
		{name: "installation mismatch skips Git", change: func(l *githubissuer.Lease) { l.InstallationID++ }},
		{name: "missing eligibility skips Git", change: func(l *githubissuer.Lease) { l.Scope.Private = false }},
		{name: "Git SHA mismatch", apiSHA: target.ExpectedSHA, gitSHA: strings.Repeat("e", 40), gitExpected: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fixture := lease
			if tc.change != nil {
				tc.change(&fixture)
			}
			var gitCalled bool
			r, err := observeIssuedRead(context.Background(), target, fixture, func() time.Time { return now },
				func(_ context.Context, observed githubissuer.Lease) (string, error) {
					if observed != fixture {
						t.Fatal("API got a different lease")
					}
					return tc.apiSHA, tc.apiErr
				}, func(_ context.Context, id string) (string, error) {
					gitCalled = true
					if id != fixture.ID {
						return "", errors.New("Git got a different lease")
					}
					return tc.gitSHA, nil
				})
			if (err == nil) != tc.success || gitCalled != tc.gitExpected {
				t.Fatalf("err=%v, Git called=%t", err, gitCalled)
			}
			if !tc.success {
				return
			}
			payload, err := json.Marshal(r)
			if err != nil || strings.Contains(string(payload), fixture.Token) {
				t.Fatal("invalid receipt encoding")
			}
			for _, bad := range []struct {
				body string
				now  time.Time
			}{
				{strings.Replace(string(payload), `,"write_authorized":false`, "", 1), now},
				{strings.Replace(string(payload), `"private":true`, `"private":true,"private":true`, 1), now},
				{string(payload), now.Add(-time.Second)},
				{string(payload), now.Add(freshnessWindow + time.Second)},
			} {
				if _, err := checkIssuedRead(strings.NewReader(bad.body), target, bad.now, receiptDigest(bad.body)); err == nil {
					t.Error("accepted incomplete, duplicate, future or stale receipt")
				}
			}
			if _, err := checkIssuedRead(strings.NewReader(string(payload)+"\n"), target, now, receiptDigest(string(payload)+"\n")); err != nil {
				t.Fatal(err)
			}
			altered := strings.Replace(string(payload), strings.Repeat("c", 32), strings.Repeat("f", 32), 1)
			if _, err := checkIssuedRead(strings.NewReader(altered), target, now, receiptDigest(string(payload))); err == nil {
				t.Fatal("accepted canonical substitute under the original digest")
			}
			r.ExpiresAt = now.Add(time.Minute)
			if r.valid(target, now) {
				t.Fatal("accepted near expiry")
			}
		})
	}
}

func receiptDigest(raw string) string {
	return fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
}

func TestReceiptRevalidationCannotAcceptAnotherLeaseOrScope(t *testing.T) {
	expiry := time.Now().UTC().Add(time.Hour)
	target := issuedReadTarget{AppID: 11, InstallationID: 22, Scope: fixtureIssuedScope}
	receipt := issuedReadReceipt{issuedReadTarget: target, LeaseID: strings.Repeat("a", 32), ExpiresAt: expiry}
	lease := githubissuer.Lease{AppID: target.AppID, InstallationID: target.InstallationID,
		Scope: target.Scope, ID: receipt.LeaseID, Expires: expiry}
	if !receipt.matchesLease(lease) {
		t.Fatal("exact lease rejected")
	}
	for _, change := range []func(*githubissuer.Lease){
		func(l *githubissuer.Lease) { l.ID = strings.Repeat("b", 32) },
		func(l *githubissuer.Lease) { l.Scope.RepositoryID++ },
		func(l *githubissuer.Lease) { l.AppID++ },
		func(l *githubissuer.Lease) { l.InstallationID++ },
		func(l *githubissuer.Lease) { l.Expires = l.Expires.Add(time.Minute) },
	} {
		candidate := lease
		change(&candidate)
		if receipt.matchesLease(candidate) {
			t.Fatal("revalidation accepted a different lease or scope")
		}
	}
}
