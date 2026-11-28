package subset

import (
	"fmt"
	"go/ast"
	"go/types"
)

// sync.WaitGroup (RFC 0002, step 1b): a local variable, var wg
// sync.WaitGroup, used only through its methods Add, Done, Wait and Go
// (Go 1.25), and shared with the goroutines that use it, as a channel is:
// an rt::WaitGroup, a handle a clone of which is the same group. Passing
// &wg to a function (a pointer, RFC 0013) is not in this step.

// IsWaitGroup reports whether t is sync.WaitGroup.
func IsWaitGroup(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "sync" && n.Obj().Name() == "WaitGroup"
}

// WaitGroupCall returns the name of the method call calls, wg.Add, Done,
// Wait or Go, when it is a method of a sync.WaitGroup variable, or "".
func WaitGroupCall(info *types.Info, call *ast.CallExpr) string {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || !IsWaitGroup(info.Types[sel.X].Type) {
		return ""
	}
	return sel.Sel.Name
}

// waitGroupCall checks wg.M(args): wg.Go's argument is a function literal,
// started as a goroutine (checked as one); Add's is an int.
func (c *checker) waitGroupCall(e *ast.CallExpr, m string) {
	if m != "Go" {
		c.exprs(e.Args)
		return
	}
	lit, ok := ast.Unparen(e.Args[0]).(*ast.FuncLit)
	if !ok {
		c.unsupported(e, "wg.Go of a function other than a function literal (step 1b of RFC 0002)")
		return
	}
	c.goLiteral(lit, e, c.body)
}

// localWaitGroup checks local variable v of type sync.WaitGroup, declared
// at n: by var wg sync.WaitGroup, then used only through its methods,
// directly or in the goroutines and deferred calls that use it.
func (c *checker) localWaitGroup(n ast.Node, v *types.Var, declared bool) {
	if !declared {
		c.unsupported(n, fmt.Sprintf("a WaitGroup %s other than var %s sync.WaitGroup (step 1b of RFC 0002)", v.Name(), v.Name()))
		return
	}
	info := c.pkg.Info
	ok := map[*ast.Ident]bool{}
	ast.Inspect(c.body, func(n ast.Node) bool {
		if sel, isSel := n.(*ast.SelectorExpr); isSel {
			if id, isID := ast.Unparen(sel.X).(*ast.Ident); isID {
				ok[id] = true
			}
		}
		return true
	})
	problem := ""
	ast.Inspect(c.body, func(n ast.Node) bool {
		if id, isID := n.(*ast.Ident); isID && info.Uses[id] == v && !ok[id] {
			problem = fmt.Sprintf("using the WaitGroup %s other than through its methods (a copy would be another group; step 1b of RFC 0002)", v.Name())
		}
		return problem == ""
	})
	if problem != "" {
		c.unsupported(n, problem)
	}
}
