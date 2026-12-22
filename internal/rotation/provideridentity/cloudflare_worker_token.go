package provideridentity

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"time"
)

// FindIssuedWorkerToken returns the unique active Account API token ID whose
// original name, expiration and exact nested one-Worker policy match. It uses
// only the independently enrolled account-token list read scope and never
// returns a token value. A missing, duplicated, expired or mismatched entry
// fails closed.
func (r Reader) FindIssuedWorkerToken(ctx context.Context, account, workerName, workerID, permissionGroup, name string, expiresAt time.Time) (string, error) {
	invalid := errors.New("Cloudflare issued worker token identity unavailable or ambiguous")
	if !hex32(account) || !hex32(workerID) || !hex32(permissionGroup) || !exactPart(workerName) ||
		!noWildcard(workerName) || !exactPart(name) || expiresAt.IsZero() || !expiresAt.After(time.Now()) {
		return "", invalid
	}
	wantExpiry := expiresAt.UTC().Truncate(time.Second)
	var candidates []string
	total, seen := -1, 0
	ids := map[string]bool{}
	for page := 1; page <= 100; page++ {
		query := url.Values{
			"page":            {strconv.Itoa(page)},
			"per_page":        {"50"},
			"include_expired": {"true"},
		}
		status, body, err := r.readRaw(ctx, "https://api.cloudflare.com",
			"/client/v4/accounts/"+account+"/tokens", query)
		if err != nil || status != 200 {
			return "", invalid
		}
		var response struct {
			Success bool `json:"success"`
			Result  []struct {
				ID        string `json:"id"`
				Name      string `json:"name"`
				Status    string `json:"status"`
				ExpiresOn string `json:"expires_on"`
			} `json:"result"`
			ResultInfo struct {
				Page       int `json:"page"`
				PerPage    int `json:"per_page"`
				TotalCount int `json:"total_count"`
			} `json:"result_info"`
		}
		if json.Unmarshal(body, &response) != nil || !response.Success || response.Result == nil ||
			response.ResultInfo.Page != page || response.ResultInfo.PerPage != 50 ||
			response.ResultInfo.TotalCount < 0 || response.ResultInfo.TotalCount > 5000 {
			return "", invalid
		}
		if total < 0 {
			total = response.ResultInfo.TotalCount
		} else if total != response.ResultInfo.TotalCount {
			return "", invalid
		}
		seen += len(response.Result)
		if seen > total {
			return "", invalid
		}
		for _, token := range response.Result {
			if !hex32(token.ID) || ids[token.ID] {
				return "", invalid
			}
			ids[token.ID] = true
			if token.Name != name || token.Status != "active" {
				continue
			}
			expiry, err := time.Parse(time.RFC3339, token.ExpiresOn)
			if err != nil || !expiry.Equal(wantExpiry) {
				continue
			}
			candidates = append(candidates, token.ID)
		}
		if seen == total {
			break
		}
		if len(response.Result) != 50 {
			return "", invalid
		}
		if page == 100 {
			return "", invalid
		}
	}
	if seen != total || len(candidates) != 1 {
		return "", invalid
	}
	if err := r.VerifyIssuedWorkerToken(ctx, account, candidates[0], name, permissionGroup, workerID, wantExpiry); err != nil {
		return "", invalid
	}
	return candidates[0], nil
}

// VerifyInactiveAccountToken proves that one exact account token ID is no
// longer active. A 200 response with the matching ID and a disabled/expired
// status, or a 404 Cloudflare error envelope (not an authentication or
// transport failure), is accepted. Any other response is not proof.
func (r Reader) VerifyInactiveAccountToken(ctx context.Context, account, token string) error {
	invalid := errors.New("Cloudflare account token inactivity not proven")
	if !hex32(account) || !hex32(token) {
		return invalid
	}
	status, body, err := r.readRaw(ctx, "https://api.cloudflare.com",
		"/client/v4/accounts/"+account+"/tokens/"+token, nil)
	if err != nil {
		return invalid
	}
	switch status {
	case 200:
		var response struct {
			Success bool `json:"success"`
			Result  struct {
				ID     string `json:"id"`
				Status string `json:"status"`
			} `json:"result"`
		}
		if json.Unmarshal(body, &response) != nil || !response.Success ||
			response.Result.ID != token ||
			(response.Result.Status != "disabled" && response.Result.Status != "expired") {
			return invalid
		}
		return nil
	case 404:
		var response struct {
			Success bool              `json:"success"`
			Errors  []json.RawMessage `json:"errors"`
		}
		if json.Unmarshal(body, &response) != nil || response.Success || len(response.Errors) == 0 {
			return invalid
		}
		return nil
	default:
		return invalid
	}
}
