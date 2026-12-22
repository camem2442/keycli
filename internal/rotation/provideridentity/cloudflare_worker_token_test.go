package provideridentity

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func workerTokenPolicy(account, workerID string) string {
	return fmt.Sprintf(`[{"effect":"allow","resources":{"com.cloudflare.api.account.%s":{"com.cloudflare.edge.worker.script.%s":"*"}},"permission_groups":[{"id":"%s"}]}]`,
		account, workerID, strings.Repeat("d", 32))
}

func TestFindIssuedWorkerTokenUsesUniqueNameExpiryAndExactPolicy(t *testing.T) {
	account := strings.Repeat("a", 32)
	workerID := strings.Repeat("b", 32)
	group := strings.Repeat("d", 32)
	tokenID := strings.Repeat("e", 32)
	name := "kc-rot-web-" + strings.Repeat("f", 64)
	expiry := time.Now().UTC().Add(10 * time.Minute).Truncate(time.Second)
	policy := workerTokenPolicy(account, workerID)
	expiryText := expiry.Format(time.RFC3339)
	var listCalls, tokenCalls int
	reader := readerFor(t, func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "api.cloudflare.com" || req.Header.Get("Authorization") != "Bearer synthetic-fixture" {
			t.Fatal("untrusted read")
		}
		switch req.URL.Path {
		case "/client/v4/accounts/" + account + "/tokens":
			listCalls++
			if req.URL.Query().Get("page") != "1" || req.URL.Query().Get("per_page") != "50" ||
				req.URL.Query().Get("include_expired") != "true" {
				t.Fatalf("list query: %s", req.URL.RawQuery)
			}
			return ok(fmt.Sprintf(`{"success":true,"result":[{"id":%q,"name":%q,"status":"active","expires_on":%q,"value":"must-not-surface"}],"result_info":{"page":1,"per_page":50,"total_count":1}}`,
				tokenID, name, expiryText)), nil
		case "/client/v4/accounts/" + account + "/tokens/" + tokenID:
			tokenCalls++
			return ok(fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":%q,"status":"active","expires_on":%q,"policies":%s}}`,
				tokenID, name, expiryText, policy)), nil
		default:
			t.Fatalf("unplanned URL: %s", req.URL.String())
			return nil, errors.New("unplanned")
		}
	})
	got, err := reader.FindIssuedWorkerToken(context.Background(), account, "mocktimer-members-production", workerID, group, name, expiry)
	if err != nil || got != tokenID || listCalls != 1 || tokenCalls != 1 {
		t.Fatalf("find: id=%q err=%v list=%d token=%d", got, err, listCalls, tokenCalls)
	}

	// A second matching token, an altered policy, and a non-listable response fail closed.
	cases := map[string]func(*http.Request) (*http.Response, error){
		"duplicate": func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/tokens") {
				return ok(fmt.Sprintf(`{"success":true,"result":[{"id":%q,"name":%q,"status":"active","expires_on":%q},{"id":%q,"name":%q,"status":"active","expires_on":%q}],"result_info":{"page":1,"per_page":50,"total_count":2}}`,
					tokenID, name, expiryText, strings.Repeat("9", 32), name, expiryText)), nil
			}
			return ok(fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":%q,"status":"active","expires_on":%q,"policies":%s}}`,
				tokenID, name, expiryText, policy)), nil
		},
		"wrong-policy": func(req *http.Request) (*http.Response, error) {
			if strings.HasSuffix(req.URL.Path, "/tokens") {
				return ok(fmt.Sprintf(`{"success":true,"result":[{"id":%q,"name":%q,"status":"active","expires_on":%q}],"result_info":{"page":1,"per_page":50,"total_count":1}}`,
					tokenID, name, expiryText)), nil
			}
			return ok(fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":%q,"status":"active","expires_on":%q,"policies":[{"effect":"allow","resources":{"com.cloudflare.api.account.%s":"*"},"permission_groups":[{"id":%q}]}]}}`,
				tokenID, name, expiryText, account, group)), nil
		},
		"list-forbidden": func(*http.Request) (*http.Response, error) { return status(403), nil },
		"wrong-expiry": func(req *http.Request) (*http.Response, error) {
			return ok(fmt.Sprintf(`{"success":true,"result":[{"id":%q,"name":%q,"status":"active","expires_on":%q}],"result_info":{"page":1,"per_page":50,"total_count":1}}`,
				tokenID, name, expiry.Add(time.Minute).Format(time.RFC3339))), nil
		},
	}
	for label, round := range cases {
		t.Run(label, func(t *testing.T) {
			r := readerFor(t, func(req *http.Request) (*http.Response, error) { return round(req) })
			if _, err := r.FindIssuedWorkerToken(context.Background(), account, "mocktimer-members-production", workerID, group, name, expiry); err == nil {
				t.Fatalf("accepted %s", label)
			}
		})
	}
}

func TestVerifyInactiveAccountTokenPositiveProofOnly(t *testing.T) {
	account := strings.Repeat("a", 32)
	token := strings.Repeat("b", 32)
	cases := []struct {
		name   string
		status int
		body   string
		ok     bool
	}{
		{"deleted-404", 404, `{"success":false,"errors":[{"code":10000,"message":"not found"}]}`, true},
		{"disabled-200", 200, fmt.Sprintf(`{"success":true,"result":{"id":%q,"status":"disabled"}}`, token), true},
		{"expired-200", 200, fmt.Sprintf(`{"success":true,"result":{"id":%q,"status":"expired"}}`, token), true},
		{"active-200", 200, fmt.Sprintf(`{"success":true,"result":{"id":%q,"status":"active"}}`, token), false},
		{"wrong-id", 200, fmt.Sprintf(`{"success":true,"result":{"id":%q,"status":"disabled"}}`, strings.Repeat("c", 32)), false},
		{"auth-403", 403, `{"success":false}`, false},
		{"server-500", 500, `{"success":false}`, false},
		{"404-success", 404, `{"success":true,"result":{}}`, false},
		{"404-no-errors", 404, `{"success":false,"errors":[]}`, false},
		{"404-malformed", 404, `not-json`, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := readerFor(t, func(req *http.Request) (*http.Response, error) {
				if req.URL.Path != "/client/v4/accounts/"+account+"/tokens/"+token {
					t.Fatalf("path: %s", req.URL.Path)
				}
				return &http.Response{StatusCode: tc.status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})
			err := r.VerifyInactiveAccountToken(context.Background(), account, token)
			if tc.ok && err != nil {
				t.Fatalf("rejected positive proof: %v", err)
			}
			if !tc.ok && err == nil {
				t.Fatal("accepted unproven inactivity")
			}
		})
	}
	// An authentication callback that mutates the GET target is rejected.
	mutating, err := NewReader(func(req *http.Request) error { req.URL.Host = "evil.test"; return nil },
		mockRoundTrip(func(*http.Request) (*http.Response, error) {
			t.Fatal("mutated request reached transport")
			return nil, nil
		}))
	if err != nil {
		t.Fatal(err)
	}
	if err := mutating.VerifyInactiveAccountToken(context.Background(), account, token); err == nil {
		t.Fatal("accepted mutated GET target")
	}
}
