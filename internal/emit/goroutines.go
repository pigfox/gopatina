package emit

import (
	"go/ast"
	"go/token"
	"go/types"
	"strings"

	"github.com/pigfox/gopatina/internal/borrow"
	"github.com/pigfox/gopatina/internal/subset"
)

// Goroutines and channels (RFC 0002, step 1): a goroutine is a thread
// (rt::go), a channel an rt::Chan, a handle a clone of which is the same
// channel, as a copy of a Go channel is.

func isChanType(t types.Type) bool {
	_, ok := t.Underlying().(*types.Chan)
	return ok
}

// chanType renders channel type t.
func (g *gen) chanType(t *types.Chan) string {
	g.rt["Chan"] = true
	return "rt::Chan<" + g.rustType(t.Elem()) + ">"
}

// makeChan renders make(chan T) or make(chan T, n), n a constant.
func (g *gen) makeChan(e *ast.CallExpr) node {
	g.rt["Chan"] = true
	n := "0"
	if len(e.Args) > 1 {
		n = g.info.Types[e.Args[1]].Value.ExactString()
	}
	return text("rt::Chan::new(" + n + ")")
}

// chanRef renders channel expression e as the receiver of its methods.
func (g *gen) chanRef(e ast.Expr) node {
	if subset.TimerChan(g.info, e) {
		return g.timerChan(e) // RFC 0002, step 2
	}
	if g.isPlace(e) {
		return g.place(e)
	}
	return g.value(e)
}

// chanRecv renders <-ch.
func (g *gen) chanRecv(e *ast.UnaryExpr) node {
	return &call{recv: g.chanRef(e.X), head: ".recv", open: "(", close: ")"}
}

// sendStmt writes ch <- v: the value moves into the channel.
func (g *gen) sendStmt(s *ast.SendStmt) {
	g.stmtLine("", &call{recv: g.chanRef(s.Chan), head: ".send", open: "(", close: ")", args: []node{g.owned(s.Value)}}, ";")
}

// recvOKStmt writes v, ok := <-ch (or =), and reports whether s is one.
func (g *gen) recvOKStmt(s *ast.AssignStmt) bool {
	if len(s.Lhs) != 2 || len(s.Rhs) != 1 {
		return false
	}
	u, ok := ast.Unparen(s.Rhs[0]).(*ast.UnaryExpr)
	if !ok || u.Op != token.ARROW {
		return false
	}
	var names []string
	for _, l := range s.Lhs {
		id := l.(*ast.Ident)
		if id.Name == "_" {
			names = append(names, "_")
			continue
		}
		v := g.localVar(id)
		name := g.varName(v)
		if s.Tok == token.DEFINE {
			name = g.mutPrefix(v) + name
		}
		names = append(names, name)
	}
	head := "(" + strings.Join(names, ", ") + ") = "
	if s.Tok == token.DEFINE {
		head = "let " + head
	}
	g.stmtLine(head, &call{recv: g.chanRef(u.X), head: ".recv_ok", open: "(", close: ")"}, ";")
	return true
}

// chanRange returns the pattern and iterator of for v := range ch.
func (g *gen) chanRange(s *ast.RangeStmt, key string) (string, node) {
	return key, &call{recv: g.chanRef(s.X), head: ".iter", open: "(", close: ")"}
}

// goStmt writes go f(args) or go func() {...}(): a thread, started with
// copies of what it uses (RFC 0002, decision 3), a channel's handle
// cloned, as Go copies the channel.
func (g *gen) goStmt(s *ast.GoStmt) {
	g.rt["Chan"] = true
	if lit, ok := ast.Unparen(s.Call.Fun).(*ast.FuncLit); ok {
		g.goLiteral(lit, "rt::go(move ")
		return
	}
	if sel, ok := ast.Unparen(s.Call.Fun).(*ast.SelectorExpr); ok {
		g.goMethod(s, sel)
		return
	}
	// go f(a, b): the arguments evaluated now, into the goroutine's own
	// locals, then passed as f takes them.
	fn := g.res.Funcs[g.info.Uses[ast.Unparen(s.Call.Fun).(*ast.Ident)].(*types.Func)]
	names, vals, args := g.goArgs(s.Call.Args, fn)
	name := g.qual(fn.Obj.Pkg(), g.funcs[fn.Obj])
	if len(names) == 0 {
		g.line("rt::go(" + name + ");") // the function itself (clippy's redundant_closure)
		return
	}
	g.goBlock(nil, names, vals, name+"("+strings.Join(args, ", ")+")")
}

// goMethod writes go x.M(args) of a struct a sync.Mutex guards (RFC 0002,
// step 3b): x's handle cloned into the goroutine, the arguments evaluated
// now.
func (g *gen) goMethod(s *ast.GoStmt, sel *ast.SelectorExpr) {
	m := g.info.Selections[sel].Obj().(*types.Func)
	names, vals, args := g.goArgs(s.Call.Args, g.res.Funcs[m])
	x := g.varName(g.localVar(ast.Unparen(sel.X).(*ast.Ident)))
	g.goBlock([]string{"let " + x + " = " + x + ".clone();"}, names, vals, x+"."+g.funcs[m]+"("+strings.Join(args, ", ")+")")
}

// goBlock writes the block that starts a goroutine calling callee, with
// lets first, then names bound to vals.
func (g *gen) goBlock(lets, names, vals []string, callee string) {
	g.line("{")
	g.ind++
	for _, l := range lets {
		g.line(l)
	}
	switch len(names) {
	case 0:
	case 1:
		g.line("let " + names[0] + " = " + vals[0] + ";")
	default:
		g.line("let (" + strings.Join(names, ", ") + ") = (" + strings.Join(vals, ", ") + ");")
	}
	g.line("rt::go(move || " + callee + ");")
	g.ind--
	g.line("}")
}

// goArgs evaluates a go statement's arguments into the goroutine's own
// locals: their names, values, and the arguments passed to fn.
func (g *gen) goArgs(as []ast.Expr, fn *borrow.Func) (names, vals, args []string) {
	for i, a := range as {
		name := g.lnames.name("", func(string) string { return "arg" + itoa(i) })
		names = append(names, name)
		val := g.value(a).flat()
		if id, ok := ast.Unparen(a).(*ast.Ident); ok && borrow.KindOf(g.typeOf(a)) != borrow.Copy {
			val = g.varName(g.localVar(id)) + ".clone()"
		}
		vals = append(vals, val)
		// A number, bool, string or channel (subset): by value or lent; a
		// constant string is a &str already (clippy's needless_borrow).
		if fn.Params[i].Mode == borrow.Ref && !(g.info.Types[a].Value != nil && isStringType(g.typeOf(a))) {
			args = append(args, "&"+name)
		} else {
			args = append(args, name)
		}
	}
	return names, vals, args
}

// sleep renders time.Sleep(d): a negative or zero d returns at once, as
// in Go.
func (g *gen) sleep(d ast.Expr) node {
	if tv := g.info.Types[d]; tv.Value != nil {
		n := tv.Value.ExactString()
		if strings.HasPrefix(n, "-") {
			n = "0"
		}
		return text("std::thread::sleep(std::time::Duration::from_nanos(" + n + "))")
	}
	return text("std::thread::sleep(std::time::Duration::from_nanos(" + paren(g.value(d), precPostfix) + ".max(0) as u64))")
}

// goLiteral writes lit started as a goroutine by head (rt::go(move or
// wg.go(move): the handles and strings it uses cloned into it first, the
// numbers copied by the move.
func (g *gen) goLiteral(lit *ast.FuncLit, head string) {
	var clones []string
	for _, v := range subset.Goroutines(g.pkg)[lit].Captures {
		if borrow.KindOf(v.Type()) != borrow.Copy || g.clonedClosure(v) {
			clones = append(clones, "let "+g.varName(v)+" = "+g.varName(v)+".clone();")
		}
	}
	if len(clones) == 0 {
		g.closureExpr(head, g.res.Lits[lit], ");")
		return
	}
	g.line("{")
	g.ind++
	for _, c := range clones {
		g.line(c)
	}
	g.closureExpr(head, g.res.Lits[lit], ");")
	g.ind--
	g.line("}")
}

// waitGroupGo writes wg.Go(func() {...}) (Go 1.25): Add(1), the literal
// in a goroutine, then Done.
func (g *gen) waitGroupGo(c *ast.CallExpr) {
	g.rt["WaitGroup"] = true
	wg := g.chanRef(ast.Unparen(c.Fun).(*ast.SelectorExpr).X).flat()
	g.goLiteral(ast.Unparen(c.Args[0]).(*ast.FuncLit), wg+".go(move ")
}
