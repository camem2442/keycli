package deliverycmd

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/githubissuer"
)

func TestGitHubBindingSharesScopeAndRejectsAmbiguousInput(t *testing.T) {
	want := githubBinding{Schema: githubBindingSchema,
		issuedReadTarget: issuedReadTarget{AppID: 10, InstallationID: 20, IssuerUID: 1004,
			Socket: "/run/test/lease.sock", BootSHA256: strings.Repeat("a", 64), ExpectedSHA: strings.Repeat("b", 40), CallerUID: 1201, Scope: fixtureIssuedScope},
		Ref: githubissuer.MainRef}
	raw, err := json.MarshalIndent(want, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		ok   bool
	}{
		{"valid", raw, true},
		{"duplicate", bytes.Replace(raw, []byte(`"app_id": 10`), []byte(`"app_id": 10,"app_id": 11`), 1), false},
		{"alias", bytes.Replace(raw, []byte(`"app_id": 10`), []byte(`"app_id": 10,"APP_ID": 11`), 1), false},
		{"trailing", append(bytes.Clone(raw), []byte("{}")...), false},
		{"unknown value must never appear in errors", bytes.Replace(raw, []byte(`"app_id": 10`), []byte(`"app_id": 10,"unexpected":"synthetic-private-input"`), 1), false},
		{"invalid repo URL", bytes.Replace(raw, []byte(want.Repository), []byte("https://example.test/owner/other"), 1), false},
		{"missing socket", bytes.Replace(raw, []byte(want.Socket), nil, 1), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "binding.json")
			if err := os.WriteFile(path, tc.raw, 0600); err != nil {
				t.Fatal(err)
			}
			got, digest, err := loadGitHubBinding(path)
			if (err == nil) != tc.ok || (err != nil && strings.Contains(err.Error(), "synthetic-private-input")) {
				t.Fatalf("unexpected outcome: %v", err)
			}
			if tc.ok && (got != want || !exactHex(digest, 32)) {
				t.Fatal("incorrect decoded binding")
			}
		})
	}

	preflight := githubissuer.PreflightResult{AppID: want.AppID, InstallationID: want.InstallationID,
		IssuerUID: want.IssuerUID, CallerUID: want.CallerUID, Socket: want.Socket, Scope: want.Scope, BootSHA256: want.BootSHA256}
	if !want.matchesPreflight(preflight) {
		t.Fatal("matching issuer rejected")
	}
	preflight.Scope.RepositoryID++
	if want.matchesPreflight(preflight) {
		t.Fatal("different repository ID accepted")
	}
	preflight.Scope = want.Scope
	preflight.Socket = "/run/other/lease.sock"
	if want.matchesPreflight(preflight) {
		t.Fatal("different socket accepted")
	}
}
