package cloudflare

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Only the protected host owns the REST observer. These projections deliberately
// exclude bindings, response bodies, credentials and claims about artifact bytes.
type MockTimerDeployment struct {
	AccountID       string    `json:"accountId"`
	WorkerName      string    `json:"workerName"`
	DeploymentID    string    `json:"deploymentId"`
	ActiveVersionID string    `json:"activeVersionId"`
	TrafficPercent  int       `json:"trafficPercent"`
	DeployedAt      string    `json:"deployedAt"`
	ObservedAt      time.Time `json:"observedAt"`
}

var errReleaseObservation = errors.New("MockTimer production observation unavailable")

// ObserveMockTimerProduction is the narrow read used around each public marker.
// It accepts no URL, account, Worker, version or token from the product.
func (o *VersionRESTObserver) ObserveMockTimerProduction(ctx context.Context) (MockTimerDeployment, error) {
	var result struct {
		Deployments []struct {
			ID       string              `json:"id"`
			Created  string              `json:"created_on"`
			Versions []VersionPercentage `json:"versions"`
		} `json:"deployments"`
	}
	const path = "/accounts/" + mockTimerArtifactAccount + "/workers/scripts/" + mockTimerArtifactProduction + "/deployments?page=1&per_page=1"
	started := time.Now().UTC()
	if ctx == nil || ctx.Err() != nil || o == nil || o.client == nil || o.get(ctx, path, &result) != nil || len(result.Deployments) != 1 {
		return MockTimerDeployment{}, errReleaseObservation
	}
	d := result.Deployments[0]
	created, err := time.Parse(time.RFC3339Nano, d.Created)
	if err != nil || created.After(started) || !versionUUID.MatchString(d.ID) || len(d.Versions) != 1 || !validWeights(d.Versions) || d.Versions[0].Percentage != 100 {
		return MockTimerDeployment{}, errReleaseObservation
	}
	return MockTimerDeployment{AccountID: mockTimerArtifactAccount, WorkerName: mockTimerArtifactProduction,
		DeploymentID: strings.ToLower(d.ID), ActiveVersionID: strings.ToLower(d.Versions[0].VersionID), TrafficPercent: 100,
		DeployedAt: d.Created, ObservedAt: started}, nil
}
