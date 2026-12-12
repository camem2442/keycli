package githubissuer

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"time"
)

const githubAPI = "https://api.github.com"

type githubProvider struct {
	appID, installationID int64
	key                   *rsa.PrivateKey
	scope                 Scope
	http                  *http.Client
	now                   func() time.Time
}

func newGitHubProvider(appID, installationID int64, key *rsa.PrivateKey, scope Scope) *githubProvider {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	return &githubProvider{appID: appID, installationID: installationID, key: key, scope: scope, now: time.Now,
		http: &http.Client{Transport: transport, Timeout: 5 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

type githubAccount struct {
	ID    int64  `json:"id"`
	Login string `json:"login"`
}

func (a githubAccount) matches(scope Scope) bool {
	return a.ID == scope.AccountID && a.Login == scope.owner()
}

type githubRepository struct {
	ID      int64  `json:"id"`
	Name    string `json:"full_name"`
	Private bool   `json:"private"`
}

func (g *githubProvider) approvedRepositories(repos []githubRepository) bool {
	return len(repos) == 1 && repos[0] == (githubRepository{ID: g.scope.RepositoryID, Name: g.scope.Repository, Private: true})
}

func (g *githubProvider) prepare(ctx context.Context) (string, error) {
	token, err := g.appJWT()
	if err != nil {
		return "", ErrUnavailable
	}
	var app struct {
		ID          int64             `json:"id"`
		Owner       githubAccount     `json:"owner"`
		Permissions map[string]string `json:"permissions"`
	}
	if err := g.request(ctx, http.MethodGet, "/app", token, nil, http.StatusOK, &app); err != nil {
		return "", err
	}
	if app.ID != g.appID || !app.Owner.matches(g.scope) || !readPermissions(app.Permissions) {
		return "", ErrRejected
	}

	var installation struct {
		ID                  int64             `json:"id"`
		AppID               int64             `json:"app_id"`
		RepositorySelection string            `json:"repository_selection"`
		Account             githubAccount     `json:"account"`
		SuspendedAt         json.RawMessage   `json:"suspended_at"`
		Permissions         map[string]string `json:"permissions"`
	}
	if err := g.request(ctx, http.MethodGet, g.installationPath(), token, nil, http.StatusOK, &installation); err != nil {
		return "", err
	}
	if installation.ID != g.installationID || installation.AppID != g.appID ||
		!installation.Account.matches(g.scope) || installation.RepositorySelection != "selected" ||
		string(installation.SuspendedAt) != "null" || !readPermissions(installation.Permissions) {
		return "", ErrRejected
	}

	var membership struct {
		ID    int64 `json:"id"`
		AppID int64 `json:"app_id"`
	}
	if err := g.request(ctx, http.MethodGet, "/repos/"+g.scope.Repository+"/installation",
		token, nil, http.StatusOK, &membership); err != nil {
		return "", err
	}
	if membership.ID != g.installationID || membership.AppID != g.appID {
		return "", ErrRejected
	}
	return token, nil
}

func (g *githubProvider) mint(ctx context.Context, jwt string) (Lease, error) {
	body, err := json.Marshal(map[string]any{"repository_ids": []int64{g.scope.RepositoryID},
		"permissions": map[string]string{"contents": "read", "metadata": "read"}})
	if err != nil {
		return Lease{}, ErrUnavailable
	}
	var result struct {
		Lease
		Permissions         map[string]string  `json:"permissions"`
		RepositorySelection string             `json:"repository_selection"`
		Repositories        []githubRepository `json:"repositories"`
	}
	if err := g.request(ctx, http.MethodPost, g.installationPath()+"/access_tokens", jwt, body, http.StatusCreated, &result); err != nil {
		return Lease{}, err
	}
	now := g.now()
	if !validToken(result.Token) || !readPermissions(result.Permissions) ||
		result.RepositorySelection != "selected" || !g.approvedRepositories(result.Repositories) ||
		!result.Expires.After(now.Add(refreshBefore)) || result.Expires.After(now.Add(61*time.Minute)) {
		return Lease{}, ErrRejected
	}
	result.AppID = g.appID
	result.InstallationID = g.installationID
	result.Scope = g.scope
	return result.Lease, nil
}

func (g *githubProvider) verify(ctx context.Context, lease Lease) error {
	if !g.scope.Valid() || lease.Scope != g.scope {
		return ErrRejected
	}
	var result struct {
		Total        *int               `json:"total_count"`
		Repositories []githubRepository `json:"repositories"`
	}
	if err := g.request(ctx, http.MethodGet, "/installation/repositories?per_page=2", lease.Token, nil, http.StatusOK, &result); err != nil {
		return err
	}
	if result.Total == nil || *result.Total != 1 || !g.approvedRepositories(result.Repositories) {
		return ErrRejected
	}
	return nil
}

var sha1 = regexp.MustCompile(`^[0-9a-f]{40}$`)

// ReadMain uses the exact GitHub REST reference endpoint with the acquired lease.
func ReadMain(ctx context.Context, lease Lease) (string, error) {
	return newGitHubProvider(0, 0, nil, lease.Scope).readMain(ctx, lease)
}

func (g *githubProvider) readMain(ctx context.Context, lease Lease) (string, error) {
	if !g.scope.Valid() || !lease.Expires.After(g.now().Add(time.Minute)) {
		return "", ErrRejected
	}
	var result struct {
		Ref    string `json:"ref"`
		Object struct {
			Type string `json:"type"`
			SHA  string `json:"sha"`
		} `json:"object"`
	}
	if err := g.request(ctx, http.MethodGet, "/repos/"+g.scope.Repository+"/git/ref/heads/main",
		lease.Token, nil, http.StatusOK, &result); err != nil {
		return "", err
	}
	if result.Ref != MainRef || result.Object.Type != "commit" || !sha1.MatchString(result.Object.SHA) {
		return "", ErrRejected
	}
	return result.Object.SHA, nil
}

func (g *githubProvider) installationPath() string {
	return "/app/installations/" + strconv.FormatInt(g.installationID, 10)
}

func (g *githubProvider) request(ctx context.Context, method, path, credential string, body []byte, want int, dst any) error {
	req, err := http.NewRequestWithContext(ctx, method, githubAPI+path, bytes.NewReader(body))
	if err != nil {
		return ErrUnavailable
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("Authorization", "Bearer "+credential)
	req.Header.Set("X-GitHub-Api-Version", "2026-03-10")
	req.Header.Set("User-Agent", "keycli-scoped-github-issuer")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := g.http.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer res.Body.Close()
	if res.StatusCode != want {
		switch res.StatusCode {
		case http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound:
			return ErrRejected
		default:
			return ErrUnavailable
		}
	}
	date, err := http.ParseTime(res.Header.Get("Date"))
	if err != nil || g.now().Sub(date).Abs() > time.Minute {
		return ErrClock
	}
	return readJSON(res.Body, 128*1024, dst)
}

func readJSON(reader io.Reader, max int64, dst any) error {
	body, err := io.ReadAll(io.LimitReader(reader, max+1))
	if err != nil || int64(len(body)) > max || json.Unmarshal(body, dst) != nil {
		return ErrUnavailable
	}
	return nil
}

func readPermissions(permissions map[string]string) bool {
	return len(permissions) == 2 && permissions["contents"] == "read" && permissions["metadata"] == "read"
}

func validToken(token string) bool {
	if len(token) == 0 || len(token) > 8192 {
		return false
	}
	for _, c := range token {
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '_', c == '-', c == '.':
		default:
			return false
		}
	}
	return true
}

func (g *githubProvider) appJWT() (string, error) {
	if g.key == nil {
		return "", errors.New("issuer signing key unavailable")
	}
	now := g.now()
	claims, err := json.Marshal(map[string]any{"iss": strconv.FormatInt(g.appID, 10),
		"iat": now.Add(-time.Minute).Unix(), "exp": now.Add(5 * time.Minute).Unix()})
	if err != nil {
		return "", ErrUnavailable
	}
	b64 := base64.RawURLEncoding.EncodeToString
	signed := b64([]byte(`{"alg":"RS256","typ":"JWT"}`)) + "." + b64(claims)
	digest := sha256.Sum256([]byte(signed))
	signature, err := rsa.SignPKCS1v15(rand.Reader, g.key, crypto.SHA256, digest[:])
	if err != nil {
		return "", fmt.Errorf("issuer signature failed")
	}
	return signed + "." + b64(signature), nil
}
