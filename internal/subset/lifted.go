package subset

import (
	"go/ast"
	"go/types"

	"github.com/pigfox/gopatina/internal/load"
)

// Captures passed in (RFC 0018). A closure f := func() {...} borrows what
// it captures until its last call, so a captured variable the function
// also uses between two calls conflicts with that borrow (closureConflicts).
// Go's closure reads and changes the variable itself at each call, and a
// call is all the program does with f, so the conflicting variables can as
// well be passed in by value and handed back at each call:
//
//	let flush = |mut buf: Vec<u8>| -> Vec<u8> { ...; buf };
//	buf = flush(buf);
//
// Inside the body the variable is the closure's own, and the function owns
// it between calls; moving it costs nothing. This is done when every use
// of f is a call standing as a statement of its own, f has no results and
// its body no return, and each such variable is a number, a bool, or a
// slice of them that stays a Vec (RFC 0021), whose Rust type is written as
// the parameter's.

// Lifted returns the variables closure v takes in and hands back at each
// call, in the order the closure first uses them; nil when it borrows
// everything it captures.
func Lifted(pkg *load.Package, v *types.Var) []*types.Var {
	cl := Closures(pkg)[v]
	if cl == nil {
		return nil
	}
	problem, conflicts := closureConflicts(pkg.Info, cl, cl.Body)
	if problem != "" || !liftable(pkg, cl, conflicts) {
		return nil
	}
	in := map[*types.Var]bool{}
	for _, c := range conflicts {
		in[c.v] = true
	}
	var out []*types.Var
	for _, u := range cl.Captures {
		if in[u] {
			out = append(out, u)
		}
	}
	return out
}

// ReadAfter reports whether v, which the closure called by call takes in
// (Lifted), is read after the call: in a loop around it, where the call
// itself takes v in again; or named, or taken in by a call of a closure,
// after it in the function.
func ReadAfter(pkg *load.Package, call *ast.CallExpr, v *types.Var) bool {
	info := pkg.Info
	cl := Closures(pkg)[info.Uses[ast.Unparen(call.Fun).(*ast.Ident)].(*types.Var)]
	takes := func(u *types.Var) bool {
		for _, w := range Lifted(pkg, u) {
			if w == v {
				return true
			}
		}
		return false
	}
	reads := func(id *ast.Ident) bool {
		u, _ := info.Uses[id].(*types.Var)
		return u != nil && (u == v || Closures(pkg)[u] != nil && takes(u))
	}
	read := false
	ast.Inspect(cl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			return false // a closure's own variables (and v taken in)
		case *ast.ForStmt, *ast.RangeStmt:
			if n.Pos() <= call.Pos() && call.End() <= n.End() {
				read = true // the next time round, the call takes v in
			}
		case *ast.Ident:
			if n.Pos() > call.End() && reads(n) {
				read = true
			}
		}
		return !read
	})
	return read
}

// liftable reports whether cl can take in its conflicting variables (the
// rules above). With no conflict there is nothing to take in.
func liftable(pkg *load.Package, cl *Closure, conflicts []conflict) bool {
	if len(conflicts) == 0 {
		return false
	}
	info := pkg.Info
	if info.Types[cl.Lit].Type.(*types.Signature).Results().Len() > 0 {
		return false
	}
	returns := false
	ast.Inspect(cl.Lit.Body, func(n ast.Node) bool {
		_, ok := n.(*ast.ReturnStmt)
		returns = returns || ok
		return !returns
	})
	if returns {
		return false
	}
	// Every use of the closure is a call that is a statement.
	stmtCalls := map[*ast.Ident]bool{}
	uses := 0
	ast.Inspect(cl.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.ExprStmt:
			if call, ok := ast.Unparen(n.X).(*ast.CallExpr); ok {
				if id, ok := ast.Unparen(call.Fun).(*ast.Ident); ok {
					stmtCalls[id] = true
				}
			}
		case *ast.Ident:
			if info.Uses[n] == cl.Var {
				uses++
				if !stmtCalls[n] {
					uses = -1 << 30 // a use other than such a call
				}
			}
		}
		return true
	})
	if uses <= 0 {
		return false
	}
	for _, c := range conflicts {
		if !liftType(pkg, c.v) {
			return false
		}
	}
	return true
}

// liftType reports whether v can be passed in: a number or bool, or a
// slice of them that stays a Vec.
func liftType(pkg *load.Package, v *types.Var) bool {
	if isCopyBasic(v.Type()) {
		return true
	}
	s, ok := v.Type().Underlying().(*types.Slice)
	return ok && isCopyBasic(s.Elem()) && !GoSlices(pkg).Vars[v]
}

// borrowedCaptures returns cl with the captures a closure bound by := may
// also borrow left out of its captures, so that closureBodyProblem checks
// only the rest: a slice that stays a Vec, and a map of a supported type.
// Such a closure is only called, so it never owns what it captures.
func borrowedCaptures(pkg *load.Package, cl *Closure) *Closure {
	out := *cl
	out.Captures = nil
	for _, v := range cl.Captures {
		switch t := v.Type().Underlying().(type) {
		case *types.Slice:
			if !GoSlices(pkg).Vars[v] {
				continue
			}
		case *types.Map:
			if mapTypeProblem(t) == "" {
				continue
			}
		}
		out.Captures = append(out.Captures, v)
	}
	return &out
}
