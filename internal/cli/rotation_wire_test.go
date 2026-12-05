package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/camem2442/keycli/internal/app"
)

// TestRootRotationDoesNotOpenSecretStore pins the root assembly, not just the
// rotationcmd package: PersistentPreRunE must skip the app factory for the
// offline rotation group before RunE executes.
func TestRootRotationDoesNotOpenSecretStore(t *testing.T) {
	input := filepath.Join(t.TempDir(), "rotation.json")
	fixture := `{
		"v": 1,
		"old": {"alias":"deploy","kind":"static-service-key","provider":"example","target":"fixture","number":1},
		"new": {"alias":"deploy","kind":"static-service-key","provider":"example","target":"fixture","number":2},
		"required_consumers": ["worker", "api"]
	}`
	if err := os.WriteFile(input, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}

	root := newRoot(func(context.Context) (*app.App, error) {
		t.Fatal("rotation opened the secret store")
		return nil, nil
	})
	var stdout, stderr bytes.Buffer
	root.SetArgs([]string{"rotation", "plan", "--input", input})
	root.SetOut(&stdout)
	root.SetErr(&stderr)
	if code := runRoot(root); code != 0 {
		t.Fatalf("rotation plan exit=%d stderr=%s", code, stderr.String())
	}
}
