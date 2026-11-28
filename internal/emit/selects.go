package emit

import (
	"go/ast"
	"strings"

	"github.com/pigfox/gopatina/internal/subset"
)

// select and timers (RFC 0002, step 2): each case is an rt::Recv or
// rt::Sending, and rt::select returns the index of the one it took (one
// that could go, at random), or the number of cases for default.

// timerChan renders a timer's channel: t.c, or rt::after(d).
func (g *gen) timerChan(e ast.Expr) node {
	g.rt["Select"] = true
	if sel, ok := ast.Unparen(e).(*ast.SelectorExpr); ok {
		return text(g.chanRef(sel.X).flat() + ".c")
	}
	return &call{head: "rt::after", open: "(", close: ")", args: []node{g.value(ast.Unparen(e).(*ast.CallExpr).Args[0])}}
}

// selectStmt writes s: its cases made, then a match on the one taken.
func (g *gen) selectStmt(s *ast.SelectStmt) {
	g.rt["Select"] = true
	g.line("{")
	g.ind++
	var cases []string
	hasDefault := false
	for i, cl := range s.Body.List {
		cc := cl.(*ast.CommClause)
		if cc.Comm == nil {
			hasDefault = true
			continue
		}
		name := g.lnames.name("", func(string) string { return "case" + itoa(i) })
		cases = append(cases, name)
		if send, ok := cc.Comm.(*ast.SendStmt); ok {
			g.stmtLine("let mut "+name+" = ", &call{head: "rt::Sending::new", open: "(", close: ")", args: []node{g.chanArg(send.Chan, g.chanRef(send.Chan)), g.owned(send.Value)}}, ";")
			continue
		}
		ch := recvChan(cc.Comm)
		var chn node
		if subset.TimerChan(g.info, ch) {
			// A timer's channel: rt::after(d) is a channel of its own,
			// bound first, for the case to borrow.
			if _, isCall := ast.Unparen(ch).(*ast.CallExpr); isCall {
				t := g.lnames.name("", func(string) string { return "after" + itoa(i) })
				g.stmtLine("let "+t+" = ", g.timerChan(ch), ";")
				chn = text("&" + t)
			} else {
				chn = text("&" + g.timerChan(ch).flat())
			}
		} else {
			chn = g.chanArg(ch, g.chanRef(ch))
		}
		g.stmtLine("let mut "+name+" = ", &call{head: "rt::Recv::new", open: "(", close: ")", args: []node{chn}}, ";")
	}
	refs := make([]string, len(cases))
	for i, c := range cases {
		refs[i] = "&mut " + c
	}
	g.stmtLine("match ", &call{head: "rt::select", open: "(", close: ")", args: []node{text("&mut [" + strings.Join(refs, ", ") + "]"), text(boolLit(hasDefault))}}, " {")
	g.ind++
	k := 0
	for _, cl := range s.Body.List {
		cc := cl.(*ast.CommClause)
		if cc.Comm == nil {
			continue
		}
		g.line(itoa(k) + " => {")
		g.ind++
		if as, ok := cc.Comm.(*ast.AssignStmt); ok {
			g.selectBind(as, cases[k])
		}
		g.labels = append(g.labels, label{isSwitch: true})
		g.body(cc.Body, false)
		g.labels = g.labels[:len(g.labels)-1]
		g.ind--
		g.line("}")
		k++
	}
	if hasDefault {
		for _, cl := range s.Body.List {
			if cc := cl.(*ast.CommClause); cc.Comm == nil {
				g.line("_ => {")
				g.ind++
				g.labels = append(g.labels, label{isSwitch: true})
				g.body(cc.Body, false)
				g.labels = g.labels[:len(g.labels)-1]
				g.ind--
				g.line("}")
			}
		}
	} else {
		g.line("_ => unreachable!(),")
	}
	g.ind--
	g.line("}")
	g.ind--
	g.line("}")
}

// selectBind writes v := or v, ok := of a receiving case, from caseName.
func (g *gen) selectBind(as *ast.AssignStmt, caseName string) {
	var names []string
	for _, l := range as.Lhs {
		id := l.(*ast.Ident)
		if id.Name == "_" {
			names = append(names, "_")
			continue
		}
		v := g.localVar(id)
		names = append(names, g.mutPrefix(v)+g.varName(v))
	}
	if len(names) == 1 {
		g.line("let " + names[0] + " = " + caseName + ".take();")
		return
	}
	g.line("let (" + strings.Join(names, ", ") + ") = " + caseName + ".take_ok();")
}

// recvChan returns the channel a receiving case's statement receives from.
func recvChan(comm ast.Stmt) ast.Expr {
	var x ast.Expr
	if as, ok := comm.(*ast.AssignStmt); ok {
		x = as.Rhs[0]
	} else {
		x = comm.(*ast.ExprStmt).X
	}
	return ast.Unparen(x).(*ast.UnaryExpr).X
}

// chanArg renders channel ch, rendered as n, as a reference: n itself when
// it is a borrowed parameter already (clippy's needless_borrow).
func (g *gen) chanArg(ch ast.Expr, n node) node {
	if g.isRefVar(ch) {
		return n
	}
	return atom{"&" + paren(n, precUnary), precUnary}
}
