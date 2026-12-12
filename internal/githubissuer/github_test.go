package githubissuer

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

var testScope = Scope{AccountID: 7001, RepositoryID: 6001, Repository: "example-owner/private-project", Private: true, Contents: "read", Metadata: "read"}

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestGitHubScopeAndClock(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const appPath = "/app"
	const installationPath = "/app/installations/22"
	const membershipPath = "/repos/example-owner/private-project/installation"
	const mintPath = installationPath + "/access_tokens"
	const listingPath = "/installation/repositories"
	const approved = `{"id":6001,"full_name":"example-owner/private-project","private":true}`
	const extra = `{"id":9,"full_name":"example-owner/other","private":true}`
	const owner = `{"id":7001,"login":"example-owner"}`
	const permissions = `{"contents":"read","metadata":"read"}`
	const app = `{"id":11,"owner":` + owner + `,"permissions":` + permissions + `}`
	const installation = `{"id":22,"app_id":11,"account":` + owner + `,"repository_selection":"selected","suspended_at":null,"permissions":` + permissions + `}`
	const minted = `{"token":"fixture","expires_at":"2026-12-12T02:00:00Z","permissions":` + permissions + `,"repository_selection":"selected","repositories":[` + approved + `]}`

	now := time.Date(2026, 12, 12, 1, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name, path, replacement string
		clock                   time.Duration
		want                    error
		posts                   int
	}{
		{name: "approved", posts: 1},
		{name: "App owner mismatch", path: appPath, replacement: strings.Replace(app, owner, `{"id":9,"login":"other"}`, 1), want: ErrRejected},
		{name: "App write permissions", path: appPath, replacement: strings.Replace(app, "read", "write", 1), want: ErrRejected},
		{name: "installation write permissions", path: installationPath, replacement: strings.Replace(installation, "read", "write", 1), want: ErrRejected},
		{name: "installation account mismatch", path: installationPath, replacement: strings.Replace(installation, owner, `{"id":9,"login":"other"}`, 1), want: ErrRejected},
		{name: "installation all repositories", path: installationPath, replacement: strings.Replace(installation, "selected", "all", 1), want: ErrRejected},
		{name: "installation suspended", path: installationPath, replacement: strings.Replace(installation, "null", `"2026-12-12T00:00:00Z"`, 1), want: ErrRejected},
		{name: "installation missing suspension state", path: installationPath, replacement: strings.Replace(installation, `"suspended_at":null,`, "", 1), want: ErrRejected},
		{name: "different repository installation", path: membershipPath, replacement: `{"id":23,"app_id":11}`, want: ErrRejected},
		{name: "clock drift", clock: 2 * time.Minute, want: ErrClock},
		{name: "minted write", path: mintPath, replacement: strings.Replace(minted, "read", "write", 1), want: ErrHold, posts: 1},
		{name: "minted expired", path: mintPath, replacement: strings.Replace(minted, "02:00:00", "00:59:59", 1), want: ErrHold, posts: 1},
		{name: "minted overly long", path: mintPath, replacement: strings.Replace(minted, "02:00:00", "02:01:01", 1), want: ErrHold, posts: 1},
		{name: "minted extra repository", path: mintPath, replacement: strings.Replace(minted, approved, approved+","+extra, 1), want: ErrHold, posts: 1},
		{name: "minted all repositories", path: mintPath, replacement: strings.Replace(minted, "selected", "all", 1), want: ErrHold, posts: 1},
		{name: "minted missing scope", path: mintPath, replacement: strings.Replace(minted, `,"repositories":[`+approved+`]`, "", 1), want: ErrHold, posts: 1},
		{name: "verified extra repository", path: listingPath, replacement: `{"total_count":2,"repositories":[` + approved + "," + extra + `]}`, want: ErrHold, posts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := newGitHubProvider(11, 22, key, testScope)
			g.now = func() time.Time { return now }
			var posted int
			g.http.Transport = fixtureTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.Scheme != "https" || r.URL.Host != "api.github.com" {
					t.Error("unexpected endpoint")
					return nil, ErrUnavailable
				}
				status := 200
				var payload string
				switch r.URL.Path {
				case appPath:
					payload = app
				case installationPath:
					payload = installation
				case membershipPath:
					payload = `{"id":22,"app_id":11}`
				case mintPath:
					posted++
					var request struct {
						IDs         []int64           `json:"repository_ids"`
						Permissions map[string]string `json:"permissions"`
					}
					if err := json.NewDecoder(r.Body).Decode(&request); r.Method != "POST" || err != nil || len(request.IDs) != 1 || request.IDs[0] != testScope.RepositoryID || !readPermissions(request.Permissions) {
						t.Error("unscoped mint request")
						return nil, ErrUnavailable
					}
					status, payload = 201, minted
				case listingPath:
					if r.Header.Get("Authorization") != "Bearer fixture" || r.URL.RawQuery != "per_page=2" {
						t.Error("wrong lease verifier request")
						return nil, ErrUnavailable
					}
					payload = `{"total_count":1,"repositories":[` + approved + `]}`
				default:
					t.Error("unexpected provider path")
					return nil, ErrUnavailable
				}
				if r.URL.Path != listingPath && !validFixtureJWT(key, r) {
					t.Error("invalid App JWT")
					return nil, ErrUnavailable
				}
				if r.URL.Path == tc.path {
					payload = tc.replacement
				}
				header := make(http.Header)
				header.Set("Date", now.Add(tc.clock).Format(http.TimeFormat))
				return &http.Response{StatusCode: status, Header: header, Body: io.NopCloser(strings.NewReader(payload))}, nil
			})
			journal := &memoryJournal{}
			b := &Broker{api: g, journal: journal, now: g.now}
			out, err := b.acquire(context.Background())
			if !errors.Is(err, tc.want) || posted != tc.posts ||
				(err == nil && out.Token != "fixture") || (err != nil && out.Token != "") ||
				(errors.Is(tc.want, ErrHold) && !journal.pending) {
				t.Fatalf("outcome err=%v posts=%d pending=%t", err, posted, journal.pending)
			}
		})
	}
}

func validFixtureJWT(key *rsa.PrivateKey, req *http.Request) bool {
	parts := strings.Split(strings.TrimPrefix(req.Header.Get("Authorization"), "Bearer "), ".")
	if len(parts) != 3 {
		return false
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	sig, err := base64.RawURLEncoding.DecodeString(parts[2])
	return err == nil && rsa.VerifyPKCS1v15(&key.PublicKey, crypto.SHA256, digest[:], sig) == nil
}
