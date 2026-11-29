package subset

import (
	"fmt"
	"go/ast"
	"go/types"
)

// sync/atomic's typed values (RFC 0002, step 3a): a local var x
// atomic.Int64 (Int32, Uint32, Uint64, Bool), used only through its
// methods and shared with the goroutines that use it, as a WaitGroup is: an
// rt::Atomic* handle over std::sync::atomic, every operation SeqCst, as Go's
// memory model orders them.

// atomicTypes maps each supported type of sync/atomic to its runtime type.
var atomicTypes = map[string]string{
	"Int32": "AtomicI32", "Int64": "AtomicI64", "Uint32": "AtomicU32", "Uint64": "AtomicU64", "Bool": "AtomicBool",
}

// AtomicType returns the runtime type of t when it is a supported type of
// sync/atomic, or "".
func AtomicType(t types.Type) string {
	n, ok := types.Unalias(t).(*types.Named)
	if !ok || n.Obj().Pkg() == nil || n.Obj().Pkg().Path() != "sync/atomic" {
		return ""
	}
	return atomicTypes[n.Obj().Name()]
}

// atomicMethods are the methods patina mode provides on them.
var atomicMethods = map[string]bool{"Add": true, "Load": true, "Store": true, "Swap": true, "CompareAndSwap": true}

// AtomicCall returns the name of the method call calls, when it is a
// method of an atomic value, or "".
func AtomicCall(info *types.Info, call *ast.CallExpr) string {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || AtomicType(info.Types[sel.X].Type) == "" {
		return ""
	}
	return sel.Sel.Name
}

// atomicCall checks x.M(args) of an atomic value.
func (c *checker) atomicCall(e *ast.CallExpr, m string) {
	if !atomicMethods[m] {
		c.unsupported(e, fmt.Sprintf("the method %s of an atomic value (step 3a of RFC 0002 takes Add, Load, Store, Swap and CompareAndSwap)", m))
		return
	}
	c.exprs(e.Args)
}

// localAtomic checks local variable v of an atomic type, declared at n: by
// var x atomic.T, then used only through its methods, directly or in the
// goroutines that use it.
func (c *checker) localAtomic(n ast.Node, v *types.Var, declared bool) {
	if !declared {
		c.unsupported(n, fmt.Sprintf("an atomic value %s other than var %s %s (step 3a of RFC 0002)", v.Name(), v.Name(), v.Type()))
		return
	}
	if problem := methodsOnlyProblem(c.pkg.Info, v, c.body, "atomic value", "a copy would be another one; step 3a of RFC 0002"); problem != "" {
		c.unsupported(n, problem)
	}
}

// methodsOnlyProblem checks that each use of v in body is the receiver of a
// method call or selector: a handle (a WaitGroup, an atomic value) a copy
// of which would be another one in Go. note says why, in the refusal.
func methodsOnlyProblem(info *types.Info, v *types.Var, body *ast.BlockStmt, what, note string) string {
	ok := map[*ast.Ident]bool{}
	ast.Inspect(body, func(n ast.Node) bool {
		if sel, isSel := n.(*ast.SelectorExpr); isSel {
			if id, isID := ast.Unparen(sel.X).(*ast.Ident); isID {
				ok[id] = true
			}
		}
		return true
	})
	problem := ""
	ast.Inspect(body, func(n ast.Node) bool {
		if id, isID := n.(*ast.Ident); isID && info.Uses[id] == v && !ok[id] {
			problem = fmt.Sprintf("using the %s %s other than through its methods (%s)", what, v.Name(), note)
		}
		return problem == ""
	})
	return problem
}

// isHandle reports whether t is a value goroutines share by handle: a
// channel, a WaitGroup, an atomic value or a struct a sync.Mutex guards.
func isHandle(t types.Type) bool {
	return isChan(t) || IsWaitGroup(t) || AtomicType(t) != "" || Guarded(t)
}
