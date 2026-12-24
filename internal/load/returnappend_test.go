package load

import (
	"go/ast"
	"go/token"
	"testing"
)

// TestSplitReturnAppends checks which return append(v, ...) statements are
// written as v = append(v, ...) and return v, and the positions and types
// the new nodes take.
func TestSplitReturnAppends(t *testing.T) {
	src := `package main

var g []int

type T struct{}

func (T) m(s []int) []int { return s }

func mk() []int { return nil }

func id(s []int) []int { return s }

func bytes(dst []byte) []byte { return append(dst, 'x') }

func two(dst, xs []int) ([]int, int) { return append(dst, xs...), len(xs) }

func named() (out []string) { return append(out, "a") }

func local() []int {
	s := make([]int, 0, 2)
	return append(s, 1)
}

func paren(dst []byte) []byte { return (append((dst), 'y')) }

func inSwitch(s []int, k int) []int {
	switch k {
	case 0:
		return append(s, 0)
	}
	return s
}

func inSelect(s []int, ch chan int) []int {
	select {
	case v := <-ch:
		return append(s, v)
	}
}

func lit() func([]int) []int {
	return func(s []int) []int { return append(s, 2) }
}

func outer(s []int) func() []int {
	return func() []int { return append(s, 1) }
}

func captured(s []int) []int {
	f := func() int { return len(s) }
	_ = f()
	return append(s, 1)
}

func addr(s []int) []int {
	p := &s
	_ = p
	_ = -len(s)
	return append(s, 1)
}

func global() []int { return append(g, 1) }

func elsewhere(s []int) ([]int, int) { return append(s, 1), len(s) }

func element(s [][]int) []int { return append(s[0], 1) }

func calls(s []int) []int {
	if len(s) == 0 {
		return mk()
	}
	if len(s) == 1 {
		return T{}.m(s)
	}
	return id(s)
}

func main() {}
`
	pkg, err := Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	split := map[string]bool{"bytes": true, "two": true, "named": true, "local": true, "paren": true, "inSwitch": true, "inSelect": true, "lit": true}
	kept := map[string]bool{"outer": true, "captured": true, "addr": true, "global": true, "elsewhere": true, "element": true}
	for _, d := range pkg.Files[0].Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok {
			continue
		}
		var assigns []*ast.AssignStmt
		returned := 0
		ast.Inspect(fd.Body, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.AssignStmt:
				if call, ok := ast.Unparen(n.Rhs[0]).(*ast.CallExpr); ok {
					if f, ok := call.Fun.(*ast.Ident); ok && f.Name == "append" {
						assigns = append(assigns, n)
					}
				}
			case *ast.ReturnStmt:
				for _, r := range n.Results {
					if call, ok := ast.Unparen(r).(*ast.CallExpr); ok {
						if f, ok := call.Fun.(*ast.Ident); ok && f.Name == "append" {
							returned++
						}
					}
				}
			}
			return true
		})
		name := fd.Name.Name
		switch {
		case split[name]:
			if len(assigns) != 1 || returned != 0 {
				t.Errorf("%s: %d assignments of append and %d returned, want it split", name, len(assigns), returned)
				continue
			}
			a := assigns[0]
			lhs := a.Lhs[0].(*ast.Ident)
			call := ast.Unparen(a.Rhs[0]).(*ast.CallExpr)
			if a.Tok != token.ASSIGN || a.TokPos != lhs.NamePos || pkg.Info.Uses[lhs] == nil || pkg.Info.Types[lhs].Type == nil {
				t.Errorf("%s: the assignment %v at %v, lhs use %v", name, a.Tok, pkg.Fset.Position(a.TokPos), pkg.Info.Uses[lhs])
			}
			var ret *ast.ReturnStmt
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if r, ok := n.(*ast.ReturnStmt); ok && r.Return == a.TokPos {
					ret = r
				}
				return true
			})
			if ret == nil {
				t.Errorf("%s: no return beside the assignment", name)
				continue
			}
			res := ret.Results[0].(*ast.Ident)
			if res.NamePos != call.Rparen || pkg.Info.Uses[res] != pkg.Info.Uses[lhs] || res.Name != lhs.Name {
				t.Errorf("%s: returns %s at %v, want %s at the call's )", name, res.Name, pkg.Fset.Position(res.NamePos), lhs.Name)
			}
			if name == "two" && len(ret.Results) != 2 {
				t.Errorf("two: the return lost its second result")
			}
		case kept[name]:
			if len(assigns) != 0 || returned != 1 {
				t.Errorf("%s: %d assignments of append and %d returned, want it kept", name, len(assigns), returned)
			}
		}
	}
}
