package cloudflare

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func artifactObserverFixture(t *testing.T, scenario string) *VersionRESTObserver {
	t.Helper()
	deployments := 0
	o, err := newVersionRESTObserver("fixture", metadataTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Host != "api.cloudflare.com" || !strings.Contains(r.URL.Path, mockTimerArtifactAccount+"/workers/") ||
			!strings.Contains(r.URL.Path, mockTimerArtifactRehearsal) {
			t.Fatal("unexpected target or effect")
		}
		switch {
		case strings.HasSuffix(r.URL.Path, "/deployments"):
			deployments++
			dep := depFixture
			if scenario == "drift" && deployments > 1 {
				dep = newFixture
			}
			return response(200, "{\"success\":true,\"result\":{\"deployments\":[{\"id\":\""+dep+"\",\"versions\":[{\"version_id\":\""+prevFixture+"\",\"percentage\":100}]}]}}"), nil
		case strings.HasSuffix(r.URL.Path, "/versions"):
			return response(200, "{\"success\":true,\"result\":{\"items\":[{\"id\":\""+newFixture+"\"},{\"id\":\""+prevFixture+"\"}]}}"), nil
		case strings.HasSuffix(r.URL.Path, "/versions/"+newFixture):
			if r.URL.Query().Get("include") != "modules" {
				t.Fatal("missing module request")
			}
			id, name, encoded := newFixture, "index.js", "YWJj"
			if scenario == "wrong-id" {
				id = prevFixture
			}
			if scenario == "unsafe-name" {
				name = "../index.js"
			}
			if scenario == "invalid-base64" {
				encoded = "%%"
			}
			entry := "{\"name\":\"" + name + "\",\"content_type\":\"application/javascript+module\",\"content_base64\":\"" + encoded + "\"}"
			if scenario == "duplicate" {
				entry += "," + entry
			}
			assets := `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":true},"jwt":"fixture-jwt-token"}`
			switch scenario {
			case "missing-assets":
				assets = ""
			case "missing-assets-config":
				assets = `,"assets":{"jwt":"fixture-jwt-token"}`
			case "wrong-base-path":
				assets = `,"assets":{"config":{"base_path":"/docs/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":true}}`
			case "unknown-html-handling":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"unsafe","not_found_handling":"single-page-application","run_worker_first":true}}`
			case "unknown-not-found-handling":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"unsafe","run_worker_first":true}}`
			case "array-run-worker-first":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":["/*"]}}`
			case "null-run-worker-first":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":null}}`
			case "empty-jwt":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":true},"jwt":""}`
			case "malformed-jwt":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":true},"jwt":123}`
			case "no-jwt":
				assets = `,"assets":{"config":{"base_path":"/","html_handling":"none","not_found_handling":"single-page-application","run_worker_first":true}}`
			}
			return response(200, "{\"success\":true,\"result\":{\"id\":\""+id+"\",\"main_module\":\"index.js\",\"annotations\":{\"workers/tag\":\"kc-fixture1\",\"workers/message\":\"cafebabe1234 artifacts:abcdef123456\"}"+assets+",\"modules\":["+entry+"]}}"), nil
		default:
			t.Fatal("unexpected endpoint")
			return nil, nil
		}
	}))
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestMockTimerArtifactReadsExactVersionCodeWithoutFullProof(t *testing.T) {
	o := artifactObserverFixture(t, "")
	v, err := o.ObserveMockTimerArtifact(context.Background(), mockTimerArtifactRehearsal, newFixture)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("abc"))
	want := []WorkerModuleEvidence{{"index.js", "application/javascript+module", 3, hex.EncodeToString(sum[:])}}
	if v.VersionID != newFixture || v.ActiveVersionID != prevFixture || !MatchOriginalWorkerModules(v, want) ||
		v.Tag != "kc-fixture1" || v.Message != "cafebabe1234 artifacts:abcdef123456" ||
		!v.TagPresent || !v.MessagePresent ||
		!v.StaticAssetConfigPresent || v.StaticAssetConfig != (WorkerStaticAssetConfigEvidence{
		BasePath: "/", HTMLHandling: "none", NotFoundHandling: "single-page-application", RunWorkerFirst: true}) ||
		!v.AssetsUploadTokenPresent ||
		v.ProviderToArtifactBindingVerified || v.StaticAssetInventoryVerified || v.FullConfigVerified {
		t.Fatalf("unexpected evidence: %+v", v)
	}
	if strings.Contains(fmt.Sprintf("%+v", v), "fixture-jwt-token") {
		t.Fatal("asset upload token retained in evidence")
	}
	noJWT, err := artifactObserverFixture(t, "no-jwt").ObserveMockTimerArtifact(context.Background(), mockTimerArtifactRehearsal, newFixture)
	if err != nil || !noJWT.StaticAssetConfigPresent || noJWT.AssetsUploadTokenPresent ||
		noJWT.ProviderToArtifactBindingVerified || noJWT.StaticAssetInventoryVerified || noJWT.FullConfigVerified {
		t.Fatalf("unexpected no-jwt evidence: %+v %v", noJWT, err)
	}
	want[0].SHA256 = strings.Repeat("0", 64)
	if MatchOriginalWorkerModules(v, want) {
		t.Fatal("accepted changed bytes")
	}
}
func TestMockTimerArtifactRejectsDriftMalformedAndUnboundTargets(t *testing.T) {
	for _, scenario := range []string{"drift", "wrong-id", "unsafe-name", "invalid-base64", "duplicate",
		"missing-assets", "missing-assets-config", "wrong-base-path", "unknown-html-handling",
		"unknown-not-found-handling", "array-run-worker-first", "null-run-worker-first",
		"empty-jwt", "malformed-jwt"} {
		t.Run(scenario, func(t *testing.T) {
			if _, err := artifactObserverFixture(t, scenario).ObserveMockTimerArtifact(context.Background(), mockTimerArtifactRehearsal, newFixture); err == nil {
				t.Fatal("accepted invalid evidence")
			}
		})
	}
	for _, worker := range []string{"unreviewed-worker", "mocktimer-members-rehearsal"} {
		if _, err := artifactObserverFixture(t, "").ObserveMockTimerArtifact(context.Background(), worker, newFixture); err == nil {
			t.Fatalf("accepted unreviewed worker %q", worker)
		}
	}
}
