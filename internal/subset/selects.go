package subset

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
)

// select and timers (RFC 0002, step 2). A select's cases are receives,
// with or without v, ok :=, and sends, of channels of the program or of a
// timer (time.After, t.C of t := time.NewTimer); one that can go is chosen
// at random, as Go chooses, and without a default the select is asleep
// until one can. A break in a case would leave the loop around the select
// in Rust, not the select, so it is refused.

// IsTimer reports whether t is *time.Timer.
func IsTimer(t types.Type) bool {
	p, ok := types.Unalias(t).(*types.Pointer)
	if !ok {
		return false
	}
	n, ok := types.Unalias(p.Elem()).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "time" && n.Obj().Name() == "Timer"
}

// TimerChan reports whether e is a timer's channel: time.After(d) or t.C
// of a timer t. Its values are time.Time, which patina mode only receives
// to drop.
func TimerChan(info *types.Info, e ast.Expr) bool {
	switch e := ast.Unparen(e).(type) {
	case *ast.CallExpr:
		sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr)
		if !ok {
			return false
		}
		fn, ok := info.Uses[sel.Sel].(*types.Func)
		return ok && fn.Pkg() != nil && fn.Pkg().Path() == "time" && fn.Name() == "After"
	case *ast.SelectorExpr:
		return e.Sel.Name == "C" && IsTimer(info.Types[e.X].Type)
	}
	return false
}

// TimerCall returns the name of the method call calls, t.Stop, when it is
// a method of a timer, or "".
func TimerCall(info *types.Info, call *ast.CallExpr) string {
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || !IsTimer(info.Types[sel.X].Type) {
		return ""
	}
	return sel.Sel.Name
}

// assignedRecv returns the channel of v := <-ch or v, ok := <-ch, a select
// case's statement.
func assignedRecv(comm *ast.AssignStmt) ast.Expr {
	return ast.Unparen(comm.Rhs[0]).(*ast.UnaryExpr).X
}

// selectStmt checks s.
func (c *checker) selectStmt(s *ast.SelectStmt) {
	info := c.pkg.Info
	for _, cl := range s.Body.List {
		cc := cl.(*ast.CommClause)
		switch comm := cc.Comm.(type) {
		case nil: // default
		case *ast.SendStmt:
			c.stmt(comm)
		case *ast.AssignStmt:
			if comm.Tok != token.DEFINE {
				c.unsupported(comm, "a select case that assigns to existing variables (use :=; step 2 of RFC 0002)")
				return
			}
			ch := assignedRecv(comm)
			if TimerChan(info, ch) {
				c.unsupported(comm, "using the time a timer's channel gives (step 2 of RFC 0002 receives it only to drop it)")
				return
			}
			for _, l := range comm.Lhs {
				if v, ok := info.Defs[l.(*ast.Ident)].(*types.Var); ok {
					c.localType(l, v.Type())
				}
			}
			c.expr(ch)
		case *ast.ExprStmt:
			if ch := ast.Unparen(comm.X).(*ast.UnaryExpr).X; !TimerChan(info, ch) {
				c.expr(ch)
			} else {
				c.timerChan(ch)
			}
		}
		for _, st := range cc.Body {
			c.stmt(st)
		}
		if what := selectBreak(cc.Body); what != "" {
			c.unsupported(cc, what)
		}
	}
}

// selectBreak names a break of a select case's body that leaves the select,
// or is "".
func selectBreak(body []ast.Stmt) string {
	what := ""
	for _, st := range body {
		ast.Inspect(st, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.FuncLit:
				return false // a break in these is theirs
			case *ast.BranchStmt:
				if n.Tok == token.BREAK && n.Label == nil {
					what = "a break that leaves a select (step 2 of RFC 0002)"
				}
			}
			return what == ""
		})
	}
	return what
}

// timerChan checks ch, a timer's channel received from: time.After(d)'s
// duration.
func (c *checker) timerChan(ch ast.Expr) {
	if call, ok := ast.Unparen(ch).(*ast.CallExpr); ok {
		c.exprs(call.Args)
	}
}

// localTimer checks local variable v of type *time.Timer, declared at n:
// t := time.NewTimer(d), then used as t.C, received from, and t.Stop().
func (c *checker) localTimer(n ast.Node, v *types.Var) {
	info := c.pkg.Info
	made := false
	newTimer := func(e ast.Expr) bool {
		call, isCall := ast.Unparen(e).(*ast.CallExpr)
		if !isCall {
			return false
		}
		sel, isSel := ast.Unparen(call.Fun).(*ast.SelectorExpr)
		if !isSel {
			return false
		}
		fn, _ := info.Uses[sel.Sel].(*types.Func)
		return fn != nil && fn.Pkg().Path() == "time" && fn.Name() == "NewTimer"
	}
	ok := map[*ast.Ident]bool{}
	ast.Inspect(c.body, func(m ast.Node) bool {
		switch m := m.(type) {
		case *ast.AssignStmt:
			if m.Tok == token.DEFINE && len(m.Lhs) == 1 && info.Defs[m.Lhs[0].(*ast.Ident)] == v {
				made = newTimer(m.Rhs[0])
			}
		case *ast.ValueSpec:
			if len(m.Names) == 1 && len(m.Values) == 1 && info.Defs[m.Names[0]] == v {
				made = newTimer(m.Values[0]) // var t = time.NewTimer(d)
			}
		case *ast.SelectorExpr:
			if id, isID := ast.Unparen(m.X).(*ast.Ident); isID && (m.Sel.Name == "C" || m.Sel.Name == "Stop") {
				ok[id] = true
			}
		}
		return true
	})
	if !made {
		c.unsupported(n, fmt.Sprintf("a timer %s other than %s := time.NewTimer(d) (step 2 of RFC 0002)", v.Name(), v.Name()))
		return
	}
	ast.Inspect(c.body, func(m ast.Node) bool {
		if id, isID := m.(*ast.Ident); isID && info.Uses[id] == v && !ok[id] {
			c.unsupported(id, fmt.Sprintf("using the timer %s other than through t.C and t.Stop (step 2 of RFC 0002)", v.Name()))
			return false
		}
		return true
	})
}
