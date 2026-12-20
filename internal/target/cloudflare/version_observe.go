package cloudflare

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/testhooks"
)

// VersionRESTObserver reads version and deployment metadata from Cloudflare.
// It cannot read secret values, grant mutations, or prove that a secret works.
// The token must be narrowly scoped by the trusted host.
type VersionRESTObserver struct {
	client *http.Client
	token  string
	origin string
}

type VersionPercentage struct {
	VersionID  string  `json:"version_id"`
	Percentage float64 `json:"percentage"`
}

type DeploymentSnapshot struct {
	AccountID        string
	Worker           string
	DeploymentID     string
	Versions         []VersionPercentage
	LatestVersionIDs []string
}

type VersionMetadata struct {
	ID           string
	Tag          string
	Message      string
	BindingNames []string
}

var versionUUID = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// VersionInventoryLimit is the requested page size. A full page cannot
// establish a complete inventory, so accepted snapshots are smaller.
const VersionInventoryLimit = 100

const cloudflareAPIOrigin = "https://api.cloudflare.com/client/v4"

func NewVersionRESTObserver(token string) (*VersionRESTObserver, error) {
	transport := &http.Transport{
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	origin, err := observerAPIOrigin()
	if err != nil {
		return nil, err
	}
	return newVersionRESTObserverAt(token, transport, origin)
}

// observerAPIOrigin keeps the production API origin fixed. The test-only
// override requires the kc_testhooks build tag (or explicit config hook) and
// still rejects credentials, paths, queries and fragments.
func observerAPIOrigin() (string, error) {
	raw := testhooks.Env(config.Config{}, "KC_TEST_CLOUDFLARE_API_ORIGIN")
	if raw == "" {
		return cloudflareAPIOrigin, nil
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" ||
		u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return "", errors.New("invalid Cloudflare observer API origin")
	}
	return u.Scheme + "://" + u.Host, nil
}

func newVersionRESTObserver(token string, transport http.RoundTripper) (*VersionRESTObserver, error) {
	return newVersionRESTObserverAt(token, transport, cloudflareAPIOrigin)
}

func newVersionRESTObserverAt(token string, transport http.RoundTripper, origin string) (*VersionRESTObserver, error) {
	if token == "" || len(token) > 4096 || strings.ContainsAny(token, "\r\n ") || transport == nil ||
		origin == "" {
		return nil, errors.New("invalid Cloudflare read-only observer credential")
	}
	return &VersionRESTObserver{token: token, origin: origin, client: &http.Client{
		Transport: transport, Timeout: 20 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

type workerDeployment struct {
	ID       string              `json:"id"`
	Created  string              `json:"created_on"`
	Versions []VersionPercentage `json:"versions"`
}

func (o *VersionRESTObserver) currentDeployment(ctx context.Context, base string, limit int) (workerDeployment, error) {
	var result struct {
		Deployments []workerDeployment `json:"deployments"`
	}
	if err := o.get(ctx, fmt.Sprintf("%s/deployments?page=1&per_page=%d", base, limit), &result); err != nil {
		return workerDeployment{}, err
	}
	if len(result.Deployments) == 0 || len(result.Deployments) > limit || !versionUUID.MatchString(result.Deployments[0].ID) {
		return workerDeployment{}, errors.New("Cloudflare current deployment unavailable")
	}
	current := result.Deployments[0]
	if !validWeights(current.Versions) {
		return workerDeployment{}, errors.New("invalid Cloudflare active traffic distribution")
	}
	return current, nil
}

// Observe reads one CURRENT deployment and the newest version IDs. Any missing,
// ambiguous, truncated or malformed provider response fails closed.
func (o *VersionRESTObserver) Observe(ctx context.Context, accountID, worker string) (DeploymentSnapshot, error) {
	if o == nil || o.client == nil || !stageAccount.MatchString(accountID) || !stageWorker.MatchString(worker) {
		return DeploymentSnapshot{}, errors.New("invalid Cloudflare observer target")
	}
	base := "/accounts/" + accountID + "/workers/scripts/" + worker
	current, err := o.currentDeployment(ctx, base, 2)
	if err != nil {
		return DeploymentSnapshot{}, err
	}
	// Cloudflare's Worker Versions List result is an object containing
	// `items`, not a bare JSON array. Parse the documented envelope strictly.
	var versions struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := o.get(ctx, fmt.Sprintf("%s/versions?page=1&per_page=%d", base, VersionInventoryLimit), &versions); err != nil {
		return DeploymentSnapshot{}, err
	}
	if len(versions.Items) == 0 || len(versions.Items) >= VersionInventoryLimit {
		// A full page does not prove a complete version inventory.
		return DeploymentSnapshot{}, errors.New("Cloudflare Worker versions unavailable or truncated")
	}
	ids := make([]string, 0, len(versions.Items))
	seen := map[string]bool{}
	for _, v := range versions.Items {
		id := strings.ToLower(v.ID)
		if !versionUUID.MatchString(id) || seen[id] {
			return DeploymentSnapshot{}, errors.New("invalid Cloudflare version identity")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return DeploymentSnapshot{AccountID: accountID, Worker: worker, DeploymentID: strings.ToLower(current.ID), Versions: slices.Clone(current.Versions), LatestVersionIDs: ids}, nil
}

func validWeights(versions []VersionPercentage) bool {
	if len(versions) < 1 || len(versions) > 2 {
		return false
	}
	seen := map[string]bool{}
	total := 0.0
	for _, v := range versions {
		id := strings.ToLower(v.VersionID)
		if !versionUUID.MatchString(id) || seen[id] || v.Percentage <= 0 || v.Percentage > 100 {
			return false
		}
		seen[id] = true
		total += v.Percentage
	}
	return total >= 99.999999 && total <= 100.000001
}

// GetVersion reads a specific version's optional tag, message and binding names.
// This is not proof that a secret value equals the requested source value.
func (o *VersionRESTObserver) GetVersion(ctx context.Context, accountID, worker, versionID string) (VersionMetadata, error) {
	if o == nil || o.client == nil || !stageAccount.MatchString(accountID) || !stageWorker.MatchString(worker) || !versionUUID.MatchString(versionID) {
		return VersionMetadata{}, errors.New("invalid version lookup target")
	}
	// The Script Version API exposes resources/bindings but does NOT
	// contractually expose workers/tag under metadata. Fetch the annotation
	// from the Worker Version API and require the same immutable version ID.
	// A provider that cannot answer both reads is NOT a verified Stage.
	var result struct {
		ID        string `json:"id"`
		Resources struct {
			Bindings json.RawMessage `json:"bindings"`
		} `json:"resources"`
	}
	if err := o.get(ctx, "/accounts/"+accountID+"/workers/scripts/"+worker+"/versions/"+versionID, &result); err != nil {
		return VersionMetadata{}, err
	}
	if !strings.EqualFold(result.ID, versionID) {
		return VersionMetadata{}, errors.New("Cloudflare script version identity mismatch")
	}
	var tagged struct {
		ID          string            `json:"id"`
		Annotations map[string]string `json:"annotations"`
	}
	if err := o.get(ctx, "/accounts/"+accountID+"/workers/workers/"+worker+"/versions/"+versionID, &tagged); err != nil {
		return VersionMetadata{}, err
	}
	if !strings.EqualFold(tagged.ID, versionID) {
		return VersionMetadata{}, errors.New("Cloudflare worker version identity mismatch")
	}
	var bindings []struct {
		Name string `json:"name"`
		Type string `json:"type"`
	}
	if len(result.Resources.Bindings) > 0 {
		if err := json.Unmarshal(result.Resources.Bindings, &bindings); err != nil {
			return VersionMetadata{}, errors.New("Cloudflare version bindings cannot be authenticated")
		}
	}
	names := []string{}
	for _, b := range bindings {
		if b.Name != "" && b.Type == "secret_text" {
			names = append(names, b.Name)
		}
	}
	slices.Sort(names)
	return VersionMetadata{ID: strings.ToLower(result.ID), Tag: tagged.Annotations["workers/tag"],
		Message: tagged.Annotations["workers/message"], BindingNames: names}, nil
}

func (o *VersionRESTObserver) get(ctx context.Context, path string, dst any) error {
	return o.getBounded(ctx, path, dst, 1<<20)
}

// Artifact code readback has a distinct explicit byte ceiling. Keep the
// existing small metadata/secret observer ceiling unchanged.
func (o *VersionRESTObserver) getBounded(ctx context.Context, path string, dst any, limit int64) error {
	origin := o.origin
	if origin == "" {
		origin = cloudflareAPIOrigin
	}
	base, err := url.Parse(origin)
	u, parseErr := url.Parse(origin + path)
	if err != nil || parseErr != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") ||
		u.User != nil || u.Host != base.Host || u.Scheme != base.Scheme ||
		(base.Path != "" && !strings.HasPrefix(u.Path, strings.TrimSuffix(base.Path, "/")+"/")) {
		return errors.New("invalid Cloudflare GET endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errors.New("cannot create Cloudflare observation")
	}
	req.Header.Set("Authorization", "Bearer "+o.token)
	req.Header.Set("Accept", "application/json")
	resp, err := o.client.Do(req)
	if err != nil {
		return errors.New("Cloudflare observation transport failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Cloudflare observation returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(data)) > limit {
		return errors.New("Cloudflare response exceeded limit")
	}
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(data, &envelope); err != nil || !envelope.Success || len(envelope.Result) == 0 || string(envelope.Result) == "null" {
		return errors.New("Cloudflare observation response invalid")
	}
	if err := json.Unmarshal(envelope.Result, dst); err != nil {
		return errors.New("Cloudflare observation structure unsupported")
	}
	return nil
}
