package hostbridge

import "testing"

func TestClassifyCloudflareD1RuntimeReleaseOperations(t *testing.T) {
	t.Parallel()

	cases := []struct {
		operation string
		want      string
	}{
		{operation: "store-runtime-release-revision", want: ActionStage},
		{operation: "activate-runtime-release-revision", want: ActionIssue},
	}

	for _, tc := range cases {
		action, mutating, err := ClassifyOperation("cloudflare", tc.operation)
		if err != nil {
			t.Fatalf("ClassifyOperation(cloudflare, %q) error = %v", tc.operation, err)
		}
		if action != tc.want || !mutating {
			t.Fatalf("ClassifyOperation(cloudflare, %q) = (%q, %v), want (%q, true)", tc.operation, action, mutating, tc.want)
		}
	}
}
