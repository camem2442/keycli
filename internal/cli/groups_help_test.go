package cli

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/camem2442/keycli/internal/app"
)

// TestExtractedGroupsAreDiscoverable checks that the plugin and MCP groups are
// still registered under kc after moving them out of the root package. --help
// does not start the MCP server or load a plugin.
func TestExtractedGroupsAreDiscoverable(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"plugin", "--help"}, "kc plugin"},
		{[]string{"mcp", "--help"}, "kc mcp"},
	} {
		a := &app.App{}
		root := newRoot(func(context.Context) (*app.App, error) { return a, nil })
		var out bytes.Buffer
		root.SetOut(&out)
		root.SetErr(&out)
		root.SetArgs(tc.args)
		if code := runRoot(root); code != 0 {
			t.Fatalf("%v exit=%d output=%s", tc.args, code, out.String())
		}
		if !strings.Contains(out.String(), tc.want) {
			t.Fatalf("%v output missing %q: %s", tc.args, tc.want, out.String())
		}
	}
}
