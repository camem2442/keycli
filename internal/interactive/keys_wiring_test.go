package interactive

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The pure transitions can pass all tests even if the terminal loop drops
// the state they return. Check that the call assigns back to the same binding.
func TestKeyLoopKeepsState(t *testing.T) {
	for _, tc := range []struct{ file, handler string }{
		{"manager.go", "handleManagerKey"},
		{"selector.go", "handlePickerKey"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			f, err := parser.ParseFile(token.NewFileSet(), tc.file, nil, 0)
			if err != nil {
				t.Fatal(err)
			}
			matches := 0
			ast.Inspect(f, func(n ast.Node) bool {
				a, ok := n.(*ast.AssignStmt)
				if !ok || len(a.Rhs) != 1 || len(a.Lhs) != 2 {
					return true
				}
				call, ok := a.Rhs[0].(*ast.CallExpr)
				if !ok || len(call.Args) == 0 {
					return true
				}
				fn, ok := call.Fun.(*ast.Ident)
				if !ok || fn.Name != tc.handler {
					return true
				}
				matches++
				out, outOK := a.Lhs[0].(*ast.Ident)
				in, inOK := call.Args[0].(*ast.Ident)
				if !outOK || !inOK || out.Obj == nil || out.Obj != in.Obj {
					t.Error("key transition must update the state it read, not shadow it")
				}
				return true
			})
			if matches != 1 {
				t.Fatalf("expected one %s assignment, got %d", tc.handler, matches)
			}
		})
	}
}
