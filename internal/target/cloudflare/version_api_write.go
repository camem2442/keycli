package cloudflare

// Fail-closed in-process Worker version writer. It uses only the documented
// Create Worker Version, Create Worker Deployment and direct static-asset
// upload APIs. No child process, ambient environment or caller-selected URL is
// used. The host must call the final guard synchronously immediately before the
// first provider mutation; this package never retries a write.

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/zeebo/blake3"
)

const (
	maxVersionAPIBody        = 24 << 20
	maxVersionAPIModules     = 128
	maxVersionAPIAssets      = 5000
	maxVersionAPIBuckets     = 64
	maxVersionAPIAssetSize   = 25 << 20
	maxVersionAPITotalAssets = 128 << 20
)

var (
	errVersionAPIWrite      = errors.New("Worker version API write unavailable")
	versionAPIDate          = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`)
	versionAPIFlag          = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
	versionAPIBindingName   = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	versionAPIService       = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,62}$`)
	versionAPIHex32         = regexp.MustCompile(`^[a-f0-9]{32}$`)
	versionAPIUUID          = regexp.MustCompile(`^[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}$`)
	versionAPIAssetHash     = regexp.MustCompile(`^[a-f0-9]{2,32}$`)
	versionAPIModuleTypes   = map[string]bool{"application/javascript+module": true, "application/javascript": true, "text/javascript": true, "text/plain": true, "application/json": true, "text/css": true, "text/html": true}
	versionAPIHTMLHandling  = map[string]bool{"auto-trailing-slash": true, "force-trailing-slash": true, "drop-trailing-slash": true, "none": true}
	versionAPINotFound      = map[string]bool{"none": true, "404-page": true, "single-page-application": true}
	versionAPIAssetsConfig  = map[string]bool{"base_path": true, "html_handling": true, "not_found_handling": true, "run_worker_first": true}
	versionAPICreateVersion = "/accounts/%s/workers/workers/%s/versions"
)

type WorkerVersionAPIModule struct {
	Name        string
	ContentType string
	Content     []byte
}

type WorkerVersionAPIBinding struct {
	Type       string
	Name       string
	Text       string
	DatabaseID string
	Service    string
}

type WorkerVersionAPIAssetsConfig struct {
	BasePath         string
	HTMLHandling     string
	NotFoundHandling string
	RunWorkerFirst   bool
}

type WorkerVersionAPIAssetFile struct {
	Path    string // repository-relative path, no leading slash
	Content []byte
}

type WorkerVersionAPIAssets struct {
	Config WorkerVersionAPIAssetsConfig
	Files  []WorkerVersionAPIAssetFile
}

type WorkerVersionAPICreateRequest struct {
	AccountID          string
	WorkerID           string
	WorkerName         string
	Tag                string
	Message            string
	CompatibilityDate  string
	CompatibilityFlags []string
	MainModule         string
	Modules            []WorkerVersionAPIModule
	Bindings           []WorkerVersionAPIBinding
	Assets             *WorkerVersionAPIAssets
}

// VersionAPIWriter talks only to the fixed Cloudflare API origin. The test-only
// origin override is gated by the kc_testhooks build tag, matching the read
// observer.
type VersionAPIWriter struct {
	client *http.Client
	origin string
}

func NewVersionRESTWriter() (*VersionAPIWriter, error) {
	transport := &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 10 * time.Second}).DialContext,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
		TLSNextProto:        map[string]func(string, *tls.Conn) http.RoundTripper{},
		TLSHandshakeTimeout: 10 * time.Second,
	}
	origin, err := observerAPIOrigin()
	if err != nil {
		return nil, errVersionAPIWrite
	}
	return newVersionRESTWriterAt(transport, origin)
}

func newVersionRESTWriterAt(transport http.RoundTripper, origin string) (*VersionAPIWriter, error) {
	if transport == nil || origin == "" {
		return nil, errVersionAPIWrite
	}
	u, err := url.Parse(origin)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" ||
		u.User != nil || u.RawQuery != "" || u.Fragment != "" ||
		(u.Path != "" && (u.Path == "/" || path.Clean(u.Path) != u.Path || !strings.HasPrefix(u.Path, "/"))) {
		return nil, errVersionAPIWrite
	}
	return &VersionAPIWriter{origin: strings.TrimSuffix(origin, "/"), client: &http.Client{
		Transport: transport, Timeout: 120 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func validAPIToken(token string) bool {
	return token != "" && len(token) <= 4096 && !strings.ContainsAny(token, "\r\n \t")
}

func validVersionAPIModuleName(name string) bool {
	return validArtifactModuleName(name)
}

func validVersionAPIBindingName(name string) bool {
	return versionAPIBindingName.MatchString(name)
}

// StaticAssetHash returns the Wrangler-compatible direct-upload manifest hash:
// blake3(base64(bytes) + extension).slice(0, 32), with the leading dot omitted
// from the extension.
func StaticAssetHash(content []byte, relativePath string) (string, error) {
	if !validAssetRelativePath(relativePath) || len(content) > maxVersionAPIAssetSize {
		return "", errVersionAPIWrite
	}
	ext := strings.TrimPrefix(path.Ext(relativePath), ".")
	encoded := base64.StdEncoding.EncodeToString(content)
	sum := blake3.Sum256([]byte(encoded + ext))
	hexDigest := hex.EncodeToString(sum[:])
	if len(hexDigest) < 32 {
		return "", errVersionAPIWrite
	}
	return hexDigest[:32], nil
}

func validAssetRelativePath(relative string) bool {
	if relative == "" || len(relative) > 1024 || strings.HasPrefix(relative, "/") ||
		strings.ContainsAny(relative, "\\\x00\r\n") || path.Clean(relative) != relative ||
		relative == "." || strings.HasPrefix(relative, "../") || relative == ".." {
		return false
	}
	for _, part := range strings.Split(relative, "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}

func validateVersionAPICreateRequest(req WorkerVersionAPICreateRequest) error {
	if !stageAccount.MatchString(req.AccountID) || !versionAPIHex32.MatchString(req.WorkerID) ||
		!stageWorker.MatchString(req.WorkerName) || !workerVersionTag.MatchString(req.Tag) ||
		!workerVersionMessage.MatchString(req.Message) || !versionAPIDate.MatchString(req.CompatibilityDate) ||
		len(req.Modules) == 0 || len(req.Modules) > maxVersionAPIModules ||
		!validVersionAPIModuleName(req.MainModule) {
		return errVersionAPIWrite
	}
	if len(req.CompatibilityFlags) > 32 {
		return errVersionAPIWrite
	}
	flags := map[string]bool{}
	for _, flag := range req.CompatibilityFlags {
		if !versionAPIFlag.MatchString(flag) || flags[flag] {
			return errVersionAPIWrite
		}
		flags[flag] = true
	}
	moduleNames := map[string]bool{}
	totalModuleBytes := 0
	mainFound := false
	for _, module := range req.Modules {
		if !validVersionAPIModuleName(module.Name) || moduleNames[module.Name] ||
			!versionAPIModuleTypes[module.ContentType] || len(module.Content) == 0 ||
			len(module.Content) > maxVersionAPIBody {
			return errVersionAPIWrite
		}
		moduleNames[module.Name] = true
		if module.Name == req.MainModule {
			mainFound = true
		}
		totalModuleBytes += len(module.Content)
		if totalModuleBytes > maxVersionAPIBody {
			return errVersionAPIWrite
		}
	}
	if !mainFound {
		return errVersionAPIWrite
	}
	bindingNames := map[string]bool{}
	for _, binding := range req.Bindings {
		if !validVersionAPIBindingName(binding.Name) || bindingNames[binding.Name] {
			return errVersionAPIWrite
		}
		bindingNames[binding.Name] = true
		switch binding.Type {
		case "plain_text":
			if len(binding.Text) > 64<<10 {
				return errVersionAPIWrite
			}
		case "inherit":
			// Name-only secret inheritance.
		case "d1":
			if !versionAPIUUID.MatchString(binding.DatabaseID) {
				return errVersionAPIWrite
			}
		case "service":
			if !versionAPIService.MatchString(binding.Service) {
				return errVersionAPIWrite
			}
		case "assets":
			// Name-only static-assets binding.
		default:
			return errVersionAPIWrite
		}
	}
	if req.Assets != nil {
		cfg := req.Assets.Config
		if cfg.BasePath != "/" || !versionAPIHTMLHandling[cfg.HTMLHandling] || !versionAPINotFound[cfg.NotFoundHandling] ||
			len(req.Assets.Files) == 0 || len(req.Assets.Files) > maxVersionAPIAssets {
			return errVersionAPIWrite
		}
		seen := map[string]bool{}
		total := 0
		for _, file := range req.Assets.Files {
			if !validAssetRelativePath(file.Path) || seen[file.Path] || len(file.Content) > maxVersionAPIAssetSize {
				return errVersionAPIWrite
			}
			seen[file.Path] = true
			total += len(file.Content)
			if total > maxVersionAPITotalAssets {
				return errVersionAPIWrite
			}
		}
	}
	return nil
}

func versionAPIBindingsJSON(bindings []WorkerVersionAPIBinding) []map[string]any {
	out := make([]map[string]any, 0, len(bindings))
	for _, binding := range bindings {
		item := map[string]any{"type": binding.Type, "name": binding.Name}
		switch binding.Type {
		case "plain_text":
			item["text"] = binding.Text
		case "d1":
			item["database_id"] = binding.DatabaseID
		case "service":
			item["service"] = binding.Service
		}
		out = append(out, item)
	}
	return out
}

func (w *VersionAPIWriter) endpoint(path string, query url.Values) (string, error) {
	origin := w.origin
	if origin == "" {
		origin = cloudflareAPIOrigin
	}
	base, err := url.Parse(origin)
	if err != nil || base.Host == "" || (base.Scheme != "https" && base.Scheme != "http") ||
		!strings.HasPrefix(path, "/") || strings.ContainsAny(path, "?#") {
		return "", errVersionAPIWrite
	}
	u, err := url.Parse(origin + path)
	if err != nil || u.User != nil || u.Host != base.Host || u.Scheme != base.Scheme ||
		(base.Path != "" && !strings.HasPrefix(u.Path, strings.TrimSuffix(base.Path, "/")+"/")) {
		return "", errVersionAPIWrite
	}
	u.RawQuery = query.Encode()
	return u.String(), nil
}

func (w *VersionAPIWriter) sendJSON(ctx context.Context, method, endpoint, token string, body []byte, accepted ...int) ([]byte, error) {
	if w == nil || w.client == nil || !validAPIToken(token) || ctx == nil || ctx.Err() != nil {
		return nil, errVersionAPIWrite
	}
	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return nil, errVersionAPIWrite
	}
	req.GetBody = nil
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	return w.do(req, accepted...)
}

func (w *VersionAPIWriter) sendMultipart(ctx context.Context, endpoint, token string, parts map[string]string, accepted ...int) ([]byte, error) {
	if w == nil || w.client == nil || !validAPIToken(token) || ctx == nil || ctx.Err() != nil || len(parts) == 0 {
		return nil, errVersionAPIWrite
	}
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	names := make([]string, 0, len(parts))
	for name := range parts {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := writer.WriteField(name, parts[name]); err != nil {
			return nil, errVersionAPIWrite
		}
	}
	if err := writer.Close(); err != nil {
		return nil, errVersionAPIWrite
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return nil, errVersionAPIWrite
	}
	req.GetBody = nil
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	return w.do(req, accepted...)
}

func (w *VersionAPIWriter) do(req *http.Request, accepted ...int) ([]byte, error) {
	resp, err := w.client.Do(req)
	if err != nil {
		return nil, errVersionAPIWrite
	}
	defer resp.Body.Close()
	ok := false
	for _, code := range accepted {
		if resp.StatusCode == code {
			ok = true
			break
		}
	}
	if !ok {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		return nil, errVersionAPIWrite
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxVersionAPIBody+1))
	if err != nil || len(data) > maxVersionAPIBody {
		return nil, errVersionAPIWrite
	}
	return data, nil
}

func parseAPISuccessResult(raw []byte, dst any) error {
	var envelope struct {
		Success bool            `json:"success"`
		Result  json.RawMessage `json:"result"`
	}
	if json.Unmarshal(raw, &envelope) != nil || !envelope.Success || len(envelope.Result) == 0 ||
		string(envelope.Result) == "null" {
		return errVersionAPIWrite
	}
	if dst != nil && json.Unmarshal(envelope.Result, dst) != nil {
		return errVersionAPIWrite
	}
	return nil
}

// CreateWorkerVersion uploads static assets (when present) and creates exactly
// one inactive Worker version. beforeSend is invoked once synchronously before
// the first provider request and must be the host's execution fence. The
// returned version ID comes only from the provider response.
func (w *VersionAPIWriter) CreateWorkerVersion(ctx context.Context, token string, req WorkerVersionAPICreateRequest, beforeSend func(context.Context) error) (string, error) {
	if ctx == nil || beforeSend == nil || !validAPIToken(token) || validateVersionAPICreateRequest(req) != nil {
		return "", errVersionAPIWrite
	}
	var completionJWT string
	var manifest map[string]map[string]any
	assetBytes := map[string][]byte{}
	if req.Assets != nil {
		manifest = make(map[string]map[string]any, len(req.Assets.Files))
		for _, file := range req.Assets.Files {
			hash, err := StaticAssetHash(file.Content, file.Path)
			if err != nil {
				return "", errVersionAPIWrite
			}
			key := "/" + file.Path
			if _, exists := manifest[key]; exists {
				return "", errVersionAPIWrite
			}
			manifest[key] = map[string]any{"hash": hash, "size": len(file.Content)}
			if previous, exists := assetBytes[hash]; exists && !bytes.Equal(previous, file.Content) {
				return "", errVersionAPIWrite
			}
			assetBytes[hash] = file.Content
		}
	}
	versionBodyObject := map[string]any{
		"main_module":        req.MainModule,
		"modules":            versionAPIModulesJSON(req.Modules),
		"bindings":           versionAPIBindingsJSON(req.Bindings),
		"annotations":        map[string]string{"workers/tag": req.Tag, "workers/message": req.Message},
		"compatibility_date": req.CompatibilityDate,
	}
	if len(req.CompatibilityFlags) > 0 {
		versionBodyObject["compatibility_flags"] = req.CompatibilityFlags
	}
	versionBody, err := json.Marshal(versionBodyObject)
	if err != nil || len(versionBody) > maxVersionAPIBody {
		return "", errVersionAPIWrite
	}
	if manifest != nil {
		sessionEndpoint, err := w.endpoint("/accounts/"+req.AccountID+"/workers/scripts/"+req.WorkerName+"/assets-upload-session", nil)
		if err != nil {
			return "", errVersionAPIWrite
		}
		sessionBody, err := json.Marshal(map[string]any{"manifest": manifest})
		if err != nil {
			return "", errVersionAPIWrite
		}
		if err := beforeSend(ctx); err != nil {
			return "", err
		}
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		sessionRaw, err := w.sendJSON(ctx, http.MethodPost, sessionEndpoint, token, sessionBody, http.StatusOK)
		if err != nil {
			return "", errVersionAPIWrite
		}
		var session struct {
			JWT     *string    `json:"jwt"`
			Buckets [][]string `json:"buckets"`
		}
		if parseAPISuccessResult(sessionRaw, &session) != nil || session.JWT == nil ||
			!validAPIToken(*session.JWT) || session.Buckets == nil || len(session.Buckets) > maxVersionAPIBuckets {
			return "", errVersionAPIWrite
		}
		uploadJWT := *session.JWT
		if len(session.Buckets) == 0 {
			completionJWT = uploadJWT
		} else {
			seenHashes := map[string]bool{}
			for _, bucket := range session.Buckets {
				if len(bucket) == 0 || len(bucket) > 1000 {
					return "", errVersionAPIWrite
				}
				for _, hash := range bucket {
					if !versionAPIAssetHash.MatchString(hash) || seenHashes[hash] {
						return "", errVersionAPIWrite
					}
					if _, ok := assetBytes[hash]; !ok {
						return "", errVersionAPIWrite
					}
					seenHashes[hash] = true
				}
			}
			uploadEndpoint, err := w.endpoint("/accounts/"+req.AccountID+"/workers/assets/upload", url.Values{"base64": {"true"}})
			if err != nil {
				return "", errVersionAPIWrite
			}
			for i, bucket := range session.Buckets {
				parts := make(map[string]string, len(bucket))
				for _, hash := range bucket {
					parts[hash] = base64.StdEncoding.EncodeToString(assetBytes[hash])
				}
				final := i == len(session.Buckets)-1
				expected := http.StatusAccepted
				if final {
					expected = http.StatusCreated
				}
				raw, err := w.sendMultipart(ctx, uploadEndpoint, uploadJWT, parts, expected)
				if err != nil {
					return "", errVersionAPIWrite
				}
				var uploaded struct {
					JWT *string `json:"jwt"`
				}
				if parseAPISuccessResult(raw, &uploaded) != nil {
					return "", errVersionAPIWrite
				}
				if final {
					if uploaded.JWT == nil || !validAPIToken(*uploaded.JWT) {
						return "", errVersionAPIWrite
					}
					completionJWT = *uploaded.JWT
				} else if uploaded.JWT != nil && *uploaded.JWT != "" {
					return "", errVersionAPIWrite
				}
			}
		}
		var bodyObject map[string]any
		if json.Unmarshal(versionBody, &bodyObject) != nil {
			return "", errVersionAPIWrite
		}
		bodyObject["assets"] = map[string]any{
			"jwt": completionJWT,
			"config": map[string]any{
				"base_path":          req.Assets.Config.BasePath,
				"html_handling":      req.Assets.Config.HTMLHandling,
				"not_found_handling": req.Assets.Config.NotFoundHandling,
				"run_worker_first":   req.Assets.Config.RunWorkerFirst,
			},
		}
		versionBody, err = json.Marshal(bodyObject)
		if err != nil || len(versionBody) > maxVersionAPIBody {
			return "", errVersionAPIWrite
		}
	} else if err := beforeSend(ctx); err != nil {
		return "", err
	}
	versionEndpoint, err := w.endpoint(fmt.Sprintf(versionAPICreateVersion, req.AccountID, req.WorkerID), nil)
	if err != nil {
		return "", errVersionAPIWrite
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	raw, err := w.sendJSON(ctx, http.MethodPost, versionEndpoint, token, versionBody, http.StatusOK)
	if err != nil {
		return "", errVersionAPIWrite
	}
	var created struct {
		ID string `json:"id"`
	}
	if parseAPISuccessResult(raw, &created) != nil || !versionAPIUUID.MatchString(created.ID) {
		return "", errVersionAPIWrite
	}
	return created.ID, nil
}

func versionAPIModulesJSON(modules []WorkerVersionAPIModule) []map[string]any {
	out := make([]map[string]any, 0, len(modules))
	for _, module := range modules {
		out = append(out, map[string]any{
			"name": module.Name, "content_type": module.ContentType,
			"content_base64": base64.StdEncoding.EncodeToString(module.Content),
		})
	}
	return out
}

// CreateWorkerDeployment routes 100% of traffic to exactly one already-created
// version. beforeSend is invoked once synchronously before the request.
func (w *VersionAPIWriter) CreateWorkerDeployment(ctx context.Context, token, accountID, workerName, versionID string, beforeSend func(context.Context) error) (string, error) {
	if ctx == nil || beforeSend == nil || !validAPIToken(token) || !stageAccount.MatchString(accountID) ||
		!stageWorker.MatchString(workerName) || !versionAPIUUID.MatchString(versionID) {
		return "", errVersionAPIWrite
	}
	body, err := json.Marshal(map[string]any{
		"strategy": "percentage",
		"versions": []map[string]any{{"version_id": versionID, "percentage": 100}},
	})
	if err != nil {
		return "", errVersionAPIWrite
	}
	endpoint, err := w.endpoint("/accounts/"+accountID+"/workers/scripts/"+workerName+"/deployments", nil)
	if err != nil {
		return "", errVersionAPIWrite
	}
	if err := beforeSend(ctx); err != nil {
		return "", err
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	raw, err := w.sendJSON(ctx, http.MethodPost, endpoint, token, body, http.StatusOK)
	if err != nil {
		return "", errVersionAPIWrite
	}
	var result struct {
		ID       string `json:"id"`
		Strategy string `json:"strategy"`
		Versions []struct {
			VersionID  string  `json:"version_id"`
			Percentage float64 `json:"percentage"`
		} `json:"versions"`
	}
	if parseAPISuccessResult(raw, &result) != nil || !versionAPIUUID.MatchString(result.ID) ||
		result.Strategy != "percentage" || len(result.Versions) != 1 ||
		result.Versions[0].VersionID != versionID || result.Versions[0].Percentage != 100 {
		return "", errVersionAPIWrite
	}
	return result.ID, nil
}
