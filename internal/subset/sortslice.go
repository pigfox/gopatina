package subset

import (
	"go/ast"
	"go/types"
)

// sort.Slice(s, func(i, j int) bool {...}) sorts s in the order Go's does:
// rt::sort_order runs Go's pdqsort_func over the positions of s, calling
// the less function with the indexes Go's calls it with, and
// rt::apply_order then puts the elements there. The less function reads
// the elements as they were before the sort, which are the elements Go's
// less reads at those indexes, so its answers, and the order, are Go's
// even for elements less does not tell apart. The closure borrows s only
// while the order is found, before s is changed.

// IsSortSlice reports whether call is sort.Slice(...).
func IsSortSlice(info *types.Info, call *ast.CallExpr) bool {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	return ok && fn.Pkg() != nil && fn.Pkg().Path() == "sort" && fn.Name() == "Slice"
}

// sortSlice checks sort.Slice(s, less): s a local slice variable that
// stays a Vec, less a function literal checked as a closure passed to a
// parameter of function type (RFC 0018, step 2), which may read s, and
// changes nothing of it.
func (c *checker) sortSlice(e *ast.CallExpr) {
	info := c.pkg.Info
	v := c.sortedSlice(e.Args[0])
	if v == nil {
		c.unsupported(e.Args[0], "sort.Slice of other than a local slice variable")
		return
	}
	if GoSlices(c.pkg).Vars[v] {
		c.unsupported(e.Args[0], "sort.Slice of a slice whose capacity or nil-ness the program observes (RFC 0021)")
		return
	}
	lit, ok := ast.Unparen(e.Args[1]).(*ast.FuncLit)
	if !ok {
		c.unsupported(e.Args[1], "sort.Slice with a less function other than a function literal")
		return
	}
	if sortChanges(info, lit, v) {
		c.unsupported(lit, "sort.Slice with a less function that changes the slice it sorts")
		return
	}
	// sort.Slice has no result, and defer and go of it are refused before
	// here, so it is a statement of its own, sort.Slice(s, lit): the one
	// variable it names outside the literal is s, which the literal does
	// not change, so inlineUseProblem has nothing to find.
	cl := Inline(c.pkg)[lit]
	others := *cl
	others.Captures = nil
	for _, u := range cl.Captures {
		if u != v {
			others.Captures = append(others.Captures, u) // s is read through a shared borrow
		}
	}
	if what := closureBodyProblem(c.pkg, &others); what != "" {
		c.unsupported(lit, what)
		return
	}
	saved, savedLoops := c.inClosure, c.loops
	c.inClosure, c.loops = lit, nil
	c.block(lit.Body)
	c.inClosure, c.loops = saved, savedLoops
}

// sortedSlice returns the local slice variable e names, or nil.
func (c *checker) sortedSlice(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, ok := c.pkg.Info.Uses[id].(*types.Var)
	if !ok || v.Parent() == v.Pkg().Scope() {
		return nil
	}
	if _, ok := v.Type().Underlying().(*types.Slice); !ok {
		return nil
	}
	return v
}

// sortChanges reports whether lit assigns, increments or decrements v or
// anything inside it.
func sortChanges(info *types.Info, lit *ast.FuncLit, v *types.Var) bool {
	root := func(e ast.Expr) bool {
		for {
			switch x := ast.Unparen(e).(type) {
			case *ast.IndexExpr:
				e = x.X
			case *ast.SelectorExpr:
				e = x.X
			case *ast.Ident:
				return info.Uses[x] == v
			default:
				return false
			}
		}
	}
	changes := false
	ast.Inspect(lit.Body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			for _, l := range n.Lhs {
				changes = changes || root(l)
			}
		case *ast.IncDecStmt:
			changes = changes || root(n.X)
		}
		return !changes
	})
	return changes
}
