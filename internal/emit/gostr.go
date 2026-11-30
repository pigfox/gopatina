package emit

import (
	_ "embed"
	"go/ast"
	"go/types"
	"sort"
	"strings"

	"github.com/pigfox/gopatina/internal/borrow"
	"github.com/pigfox/gopatina/internal/subset"
)

// Go strings that may not be valid UTF-8 (RFC 0024): rt::GoStr
// (gostr.rs), the bytes of a Go string as Go has them, for the values the
// subset analysis finds may hold bytes a Rust String cannot
// (subset.GoStrs). Every other string stays a String or a &str.

//go:embed gostr.rs
var goStrRs string

func init() {
	rtItems = append(rtItems, rtItem{name: "GoStr", code: goStrRs})
}

// goStr reports whether v is an rt::GoStr.
func (g *gen) goStr(v *types.Var) bool { return v != nil && subset.GoStrs(g.pkg).Vars[v] }

// isGoStr reports whether e's value is an rt::GoStr.
func (g *gen) isGoStr(e ast.Expr) bool { return subset.GoStrs(g.pkg).Exprs[ast.Unparen(e)] }

// goStrType returns the Rust type of a GoStr passed in mode m: a string
// is never changed through a parameter, so it is borrowed or owned.
func (g *gen) goStrType(m borrow.Mode) string {
	g.rt["GoStr"] = true
	if m == borrow.Ref {
		return "&rt::GoStr"
	}
	return "rt::GoStr"
}

// goStrSeed renders a seed, s[i:j] or string(b): a new rt::GoStr.
func (g *gen) goStrSeed(e ast.Expr) node {
	g.rt["GoStr"] = true
	switch x := ast.Unparen(e).(type) {
	case *ast.SliceExpr:
		bytes := &call{recv: g.goStrBytesOf(x.X), head: ".as_bytes", open: "(", close: ")"}
		return &call{head: "rt::GoStr::slice", open: "(", close: ")", args: append([]node{bytes}, g.window(x)...)}
	}
	c := ast.Unparen(e).(*ast.CallExpr)
	return &call{head: "rt::GoStr::from_bytes", open: "(", close: ")", args: []node{g.ref(c.Args[0])}}
}

// goStrBytesOf renders string expression e as a receiver of .as_bytes():
// a GoStr, a String or a &str.
func (g *gen) goStrBytesOf(e ast.Expr) node {
	if subset.GoStrs(g.pkg).Seeds[ast.Unparen(e)] {
		return g.goStrSeed(e)
	}
	if x, ok := ast.Unparen(e).(*ast.SliceExpr); ok {
		return g.substr(x) // of an ASCII string
	}
	if tv := g.info.Types[e]; tv.Value != nil {
		return g.constant(tv.Value, tv.Type)
	}
	if g.isPlace(e) {
		return g.place(e)
	}
	return g.value(e)
}

// goStrOwned renders e where an owned rt::GoStr is wanted.
func (g *gen) goStrOwned(e ast.Expr) node {
	g.rt["GoStr"] = true
	switch {
	case subset.GoStrs(g.pkg).Seeds[ast.Unparen(e)]:
		return g.goStrSeed(e)
	case g.isGoStr(e):
		return g.owned(e)
	}
	return &call{head: "rt::GoStr::of", open: "(", close: ")", args: []node{g.goStrStr(e)}}
}

// goStrRef renders e where a &rt::GoStr is wanted.
func (g *gen) goStrRef(e ast.Expr) node {
	if g.isGoStr(e) && !subset.GoStrs(g.pkg).Seeds[ast.Unparen(e)] {
		return g.ref(e)
	}
	return &addrOf{"&", g.goStrOwned(e)}
}

// goStrStr renders a valid string expression as a &str.
func (g *gen) goStrStr(e ast.Expr) node {
	if tv := g.info.Types[e]; tv.Value != nil {
		return g.constant(tv.Value, tv.Type)
	}
	if x, ok := ast.Unparen(e).(*ast.SliceExpr); ok {
		return g.substr(x)
	}
	return g.ref(e)
}

// goStrCompare renders a comparison with a GoStr operand: Go compares the
// bytes, as Rust compares two byte slices.
func (g *gen) goStrCompare(e *ast.BinaryExpr) node {
	l := &call{recv: g.goStrBytesOf(e.X), head: ".as_bytes", open: "(", close: ")"}
	r := &call{recv: g.goStrBytesOf(e.Y), head: ".as_bytes", open: "(", close: ")"}
	op := binOps[e.Op]
	return &binary{op: op.op, l: l, r: r, p: op.prec, nonAssoc: true}
}

// ownedTo renders each of rhs where it is stored into the matching lhs.
func (g *gen) ownedTo(lhs, rhs []ast.Expr) []node {
	var ns []node
	for i, r := range rhs {
		if id, ok := lhs[i].(*ast.Ident); ok && g.goStr(g.localVar(id)) {
			ns = append(ns, g.goStrOwned(r))
			continue
		}
		ns = append(ns, g.owned(r))
	}
	return ns
}

// printlnGoStr renders fmt.Println with a GoStr operand: its bytes are
// written as they are (rt::write_bytes).
func (g *gen) printlnGoStr(operands []ast.Expr) node {
	format := strings.Repeat("%v ", len(operands))
	verbs, _ := subset.ParseFormat(strings.TrimSuffix(format, " ") + "\n")
	return g.writeBytes(nil, verbs, operands, "println!")
}

// goStrNotes are -explain's notes on the package's GoStrs: how many, and
// for each the value that may hold bytes that are not valid UTF-8.
func (g *gen) goStrNotes() {
	p := subset.GoStrs(g.pkg)
	var vars []*types.Var
	for v := range p.Vars {
		vars = append(vars, v)
	}
	if len(vars) == 0 {
		return
	}
	sort.Slice(vars, func(i, j int) bool { return vars[i].Pos() < vars[j].Pos() })
	g.notes = append(g.notes, Note{Pos: g.pkg.Fset.Position(vars[0].Pos()), Text: "rt::GoStr strings, holding bytes that may not be valid UTF-8 (RFC 0024): " + itoa(len(vars))})
	for _, v := range vars {
		e := p.Why[v]
		from := "a value"
		switch x := ast.Unparen(e).(type) {
		case *ast.SliceExpr:
			from = "a slice that may cut a UTF-8 sequence"
		case *ast.CallExpr:
			from = "string(b) of bytes"
		case *ast.Ident:
			from = x.Name + ", an rt::GoStr"
		}
		verb := "holds"
		if p.Params[v] {
			verb = "is passed"
		}
		q := g.pkg.Fset.Position(e.Pos())
		g.notes = append(g.notes, Note{Pos: g.pkg.Fset.Position(v.Pos()), Text: v.Name() + " is an rt::GoStr: it " + verb + " " + from + " (" + itoa(q.Line) + ":" + itoa(q.Column) + ")"})
	}
}
