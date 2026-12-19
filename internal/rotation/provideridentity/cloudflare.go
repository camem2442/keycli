package provideridentity

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/rotation"
)

// CloudflareWorkerScriptResource is the account token resource family for one
// individually scoped Worker script. The host pins the exact permission group
// ID and Worker script tag; these readers only verify provider metadata.
const CloudflareWorkerScriptResource = "com.cloudflare.edge.worker.script"

// CloudflareAccountToken requires an independent Account API Tokens Read grant
// (not the token being revoked). It never accepts a Worker Secret ID or token
// VALUE as identity. IssuedOn and policy digest must be pinned by the issuer.
type CloudflareAccountToken struct {
	// AccountReader optionally supplies the distinct account-details read scope.
	AccountReader                          *Reader
	Reader                                 Reader
	PlanTarget                             string
	AccountID, TokenID, ExpectedName       string
	ExpectedIssuedOn, ExpectedPolicyDigest string
}

func (o CloudflareAccountToken) Verify(ctx context.Context, p rotation.PreparationPlan, handle string) (rotation.VerifiedOldCredential, error) {
	invalid := errors.New("Cloudflare account token identity unavailable or changed")
	if p.Old.Provider != "cloudflare" || p.Old.Kind != rotation.StaticServiceKey || !validPlan(p) || p.Old.Target != o.PlanTarget ||
		o.TokenID != handle || !hex32(o.AccountID) || !hex32(handle) || !noWildcard(o.ExpectedName) ||
		!eqTime(o.ExpectedIssuedOn, o.ExpectedIssuedOn) || len(o.ExpectedPolicyDigest) != 64 {
		return rotation.VerifiedOldCredential{}, invalid
	}
	var account struct {
		Success bool `json:"success"`
		Result  struct {
			ID string `json:"id"`
		} `json:"result"`
	}
	accountReader := o.Reader
	if o.AccountReader != nil {
		accountReader = *o.AccountReader
	}
	if err := accountReader.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+o.AccountID, &account, nil); err != nil || !account.Success || !strings.EqualFold(account.Result.ID, o.AccountID) {
		return rotation.VerifiedOldCredential{}, invalid
	}
	var token struct {
		Success bool `json:"success"`
		Result  struct {
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Status    string          `json:"status"`
			IssuedOn  string          `json:"issued_on"`
			Policies  json.RawMessage `json:"policies"`
			ExpiresOn string          `json:"expires_on"`
			NotBefore string          `json:"not_before"`
		} `json:"result"`
	}
	if err := o.Reader.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+o.AccountID+"/tokens/"+handle, &token, nil); err != nil || !token.Success {
		return rotation.VerifiedOldCredential{}, invalid
	}
	x := token.Result
	if !strings.EqualFold(x.ID, handle) || x.Name != o.ExpectedName || x.Status != "active" || !eqTime(x.IssuedOn, o.ExpectedIssuedOn) || len(x.Policies) == 0 || string(x.Policies) == "null" {
		return rotation.VerifiedOldCredential{}, invalid
	}
	if x.ExpiresOn != "" {
		ex, e := fixedTime(x.ExpiresOn)
		if e != nil || !ex.After(time.Now()) {
			return rotation.VerifiedOldCredential{}, invalid
		}
	}
	if x.NotBefore != "" {
		nb, e := fixedTime(x.NotBefore)
		if e != nil || nb.After(time.Now()) {
			return rotation.VerifiedOldCredential{}, invalid
		}
	}
	var policies []struct {
		Effect    string                     `json:"effect"`
		Resources map[string]json.RawMessage `json:"resources"`
	}
	if json.Unmarshal(x.Policies, &policies) != nil || len(policies) == 0 || len(policies) > 32 {
		return rotation.VerifiedOldCredential{}, invalid
	}
	expectedKey := "com.cloudflare.api.account." + o.AccountID
	scoped := false
	for _, policy := range policies {
		if policy.Effect != "allow" && policy.Effect != "deny" {
			return rotation.VerifiedOldCredential{}, invalid
		}
		for k := range policy.Resources {
			if strings.Contains(k, ".account.*") || strings.Contains(k, ".zone.*") || !noWildcard(k) {
				return rotation.VerifiedOldCredential{}, invalid
			}
			if k == expectedKey && policy.Effect == "allow" {
				scoped = true
			}
		}
	}
	if !scoped {
		return rotation.VerifiedOldCredential{}, invalid
	}
	var canonical any
	if json.Unmarshal(x.Policies, &canonical) != nil {
		return rotation.VerifiedOldCredential{}, invalid
	}
	policiesDigest := shaMetadata(canonical)
	if policiesDigest != o.ExpectedPolicyDigest {
		return rotation.VerifiedOldCredential{}, invalid
	}
	return rotation.VerifiedOldCredential{Provider: "cloudflare", Kind: "cloudflare-account-token", PlanDigest: p.ID, PlanTarget: p.Old.Target,
		AccountID: o.AccountID, ResourceID: o.AccountID, CredentialID: strings.ToLower(handle), Generation: p.Old.Number, ObservedAt: time.Now().UTC(),
		ProofDigest: shaMetadata(struct{ Account, Token, Name, Issued, Policy, Expiry, NotBefore string }{o.AccountID, x.ID, x.Name, x.IssuedOn, policiesDigest, x.ExpiresOn, x.NotBefore})}, nil
}
func hex32(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, r := range s {
		if !strings.ContainsRune("0123456789abcdef", r) {
			return false
		}
	}
	return true
}

// VerifyWorkersRuntimeGroup checks a host-pinned permission group against the
// account inventory using a read credential independent of the issuer.
func (r Reader) VerifyWorkersRuntimeGroup(ctx context.Context, account, group string) error {
	invalid := errors.New("Cloudflare Workers runtime permission group unavailable or changed")
	if !hex32(account) || !hex32(group) {
		return invalid
	}
	var inventory struct {
		Success bool `json:"success"`
		Result  []struct {
			ID         string   `json:"id"`
			Name       string   `json:"name"`
			Scopes     []string `json:"scopes"`
			Selectable bool     `json:"is_selectable"`
		} `json:"result"`
	}
	if err := r.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+account+"/tokens/permission_groups", &inventory, nil); err != nil || !inventory.Success {
		return invalid
	}
	matches := 0
	for _, entry := range inventory.Result {
		if entry.ID != group {
			continue
		}
		matches++
		if !entry.Selectable || len(entry.Scopes) != 1 || entry.Scopes[0] != "com.cloudflare.api.account" {
			return invalid
		}
		switch entry.Name {
		case "Workers Scripts Read", "Workers Scripts Write", "Workers Scripts Edit":
		default:
			return invalid
		}
	}
	if matches != 1 {
		return invalid
	}
	return nil
}

// VerifyIndividualWorkersGroup checks a host-pinned permission group against
// the account inventory. It requires one selectable group with a reviewed
// Individual Workers role name scoped only to the Worker script resource
// family; the caller still pins the exact reviewed ID.
func (r Reader) VerifyIndividualWorkersGroup(ctx context.Context, account, group string) error {
	invalid := errors.New("Cloudflare individual Workers permission group unavailable or changed")
	if !hex32(account) || !hex32(group) {
		return invalid
	}
	var inventory struct {
		Success bool `json:"success"`
		Result  []struct {
			ID         string   `json:"id"`
			Name       string   `json:"name"`
			Scopes     []string `json:"scopes"`
			Selectable bool     `json:"is_selectable"`
		} `json:"result"`
	}
	if err := r.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+account+"/tokens/permission_groups", &inventory, nil); err != nil || !inventory.Success {
		return invalid
	}
	matches := 0
	for _, entry := range inventory.Result {
		if entry.ID != group {
			continue
		}
		matches++
		switch entry.Name {
		case "Individual Workers Admin", "Individual Workers Editor",
			"Individual Workers Content Read-Only", "Individual Workers Metadata Read-Only":
		default:
			return invalid
		}
		if !entry.Selectable || len(entry.Scopes) != 1 || entry.Scopes[0] != CloudflareWorkerScriptResource {
			return invalid
		}
	}
	if matches != 1 {
		return invalid
	}
	return nil
}

// VerifyWorkerScriptTag checks that one exact Worker script name maps to the
// pinned immutable provider tag. The List Worker Scripts endpoint documents
// this field and is marked deprecated in the 2027 API documentation; an
// unavailable or changed response fails closed. A live host must revisit this
// check before operating admission.
func (r Reader) VerifyWorkerScriptTag(ctx context.Context, account, workerName, workerID string) error {
	invalid := errors.New("Cloudflare Worker script identity unavailable or changed")
	if !hex32(account) || !hex32(workerID) || !exactPart(workerName) || !noWildcard(workerName) {
		return invalid
	}
	var list struct {
		Success bool `json:"success"`
		Result  []struct {
			ID  string `json:"id"`
			Tag string `json:"tag"`
		} `json:"result"`
	}
	if err := r.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+account+"/workers/scripts", &list, nil); err != nil || !list.Success {
		return invalid
	}
	matches := 0
	for _, script := range list.Result {
		if script.ID != workerName {
			continue
		}
		matches++
		if script.Tag != workerID {
			return invalid
		}
	}
	if matches != 1 {
		return invalid
	}
	return nil
}

// VerifyIssuedWorkerToken checks the saved token identity, expiration, single
// permission group and exact nested one-Worker policy through the independent
// read client. Flat or account-wide resource forms are rejected.
func (r Reader) VerifyIssuedWorkerToken(ctx context.Context, account, token, name, group, workerID string, expiresAt time.Time) error {
	invalid := errors.New("Cloudflare issued worker token identity unavailable or changed")
	if !hex32(account) || !hex32(token) || !hex32(group) || !hex32(workerID) || !noWildcard(name) ||
		expiresAt.IsZero() || !expiresAt.After(time.Now()) {
		return invalid
	}
	var observed struct {
		Success bool `json:"success"`
		Result  struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Status    string `json:"status"`
			ExpiresOn string `json:"expires_on"`
			Policies  []struct {
				Effect    string                     `json:"effect"`
				Resources map[string]json.RawMessage `json:"resources"`
				Groups    []struct {
					ID string `json:"id"`
				} `json:"permission_groups"`
			} `json:"policies"`
		} `json:"result"`
	}
	if err := r.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+account+"/tokens/"+token, &observed, nil); err != nil || !observed.Success {
		return invalid
	}
	got := observed.Result
	expiry, err := time.Parse(time.RFC3339, got.ExpiresOn)
	if err != nil || !expiry.After(time.Now()) || !expiry.Equal(expiresAt.UTC().Truncate(time.Second)) ||
		got.ID != token || got.Name != name || got.Status != "active" || len(got.Policies) != 1 {
		return invalid
	}
	policy := got.Policies[0]
	if policy.Effect != "allow" || len(policy.Groups) != 1 || policy.Groups[0].ID != group ||
		!exactNestedWorkerResource(policy.Resources, account, workerID) {
		return invalid
	}
	return nil
}

func exactNestedWorkerResource(resources map[string]json.RawMessage, account, workerID string) bool {
	if len(resources) != 1 {
		return false
	}
	nested, ok := resources["com.cloudflare.api.account."+account]
	if !ok {
		return false
	}
	var inner map[string]json.RawMessage
	if json.Unmarshal(nested, &inner) != nil || len(inner) != 1 {
		return false
	}
	value, ok := inner[CloudflareWorkerScriptResource+"."+workerID]
	if !ok {
		return false
	}
	var wildcard string
	return json.Unmarshal(value, &wildcard) == nil && wildcard == "*"
}

// VerifyIssuedWorkersToken checks the saved token identity, expiration and
// single-account policy through the independent read client.
func (r Reader) VerifyIssuedWorkersToken(ctx context.Context, account, token, name, group string, expiresAt time.Time) error {
	invalid := errors.New("Cloudflare issued token identity unavailable or changed")
	if !hex32(account) || !hex32(token) || !hex32(group) || !noWildcard(name) || expiresAt.IsZero() {
		return invalid
	}
	var observed struct {
		Success bool `json:"success"`
		Result  struct {
			ID        string `json:"id"`
			Name      string `json:"name"`
			Status    string `json:"status"`
			ExpiresOn string `json:"expires_on"`
			Policies  []struct {
				Effect    string            `json:"effect"`
				Resources map[string]string `json:"resources"`
				Groups    []struct {
					ID string `json:"id"`
				} `json:"permission_groups"`
			} `json:"policies"`
		} `json:"result"`
	}
	if err := r.read(ctx, "https://api.cloudflare.com", "/client/v4/accounts/"+account+"/tokens/"+token, &observed, nil); err != nil || !observed.Success {
		return invalid
	}
	got := observed.Result
	expiry, err := time.Parse(time.RFC3339, got.ExpiresOn)
	if err != nil || !expiry.Equal(expiresAt.UTC().Truncate(time.Second)) ||
		got.ID != token || got.Name != name || got.Status != "active" || len(got.Policies) != 1 {
		return invalid
	}
	policy := got.Policies[0]
	if policy.Effect != "allow" || len(policy.Resources) != 1 || policy.Resources["com.cloudflare.api.account."+account] != "*" ||
		len(policy.Groups) != 1 || policy.Groups[0].ID != group {
		return invalid
	}
	return nil
}
