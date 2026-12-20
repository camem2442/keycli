package cloudflare

import (
	"context"
	"net/http"
	"testing"
)

func TestMockTimerFixedReleaseReads(t *testing.T) {
	for _, mode := range []string{"stable", "split", "wrong-id", "missing-created"} {
		t.Run(mode, func(t *testing.T) {
			observer, err := newVersionRESTObserver("synthetic-reader", metadataTransport(func(r *http.Request) (*http.Response, error) {
				const path = "/client/v4/accounts/" + mockTimerArtifactAccount + "/workers/scripts/" + mockTimerArtifactProduction + "/deployments?page=1&per_page=1"
				if r.Method != "GET" || r.URL.Host != "api.cloudflare.com" || r.URL.RequestURI() != path {
					t.Fatal("outside production read scope")
				}
				id, percentage, created := depFixture, "100", "2020-01-01T00:00:00Z"
				if mode == "wrong-id" {
					id = "invalid"
				}
				if mode == "split" {
					percentage = "50"
				}
				if mode == "missing-created" {
					created = ""
				}
				return response(200, `{"success":true,"result":{"deployments":[{"id":"`+id+`","created_on":"`+created+`","versions":[{"version_id":"`+prevFixture+`","percentage":`+percentage+`}]}]}}`), nil
			}))
			if err != nil {
				t.Fatal(err)
			}
			d, err := observer.ObserveMockTimerProduction(context.Background())
			if mode != "stable" {
				if err == nil {
					t.Fatal("invalid deployment accepted")
				}
				return
			}
			if err != nil || d.ActiveVersionID != prevFixture || d.DeploymentID != depFixture || d.TrafficPercent != 100 {
				t.Fatal("deployment read failed")
			}
		})
	}
}
