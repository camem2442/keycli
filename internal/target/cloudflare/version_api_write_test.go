package cloudflare

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"strings"
	"sync"
	"testing"
)

const versionWriterTestToken = "fixture-token"
const versionWriterTestWorkerID = "3edd0e2ad86c43aa9a258cf9c897b3e9"

func versionWriterRequest(assets *WorkerVersionAPIAssets) WorkerVersionAPICreateRequest {
	return WorkerVersionAPICreateRequest{
		AccountID: accountFixture, WorkerID: versionWriterTestWorkerID, WorkerName: "mocktimer-members-production",
		Tag: "abcdef123456", Message: "abcdef123456 artifacts:123456abcdef",
		CompatibilityDate: "2025-01-03",
		MainModule:        "index.js",
		Modules: []WorkerVersionAPIModule{
			{Name: "index.js", ContentType: "application/javascript+module", Content: []byte("export default {fetch(){}}")},
			{Name: "_headers", ContentType: "text/plain", Content: []byte("/assets/*\n  Cache-Control: max-age=31536000\n")},
		},
		Bindings: []WorkerVersionAPIBinding{
			{Type: "plain_text", Name: "ENVIRONMENT", Text: "production"},
			{Type: "inherit", Name: "CLERK_SECRET_KEY"},
			{Type: "d1", Name: "DB", DatabaseID: "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"},
			{Type: "service", Name: "LEGACY_SHARES", Service: "mocktimer-legacy-shares"},
			{Type: "assets", Name: "ASSETS"},
		},
		Assets: assets,
	}
}

func decodeVersionBody(t *testing.T, r *http.Request) map[string]any {
	t.Helper()
	if r.Method != http.MethodPost || r.Header.Get("Content-Type") != "application/json" ||
		r.Header.Get("Authorization") != "Bearer "+versionWriterTestToken {
		t.Fatalf("unexpected version request headers: %s %s", r.Method, r.Header.Get("Authorization"))
	}
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	return body
}

func TestVersionAPIWriterCreateWithoutAssets(t *testing.T) {
	var guardCalls, requests int
	var body map[string]any
	writer, err := newVersionRESTWriterAt(metadataTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Path != "/client/v4/accounts/"+accountFixture+"/workers/workers/"+versionWriterTestWorkerID+"/versions" {
			t.Fatalf("unexpected URL: %s", r.URL.String())
		}
		body = decodeVersionBody(t, r)
		return response(200, `{"success":true,"result":{"id":"`+newFixture+`"}}`), nil
	}), "https://api.cloudflare.com/client/v4")
	if err != nil {
		t.Fatal(err)
	}
	req := versionWriterRequest(nil)
	id, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error {
		guardCalls++
		if requests != 0 {
			t.Fatal("guard ran after provider request")
		}
		return nil
	})
	if err != nil || id != newFixture || guardCalls != 1 || requests != 1 {
		t.Fatalf("create: id=%s err=%v guard=%d requests=%d", id, err, guardCalls, requests)
	}
	if body["main_module"] != "index.js" || body["compatibility_date"] != "2025-01-03" {
		t.Fatalf("body: %v", body)
	}
	if _, ok := body["compatibility_flags"]; ok {
		t.Fatalf("empty compatibility_flags must be omitted: %v", body)
	}
	annotations, ok := body["annotations"].(map[string]any)
	if !ok || annotations["workers/tag"] != req.Tag || annotations["workers/message"] != req.Message {
		t.Fatalf("annotations: %v", body["annotations"])
	}
	modules, ok := body["modules"].([]any)
	if !ok || len(modules) != 2 {
		t.Fatalf("modules: %v", body["modules"])
	}
	first := modules[0].(map[string]any)
	if first["name"] != "index.js" || first["content_type"] != "application/javascript+module" {
		t.Fatalf("module: %v", first)
	}
	if decoded, err := base64.StdEncoding.DecodeString(first["content_base64"].(string)); err != nil || string(decoded) != string(req.Modules[0].Content) {
		t.Fatalf("module content: %v %v", decoded, err)
	}
	bindings, ok := body["bindings"].([]any)
	if !ok || len(bindings) != 5 {
		t.Fatalf("bindings: %v", body["bindings"])
	}
	if _, ok := body["assets"]; ok {
		t.Fatalf("unexpected assets: %v", body["assets"])
	}
	// Binding shapes must match the documented version API.
	if b := bindings[1].(map[string]any); b["type"] != "inherit" || b["name"] != "CLERK_SECRET_KEY" || len(b) != 2 {
		t.Fatalf("inherit binding: %v", b)
	}
	if b := bindings[2].(map[string]any); b["type"] != "d1" || b["database_id"] != "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa" {
		t.Fatalf("d1 binding: %v", b)
	}
	if b := bindings[4].(map[string]any); b["type"] != "assets" || b["name"] != "ASSETS" || len(b) != 2 {
		t.Fatalf("assets binding: %v", b)
	}
}

func TestVersionAPIWriterCreateWithAssetsUploadsBuckets(t *testing.T) {
	files := []WorkerVersionAPIAssetFile{
		{Path: "index.html", Content: []byte("<!doctype html>")},
		{Path: "assets/app.js", Content: []byte("console.log('ok')")},
	}
	hashA, err := StaticAssetHash(files[0].Content, files[0].Path)
	if err != nil {
		t.Fatal(err)
	}
	hashB, err := StaticAssetHash(files[1].Content, files[1].Path)
	if err != nil {
		t.Fatal(err)
	}
	if hashA == hashB {
		t.Fatal("fixture hashes collided")
	}
	// Confirm the extension participates in the Wrangler-compatible hash.
	hashNoExt, _ := StaticAssetHash(files[0].Content, "index")
	if hashNoExt == hashA {
		t.Fatal("extension must affect asset hash")
	}

	var guardCalls, requests int
	var mu sync.Mutex
	var uploaded []string
	var uploadPaths []string
	var versionBody map[string]any
	writer, err := newVersionRESTWriterAt(metadataTransport(func(r *http.Request) (*http.Response, error) {
		mu.Lock()
		requests++
		n := requests
		mu.Unlock()
		switch {
		case strings.HasSuffix(r.URL.Path, "/assets-upload-session"):
			if r.URL.Path != "/client/v4/accounts/"+accountFixture+"/workers/scripts/mocktimer-members-production/assets-upload-session" ||
				r.Header.Get("Authorization") != "Bearer "+versionWriterTestToken {
				t.Fatalf("session request: %s %s", r.URL.String(), r.Header.Get("Authorization"))
			}
			var session struct {
				Manifest map[string]struct {
					Hash string `json:"hash"`
					Size int    `json:"size"`
				} `json:"manifest"`
			}
			if err := json.NewDecoder(r.Body).Decode(&session); err != nil {
				t.Fatal(err)
			}
			if len(session.Manifest) != 2 || session.Manifest["/index.html"].Hash != hashA ||
				session.Manifest["/assets/app.js"].Hash != hashB ||
				session.Manifest["/index.html"].Size != len(files[0].Content) {
				t.Fatalf("manifest: %+v", session.Manifest)
			}
			return response(200, `{"success":true,"result":{"jwt":"upload-jwt","buckets":[["`+hashA+`"],["`+hashB+`"]]}}`), nil
		case strings.HasSuffix(r.URL.Path, "/assets/upload"):
			if r.URL.Path != "/client/v4/accounts/"+accountFixture+"/workers/assets/upload" ||
				r.URL.Query().Get("base64") != "true" ||
				r.Header.Get("Authorization") != "Bearer upload-jwt" {
				t.Fatalf("upload request: %s auth=%s", r.URL.String(), r.Header.Get("Authorization"))
			}
			mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err != nil || mediaType != "multipart/form-data" {
				t.Fatalf("upload content type: %s %v", r.Header.Get("Content-Type"), err)
			}
			reader := multipart.NewReader(r.Body, params["boundary"])
			form, err := reader.ReadForm(1 << 20)
			if err != nil {
				t.Fatal(err)
			}
			for name, values := range form.Value {
				if len(values) != 1 {
					t.Fatalf("upload field %s: %v", name, values)
				}
				decoded, err := base64.StdEncoding.DecodeString(values[0])
				if err != nil {
					t.Fatal(err)
				}
				uploaded = append(uploaded, name+":"+string(decoded))
			}
			uploadPaths = append(uploadPaths, r.URL.Path)
			if n == 2 {
				return response(202, `{"success":true,"result":{}}`), nil
			}
			if n != 3 {
				t.Fatalf("unexpected upload order %d", n)
			}
			return response(201, `{"success":true,"result":{"jwt":"completion-jwt"}}`), nil
		case strings.HasSuffix(r.URL.Path, "/versions"):
			versionBody = decodeVersionBody(t, r)
			return response(200, `{"success":true,"result":{"id":"`+newFixture+`"}}`), nil
		default:
			t.Fatalf("unplanned URL: %s", r.URL.String())
			return nil, nil
		}
	}), "https://api.cloudflare.com/client/v4")
	if err != nil {
		t.Fatal(err)
	}
	req := versionWriterRequest(&WorkerVersionAPIAssets{
		Config: WorkerVersionAPIAssetsConfig{
			BasePath: "/", HTMLHandling: "none", NotFoundHandling: "404-page", RunWorkerFirst: true,
		},
		Files: files,
	})
	id, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error {
		guardCalls++
		if requests != 0 {
			t.Fatal("guard ran after first provider request")
		}
		return nil
	})
	if err != nil || id != newFixture || guardCalls != 1 || requests != 4 {
		t.Fatalf("create with assets: id=%s err=%v guard=%d requests=%d", id, err, guardCalls, requests)
	}
	if len(uploaded) != 2 || len(uploadPaths) != 2 {
		t.Fatalf("uploaded: %v paths=%v", uploaded, uploadPaths)
	}
	assets := versionBody["assets"].(map[string]any)
	if assets["jwt"] != "completion-jwt" {
		t.Fatalf("assets jwt: %v", assets)
	}
	config := assets["config"].(map[string]any)
	if config["base_path"] != "/" || config["html_handling"] != "none" ||
		config["not_found_handling"] != "404-page" || config["run_worker_first"] != true {
		t.Fatalf("assets config: %v", config)
	}
}

func TestVersionAPIWriterEmptyBucketsUseSessionJWT(t *testing.T) {
	requests := 0
	writer, _ := newVersionRESTWriterAt(metadataTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if strings.HasSuffix(r.URL.Path, "/assets-upload-session") {
			return response(200, `{"success":true,"result":{"jwt":"session-completion","buckets":[]}}`), nil
		}
		body := decodeVersionBody(t, r)
		if body["assets"].(map[string]any)["jwt"] != "session-completion" {
			t.Fatalf("assets: %v", body["assets"])
		}
		return response(200, `{"success":true,"result":{"id":"`+newFixture+`"}}`), nil
	}), "https://api.cloudflare.com/client/v4")
	req := versionWriterRequest(&WorkerVersionAPIAssets{
		Config: WorkerVersionAPIAssetsConfig{BasePath: "/", HTMLHandling: "none", NotFoundHandling: "404-page"},
		Files:  []WorkerVersionAPIAssetFile{{Path: "index.html", Content: []byte("<p>hi</p>")}},
	})
	if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if requests != 2 {
		t.Fatalf("requests=%d", requests)
	}
}

func TestVersionAPIWriterGuardAndProviderFailuresAreSingleAttempt(t *testing.T) {
	// Guard rejection must prevent every provider request.
	requests := 0
	writer, _ := newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) {
		requests++
		return response(200, `{"success":true,"result":{"id":"`+newFixture+`"}}`), nil
	}), "https://api.cloudflare.com/client/v4")
	req := versionWriterRequest(nil)
	if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error {
		return io.ErrClosedPipe
	}); err == nil || requests != 0 {
		t.Fatalf("guard rejection: err=%v requests=%d", err, requests)
	}
	if _, err := writer.CreateWorkerDeployment(context.Background(), versionWriterTestToken, accountFixture,
		"mocktimer-members-production", newFixture, func(context.Context) error { return io.ErrClosedPipe }); err == nil || requests != 0 {
		t.Fatalf("deployment guard rejection: err=%v requests=%d", err, requests)
	}

	// Provider error, redirect and malformed responses must fail without retry.
	replies := []struct {
		status int
		body   string
	}{
		{403, `{"success":false,"errors":[{"code":10000}]}`},
		{302, `{}`},
		{200, `{"success":true,"result":{"id":"not-a-uuid"}}`},
		{200, `{"success":false,"result":{"id":"` + newFixture + `"}}`},
	}
	for _, reply := range replies {
		requests = 0
		writer, _ = newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) {
			requests++
			return response(reply.status, reply.body), nil
		}), "https://api.cloudflare.com/client/v4")
		if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error { return nil }); err == nil || requests != 1 {
			t.Fatalf("reply %d %s: err=%v requests=%d", reply.status, reply.body, err, requests)
		}
	}

	// Asset upload failure must not create the version.
	requests = 0
	writer, _ = newVersionRESTWriterAt(metadataTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if strings.HasSuffix(r.URL.Path, "/assets-upload-session") {
			return response(200, `{"success":true,"result":{"jwt":"upload-jwt","buckets":[["`+
				mustStaticHash(t, "index.html", "<p>hi</p>")+`"]]}}`), nil
		}
		if strings.HasSuffix(r.URL.Path, "/assets/upload") {
			return response(403, `{"success":false}`), nil
		}
		t.Fatal("version create must not run after failed upload")
		return nil, nil
	}), "https://api.cloudflare.com/client/v4")
	withAssets := versionWriterRequest(&WorkerVersionAPIAssets{
		Config: WorkerVersionAPIAssetsConfig{BasePath: "/", HTMLHandling: "none", NotFoundHandling: "404-page"},
		Files:  []WorkerVersionAPIAssetFile{{Path: "index.html", Content: []byte("<p>hi</p>")}},
	})
	if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, withAssets, func(context.Context) error { return nil }); err == nil || requests != 2 {
		t.Fatalf("asset failure: err=%v requests=%d", err, requests)
	}
}

func mustStaticHash(t *testing.T, name, content string) string {
	t.Helper()
	hash, err := StaticAssetHash([]byte(content), name)
	if err != nil {
		t.Fatal(err)
	}
	return hash
}

func TestVersionAPIWriterDeploymentExactTraffic(t *testing.T) {
	requests := 0
	var body map[string]any
	writer, _ := newVersionRESTWriterAt(metadataTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		if r.URL.Path != "/client/v4/accounts/"+accountFixture+"/workers/scripts/mocktimer-members-production/deployments" ||
			r.Method != http.MethodPost || r.Header.Get("Authorization") != "Bearer "+versionWriterTestToken {
			t.Fatalf("deployment request: %s %s", r.URL.String(), r.Method)
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return response(200, `{"success":true,"result":{"id":"`+depFixture+`","strategy":"percentage","versions":[{"version_id":"`+
			newFixture+`","percentage":100}]}}`), nil
	}), "https://api.cloudflare.com/client/v4")
	guardCalls := 0
	id, err := writer.CreateWorkerDeployment(context.Background(), versionWriterTestToken, accountFixture,
		"mocktimer-members-production", newFixture, func(context.Context) error {
			guardCalls++
			if requests != 0 {
				t.Fatal("deployment guard ran after request")
			}
			return nil
		})
	if err != nil || id != depFixture || guardCalls != 1 || requests != 1 {
		t.Fatalf("deploy: id=%s err=%v guard=%d requests=%d", id, err, guardCalls, requests)
	}
	if body["strategy"] != "percentage" {
		t.Fatalf("body: %v", body)
	}
	versions := body["versions"].([]any)
	if len(versions) != 1 || versions[0].(map[string]any)["version_id"] != newFixture ||
		versions[0].(map[string]any)["percentage"] != float64(100) {
		t.Fatalf("versions: %v", versions)
	}

	for _, reply := range []string{
		`{"success":true,"result":{"id":"` + depFixture + `","strategy":"percentage","versions":[{"version_id":"` + newFixture + `","percentage":50}]}}`,
		`{"success":true,"result":{"id":"` + depFixture + `","strategy":"percentage","versions":[{"version_id":"` + prevFixture + `","percentage":100}]}}`,
		`{"success":true,"result":{"id":"` + depFixture + `","strategy":"percentage","versions":[{"version_id":"` + newFixture + `","percentage":100},{"version_id":"` + prevFixture + `","percentage":0}]}}`,
		`{"success":true,"result":{"id":"bad","strategy":"percentage","versions":[{"version_id":"` + newFixture + `","percentage":100}]}}`,
	} {
		requests = 0
		writer, _ = newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) {
			requests++
			return response(200, reply), nil
		}), "https://api.cloudflare.com/client/v4")
		if _, err := writer.CreateWorkerDeployment(context.Background(), versionWriterTestToken, accountFixture,
			"mocktimer-members-production", newFixture, func(context.Context) error { return nil }); err == nil || requests != 1 {
			t.Fatalf("accepted deployment reply %s: err=%v requests=%d", reply, err, requests)
		}
	}
}

func TestVersionAPIWriterRejectsUnsupportedRequestShapes(t *testing.T) {
	writer, err := newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("invalid request reached provider")
		return nil, nil
	}), "https://api.cloudflare.com/client/v4")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) { return nil, nil }), "https://user:pass@api.cloudflare.com"); err == nil {
		t.Fatal("accepted credentialed origin")
	}
	if _, err := newVersionRESTWriterAt(metadataTransport(func(*http.Request) (*http.Response, error) { return nil, nil }), "https://api.cloudflare.com/client/v4?x=1"); err == nil {
		t.Fatal("accepted query origin")
	}
	valid := versionWriterRequest(nil)
	cases := map[string]func(*WorkerVersionAPICreateRequest){
		"unsupported binding": func(r *WorkerVersionAPICreateRequest) {
			r.Bindings = append(r.Bindings, WorkerVersionAPIBinding{Type: "secret_text", Name: "TOKEN"})
		},
		"duplicate binding": func(r *WorkerVersionAPICreateRequest) {
			r.Bindings = append(r.Bindings, WorkerVersionAPIBinding{Type: "plain_text", Name: "ENVIRONMENT", Text: "x"})
		},
		"missing main module": func(r *WorkerVersionAPICreateRequest) { r.MainModule = "other.js" },
		"bad flag":            func(r *WorkerVersionAPICreateRequest) { r.CompatibilityFlags = []string{"Bad Flag"} },
		"bad asset path": func(r *WorkerVersionAPICreateRequest) {
			r.Assets = &WorkerVersionAPIAssets{Config: WorkerVersionAPIAssetsConfig{BasePath: "/", HTMLHandling: "none", NotFoundHandling: "404-page"},
				Files: []WorkerVersionAPIAssetFile{{Path: "../escape", Content: []byte("x")}}}
		},
		"bad assets config": func(r *WorkerVersionAPICreateRequest) {
			r.Assets = &WorkerVersionAPIAssets{Config: WorkerVersionAPIAssetsConfig{BasePath: "/sub", HTMLHandling: "none", NotFoundHandling: "404-page"},
				Files: []WorkerVersionAPIAssetFile{{Path: "index.html", Content: []byte("x")}}}
		},
	}
	for name, mutate := range cases {
		req := valid
		req.Bindings = append([]WorkerVersionAPIBinding(nil), valid.Bindings...)
		mutate(&req)
		if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, req, func(context.Context) error { return nil }); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	if _, err := writer.CreateWorkerVersion(context.Background(), "bad token", valid, func(context.Context) error { return nil }); err == nil {
		t.Fatal("accepted invalid token")
	}
	if _, err := writer.CreateWorkerVersion(context.Background(), versionWriterTestToken, valid, nil); err == nil {
		t.Fatal("accepted nil guard")
	}
}

func TestStaticAssetHashMatchesWranglerFormula(t *testing.T) {
	// Known vector computed independently with wrangler's blake3-wasm
	// hash(base64(contents)+extension).toString("hex").slice(0,32).
	content := []byte("<!doctype html>")
	hash, err := StaticAssetHash(content, "index.html")
	if err != nil || len(hash) != 32 {
		t.Fatalf("hash=%q err=%v", hash, err)
	}
	expected := "9a43f62b308ef20fc63d0b5eab6dbd1a"
	if err != nil || hash != expected {
		t.Fatalf("hash=%q expected=%q err=%v", hash, expected, err)
	}
	if _, err := StaticAssetHash(content, "/index.html"); err == nil {
		t.Fatal("accepted leading slash asset path")
	}
	if _, err := StaticAssetHash(content, "../index.html"); err == nil {
		t.Fatal("accepted traversal asset path")
	}
}
