package login

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// TestScriptsUseLowercaseJSMethods guards a real regression: a bulk rename of
// the Go CDP client (call -> Call) also rewrote Array.prototype.slice.call
// inside the page scripts. The JS still parses, the walk silently throws, and
// login filling finds no fields. Only an explicit check catches that.
func TestScriptsUseLowercaseJSMethods(t *testing.T) {
	src, err := os.ReadFile("script.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, "script.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	offenders := []string{".Call(", ".Eval(", ".EvalBool(", ".EvalString(", ".InsertText(", ".PressEnter("}
	found := 0
	ast.Inspect(file, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		text, err := strconv.Unquote(lit.Value)
		if err != nil {
			t.Fatalf("unquote %s: %v", fset.Position(lit.Pos()), err)
		}
		for _, bad := range offenders {
			if strings.Contains(text, bad) {
				t.Errorf("%s: page script contains Go-style %q", fset.Position(lit.Pos()), bad)
				found++
			}
		}
		return true
	})
	if found > 0 {
		t.Fatalf("%d page scripts were rewritten by a Go identifier rename", found)
	}
	if !strings.Contains(string(src), ".slice.call(") {
		t.Fatal("frame walk no longer calls Array.prototype.slice.call")
	}
}

// TestFrameScriptWalksFrames runs the frame-walking script in node with a
// minimal document stub. A silent exception inside the walk makes crossFrame
// return false, which would let a cross-origin frame look absent.
func TestFrameScriptWalksFrames(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node is not installed")
	}
	// Compile every page script as well: a syntax error would also be caught
	// at runtime by the same try/catch and look like "no fields".
	compile := []string{
		exprLocation, exprDetect, exprOutcome, exprSubmit,
		exprFocusUsername, exprFocusPassword, exprFocusOTP,
		exprChangeUsername, exprChangePassword, exprChangeOTP,
	}
	var checks strings.Builder
	for _, expr := range compile {
		quoted, err := json.Marshal(expr)
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&checks, "new Function(%s);\n", quoted)
	}
	harness := `globalThis.location = {href: 'https://example.test/'};
` + checks.String() + `
const style = () => ({display: 'block', visibility: 'visible', opacity: '1'});
const sameDoc = {
  querySelectorAll: () => [],
  defaultView: { getComputedStyle: style },
};
const sameOriginFrame = { contentDocument: sameDoc, src: 'https://same.example/x' };
const crossOriginFrame = { contentDocument: null, src: 'https://cross.example/x' };
globalThis.document = {
  querySelectorAll: () => [crossOriginFrame, sameOriginFrame],
  defaultView: { getComputedStyle: style },
};
` + jsFrames + `
console.log(JSON.stringify({ cross: crossFrame(), docs: DOCS.length }));
`
	dir := t.TempDir()
	path := filepath.Join(dir, "frames.js")
	if err := os.WriteFile(path, []byte(harness), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(node, path).Output()
	if err != nil {
		t.Fatalf("node failed: %v", err)
	}
	var got struct {
		Cross bool `json:"cross"`
		Docs  int  `json:"docs"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unexpected node output: %s", out)
	}
	if !got.Cross {
		t.Fatal("cross-origin frame was not detected; the frame walk threw silently")
	}
	if got.Docs != 2 {
		t.Fatalf("same-origin frame was not walked: %d documents", got.Docs)
	}
}
