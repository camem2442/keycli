package providerlifecycle

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"
)

type cancelOnClose struct {
	io.Reader
	cancel context.CancelFunc
}

func (b cancelOnClose) Close() error {
	b.cancel()
	return nil
}

func TestCloudflareIssueKeepsValidatedResponseAfterCallerCancellation(t *testing.T) {
	account, group, token := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)
	for _, tc := range []struct {
		name         string
		responseName string
		wantStored   bool
	}{
		{name: "valid acknowledgement", responseName: "kc-rot-fixture", wantStored: true},
		{name: "wrong token name", responseName: "kc-rot-other"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			requestDeadline, _ := ctx.Deadline()
			sends, stores := 0, 0
			client := clientFixture(t, func(req *http.Request) (*http.Response, error) {
				sends++
				if deadline, ok := req.Context().Deadline(); !ok || !deadline.Equal(requestDeadline) || req.Context().Err() != nil {
					t.Fatal("provider request lost the caller's deadline")
				}
				body := fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":%q,"value":"synthetic"}}`, token, tc.responseName)
				res := response(http.StatusCreated, "")
				res.Body = cancelOnClose{Reader: strings.NewReader(body), cancel: cancel}
				return res, nil
			})
			got, err := client.CreateCloudflareAccountToken(ctx, authorized, account, "kc-rot-fixture", group, time.Now().Add(time.Hour),
				func(storeCtx context.Context, value []byte) error {
					stores++
					if ctx.Err() == nil || storeCtx.Err() != nil {
						t.Fatal("storage was canceled with its caller")
					}
					deadline, ok := storeCtx.Deadline()
					if !ok || time.Until(deadline) > 5*time.Second || string(value) != "synthetic" {
						t.Fatal("storage did not receive the issued value with an independent deadline")
					}
					return nil
				})
			if sends != 1 {
				t.Fatalf("unexpected provider calls: %d", sends)
			}
			if tc.wantStored {
				if err != nil || stores != 1 || got.CredentialID != token {
					t.Fatalf("issued token was not stored: calls=%d err=%v", stores, err)
				}
			} else if err == nil || stores != 0 || got != (Receipt{}) {
				t.Fatal("an invalid acknowledgement reached storage")
			}
		})
	}
}

type tokenStoreFixture struct {
	operations map[string]string
}

func (s tokenStoreFixture) Store(_ context.Context, operationID, tokenID string, value []byte) error {
	if len(value) == 0 {
		return errors.New("empty fixture credential")
	}
	s.operations[operationID] = tokenID
	return errors.New("fixture lost store acknowledgement")
}

func (s tokenStoreFixture) Lookup(_ context.Context, operationID string) (string, bool, error) {
	tokenID, found := s.operations[operationID]
	return tokenID, found, nil
}

func TestCloudflareIssueStoreRecoveryAndFinalAuthorization(t *testing.T) {
	ctx := context.Background()
	account, group, token := strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)
	const operationID = "issue-fixture"
	store := tokenStoreFixture{operations: make(map[string]string)}
	var steps []string
	client, err := NewClient(func(*http.Request) error {
		steps = append(steps, "sign")
		return nil
	}, roundTrip(func(*http.Request) (*http.Response, error) {
		steps = append(steps, "send")
		return response(http.StatusCreated, fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":"kc-rot-fixture","value":"synthetic"}}`, token)), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	check := func(_ context.Context, provider, operation, target string) error {
		steps = append(steps, "authorize")
		if provider != "cloudflare" || operation != "create-account-token" || target != account+"/tokens/kc-rot-fixture/permission-group/"+group {
			t.Fatal("unexpected final authorization scope")
		}
		return nil
	}
	if got, err := client.IssueCloudflareAccountToken(ctx, check, account, "kc-rot-fixture", group, time.Now().Add(time.Hour), operationID, store); err == nil || got != (Receipt{}) {
		t.Fatal("lost store acknowledgement must leave issuance uncertain")
	}
	if !slices.Equal(steps, []string{"sign", "authorize", "send"}) {
		t.Fatalf("unexpected send order %v", steps)
	}
	if got, found, err := store.Lookup(ctx, operationID); err != nil || !found || got != token {
		t.Fatal("stored token ID could not be recovered from the operation")
	}
}

func TestCloudflareIssueRechecksExpiryAfterSigning(t *testing.T) {
	ctx := context.Background()
	account, group := strings.Repeat("a", 32), strings.Repeat("b", 32)
	boundary := time.Now().Truncate(time.Second).Add(time.Second)
	expiresAt := boundary.Add(5 * time.Minute)
	signed := false
	client, err := NewClient(func(*http.Request) error {
		signed = true
		time.Sleep(time.Until(boundary) + time.Millisecond)
		return nil
	}, roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider called after the minimum expiry window closed")
		return nil, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	store := tokenStoreFixture{operations: make(map[string]string)}
	_, err = client.IssueCloudflareAccountToken(ctx, authorized, account, "kc-rot-fixture", group, expiresAt, "expiry-test", store)
	if !signed || err == nil {
		t.Fatalf("expiry was not checked after signing: signed=%t err=%v", signed, err)
	}
}

type recordingTokenSink struct {
	operationID string
	tokenID     string
	value       []byte
}

func (s *recordingTokenSink) Store(_ context.Context, operationID, tokenID string, value []byte) error {
	s.operationID, s.tokenID, s.value = operationID, tokenID, append([]byte(nil), value...)
	return nil
}

func (s *recordingTokenSink) Lookup(_ context.Context, operationID string) (string, bool, error) {
	if s.operationID != operationID {
		return "", false, nil
	}
	return s.tokenID, true, nil
}

func TestCloudflareWorkerTokenIssueNarrowsPolicyAndTarget(t *testing.T) {
	ctx := context.Background()
	account, group := strings.Repeat("a", 32), strings.Repeat("b", 32)
	workerID, token := strings.Repeat("d", 32), strings.Repeat("c", 32)
	name, operationID := "kc-rot-worker-fixture", "worker-issue-fixture"
	expiresAt := time.Now().UTC().Truncate(time.Second).Add(10 * time.Minute)
	client, err := NewClient(func(req *http.Request) error {
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		return nil
	}, roundTrip(func(req *http.Request) (*http.Response, error) {
		if req.Method != http.MethodPost || req.URL.String() != "https://api.cloudflare.com/client/v4/accounts/"+account+"/tokens" {
			t.Fatalf("unexpected provider request %s %s", req.Method, req.URL)
		}
		raw, err := io.ReadAll(req.Body)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			Name      string `json:"name"`
			ExpiresOn string `json:"expires_on"`
			Policies  []struct {
				Effect           string                     `json:"effect"`
				Resources        map[string]json.RawMessage `json:"resources"`
				PermissionGroups []struct {
					ID string `json:"id"`
				} `json:"permission_groups"`
			} `json:"policies"`
		}
		if json.Unmarshal(raw, &body) != nil || body.Name != name ||
			body.ExpiresOn != expiresAt.Format(time.RFC3339) || len(body.Policies) != 1 ||
			body.Policies[0].Effect != "allow" || len(body.Policies[0].PermissionGroups) != 1 ||
			body.Policies[0].PermissionGroups[0].ID != group {
			t.Fatalf("unexpected worker token body: %s", raw)
		}
		nested, ok := body.Policies[0].Resources["com.cloudflare.api.account."+account]
		var resources map[string]string
		if len(body.Policies[0].Resources) != 1 || !ok || json.Unmarshal(nested, &resources) != nil ||
			len(resources) != 1 || resources["com.cloudflare.edge.worker.script."+workerID] != "*" {
			t.Fatalf("policy was not narrowed to one Worker resource: %s", raw)
		}
		return response(http.StatusCreated, fmt.Sprintf(`{"success":true,"result":{"id":%q,"name":%q,"value":"synthetic-value"}}`, token, name)), nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	check := func(_ context.Context, provider, operation, target string) error {
		if provider != "cloudflare" || operation != "create-account-token" ||
			target != account+"/tokens/"+name+"/permission-group/"+group+"/worker/"+workerID {
			t.Fatalf("unexpected worker token authorization: %s %s %s", provider, operation, target)
		}
		return nil
	}
	sink := &recordingTokenSink{}
	got, err := client.IssueCloudflareWorkerToken(ctx, check, account, workerID, name, group, expiresAt, operationID, sink)
	if err != nil || got.Provider != "cloudflare" || got.Action != "create-account-token" ||
		got.Resource != account+"/workers/"+workerID || got.CredentialID != token ||
		sink.operationID != operationID || sink.tokenID != token || string(sink.value) != "synthetic-value" {
		t.Fatalf("worker token was not issued as expected: %+v %v %+v", got, err, sink)
	}
}

func TestCloudflareWorkerTokenRejectsUnsafeScopeBeforeProvider(t *testing.T) {
	ctx := context.Background()
	account, group := strings.Repeat("a", 32), strings.Repeat("b", 32)
	workerID := strings.Repeat("d", 32)
	name, operationID := "kc-rot-worker-fixture", "worker-issue-fixture"
	validExpiry := time.Now().UTC().Truncate(time.Second).Add(10 * time.Minute)
	client, err := NewClient(func(req *http.Request) error {
		req.Header.Set("Authorization", "Bearer synthetic-fixture")
		return nil
	}, roundTrip(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider called for an unsafe worker token scope")
		return nil, nil
	}))
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name                                string
		account, workerID, tokenName, group string
		expiresAt                           time.Time
		operationID                         string
		sink                                SecretSink
		sinkRecorder                        *recordingTokenSink
		gate                                HostAuthorize
	}{
		{name: "bad account", account: strings.Repeat("A", 32), workerID: workerID, tokenName: name, group: group, expiresAt: validExpiry, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "bad worker id", account: account, workerID: "not-a-script-tag", tokenName: name, group: group, expiresAt: validExpiry, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "bad name", account: account, workerID: workerID, tokenName: "fixture-token", group: group, expiresAt: validExpiry, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "bad group", account: account, workerID: workerID, tokenName: name, group: strings.Repeat("G", 32), expiresAt: validExpiry, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "expiry too soon", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: time.Now().Add(time.Minute), operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "expiry too far", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: time.Now().Add(25 * time.Hour), operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "zero expiry", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: time.Time{}, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "empty operation", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: validExpiry, sinkRecorder: &recordingTokenSink{}, gate: authorized},
		{name: "missing sink", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: validExpiry, operationID: operationID, gate: authorized},
		{name: "denied gate", account: account, workerID: workerID, tokenName: name, group: group, expiresAt: validExpiry, operationID: operationID, sinkRecorder: &recordingTokenSink{}, gate: denied},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sink := tc.sink
			if tc.sinkRecorder != nil {
				sink = tc.sinkRecorder
			}
			if got, err := client.IssueCloudflareWorkerToken(ctx, tc.gate, tc.account, tc.workerID, tc.tokenName, tc.group, tc.expiresAt, tc.operationID, sink); err == nil || got != (Receipt{}) {
				t.Fatalf("unsafe worker token scope was accepted: %+v %v", got, err)
			}
			if tc.sinkRecorder != nil && (tc.sinkRecorder.operationID != "" || tc.sinkRecorder.tokenID != "" || len(tc.sinkRecorder.value) != 0) {
				t.Fatal("unsafe worker token scope reached secret storage")
			}
		})
	}
}
