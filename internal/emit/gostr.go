package emit

import (
	_ "embed"
	"go/ast"
	"go/token"
	"go/types"
	"sort"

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
	rtItems = append(rtItems,
		rtItem{name: "GoStr", code: goStrRs},
		rtItem{name: "quote_bytes", deps: []string{"quote", "GoStr"}, code: quoteBytesRs},
	)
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

// goStrSeed renders a seed, s[i:j], string(b) or os.Args[i]: a new
// rt::GoStr.
func (g *gen) goStrSeed(e ast.Expr) node {
	g.rt["GoStr"] = true
	switch x := ast.Unparen(e).(type) {
	case *ast.SliceExpr:
		bytes := &call{recv: g.goStrBytesOf(x.X), head: ".as_bytes", open: "(", close: ")"}
		return &call{head: "rt::GoStr::slice", open: "(", close: ")", args: append([]node{bytes}, g.window(x)...)}
	}
	if ix, ok := ast.Unparen(e).(*ast.IndexExpr); ok {
		// os.Args[i]: Rust's index panic is Go's (rt::panic_message).
		g.rt["os_args"] = true
		return &call{recv: atom{"rt::os_args()[" + g.index(ix.Index) + "]", precPostfix}, head: ".clone", open: "(", close: ")"}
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
		if g.goStrPlace(lhs[i]) {
			ns = append(ns, g.goStrOwned(r))
			continue
		}
		ns = append(ns, g.owned(r))
	}
	return ns
}

// anyGoStr reports whether one of operands is a GoStr.
func (g *gen) anyGoStr(operands []ast.Expr) bool {
	for _, op := range operands {
		if g.isGoStr(op) {
			return true
		}
	}
	return false
}

// fmtGoStr renders a fmt call with a GoStr operand: its parts as bytes,
// written as they are (rt::write_bytes), or for Sprint and its kin made
// into a new GoStr (RFC 0024, step 2).
func (g *gen) fmtGoStr(writer ast.Expr, verbs []subset.Verb, operands []ast.Expr, macro string) node {
	n := g.writeBytes(writer, verbs, operands, macro).(*call)
	if macro != "format!" {
		return n
	}
	g.rt["GoStr"] = true
	return &call{head: "rt::GoStr::concat", open: "(", close: ")", args: n.args[1:]}
}

// goStrVerb renders a string printed with %v, %s, %q, %x or %X as bytes.
func (g *gen) goStrVerb(v subset.Verb, op ast.Expr) node {
	bytes := &call{recv: g.goStrBytesOf(op), head: ".as_bytes", open: "(", close: ")"}
	var s node
	switch v.Verb {
	case 'q':
		g.rt["quote_bytes"] = true
		s = &call{head: "rt::quote_bytes", open: "(", close: ")", args: []node{bytes}}
	case 'x', 'X':
		g.rt["hex_bytes"] = true
		s = &call{head: "rt::hex_bytes", open: "(", close: ")", args: []node{bytes, text(boolLit(v.Verb == 'X')), text("false")}}
	default:
		return bytes
	}
	return &call{recv: s, head: ".as_bytes", open: "(", close: ")"}
}

// goStrConcat renders the concatenation of strings xs, each of which may
// itself be a +, as a new rt::GoStr of their bytes (RFC 0024, step 2).
func (g *gen) goStrConcat(xs []ast.Expr) node {
	g.rt["GoStr"] = true
	var parts []node
	var walk func(x ast.Expr)
	walk = func(x ast.Expr) {
		if b, ok := ast.Unparen(x).(*ast.BinaryExpr); ok && b.Op == token.ADD && g.info.Types[b].Value == nil {
			walk(b.X)
			walk(b.Y)
			return
		}
		parts = append(parts, &call{recv: g.goStrBytesOf(x), head: ".as_bytes", open: "(", close: ")"})
	}
	for _, x := range xs {
		walk(x)
	}
	return &call{head: "rt::GoStr::concat", open: "(", close: ")", args: []node{&call{head: "&", open: "[", close: "]", args: parts, array: true}}}
}

// goStrNotes are -explain's notes on the package's GoStrs: how many, and
// for each the value that may hold bytes that are not valid UTF-8. The
// element and key places of containers count too (the containers' second
// run), each noted where the value that made it one is stored.
func (g *gen) goStrNotes() {
	p := subset.GoStrs(g.pkg)
	var vars []*types.Var
	for v := range p.Vars {
		vars = append(vars, v)
	}
	type place struct {
		pos  token.Pos
		text string
	}
	var places []place
	for _, v := range vars {
		e := p.Why[v]
		from := g.goStrWhy(e)
		if r := p.WhyVar[v]; r != nil && p.Elems[r] {
			from = "an element or a key of a container of rt::GoStr" // a range or a lookup
		} else if r != nil {
			from = "a result of " + p.Results[r] // a multi-value call's
		}
		name, verb := v.Name(), "holds"
		switch {
		case p.Params[v]:
			verb = "is passed"
		case p.Results[v] != "":
			name, verb = p.Results[v]+"'s result", "returns"
		}
		places = append(places, place{v.Pos(), name + " is an rt::GoStr: it " + verb + " " + from + " (" + g.goStrAt(e) + ")"})
	}
	for _, c := range p.Containers {
		typ := types.TypeString(c.Type, types.RelativeTo(g.pkg.Types))
		if c.Elem {
			places = append(places, place{c.ElemWhy.Pos(), "the elements of " + typ + " are rt::GoStr: they hold " + g.goStrWhy(c.ElemWhy) + " (" + g.goStrAt(c.ElemWhy) + ")"})
		}
		if c.Key {
			places = append(places, place{c.KeyWhy.Pos(), "the keys of " + typ + " are rt::GoStr: they hold " + g.goStrWhy(c.KeyWhy) + " (" + g.goStrAt(c.KeyWhy) + ")"})
		}
	}
	if len(places) == 0 {
		return
	}
	sort.SliceStable(places, func(i, j int) bool { return places[i].pos < places[j].pos })
	g.notes = append(g.notes, Note{Pos: g.pkg.Fset.Position(places[0].pos), Text: "rt::GoStr strings, holding bytes that may not be valid UTF-8 (RFC 0024): " + itoa(len(places))})
	for _, pl := range places {
		g.notes = append(g.notes, Note{Pos: g.pkg.Fset.Position(pl.pos), Text: pl.text})
	}
}

// goStrWhy describes value e, stored in a GoStr.
func (g *gen) goStrWhy(e ast.Expr) string {
	from := "a value"
	switch x := ast.Unparen(e).(type) {
	case *ast.SliceExpr:
		from = "a slice that may cut a UTF-8 sequence"
	case *ast.CallExpr:
		from = "string(b) of bytes"
		if !subset.GoStrs(g.pkg).Seeds[x] {
			from = "a call's result"
		}
	case *ast.BinaryExpr:
		from = "a concatenation"
	case *ast.Ident:
		from = x.Name + ", an rt::GoStr"
	case *ast.IndexExpr:
		from = "an element, an rt::GoStr"
	}
	return from
}

// goStrAt is e's line and column.
func (g *gen) goStrAt(e ast.Expr) string {
	q := g.pkg.Fset.Position(e.Pos())
	return itoa(q.Line) + ":" + itoa(q.Column)
}

const quoteBytesRs = `/// Go's strconv.Quote of a string's bytes, which fmt's %q prints: as
/// quote, with each byte that does not begin a valid UTF-8 sequence
/// escaped as \xNN.
pub fn quote_bytes(b: &[u8]) -> String {
    let mut out = String::from("\"");
    let mut i = 0;
    while i < b.len() {
        let (r, w) = decode_rune(&b[i..]);
        if r == 0xfffd && w == 1 {
            out.push_str(&format!("\\x{:02x}", b[i]));
        } else {
            let q = quote(std::str::from_utf8(&b[i..i + w]).unwrap());
            out.push_str(&q[1..q.len() - 1]);
        }
        i += w;
    }
    out.push('"');
    out
}
`

// goStrPlace reports whether e, stored into, is a GoStr local, global,
// field or element.
func (g *gen) goStrPlace(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.IndexExpr:
		return g.elemGoStr(g.typeOf(x.X))
	case *ast.Ident:
		if v := g.globalOf(x); v != nil {
			return g.goStr(v) // RFC 0024, the containers' third run
		}
		return g.goStr(g.localVar(x))
	case *ast.SelectorExpr:
		if v := g.globalOf(x); v != nil {
			return g.goStr(v) // pkg.V
		}
		if s := g.info.Selections[x]; s != nil {
			v, _ := s.Obj().(*types.Var)
			return g.goStr(v)
		}
	}
	return false
}

// elemGoStr reports whether the elements of slice, array or map type t
// (a pointer to an array is its array) are rt::GoStr, and keyGoStr
// whether the keys of map type t are (RFC 0024, the containers' second
// run).
func (g *gen) elemGoStr(t types.Type) bool {
	e, _ := subset.GoStrs(g.pkg).Container(t)
	return e
}

func (g *gen) keyGoStr(t types.Type) bool {
	_, k := subset.GoStrs(g.pkg).Container(t)
	return k
}

// elemRust returns the Rust type of the elements of container type t,
// whose Go element type is elem; keyRust of its keys, key.
func (g *gen) elemRust(t, elem types.Type) string {
	if g.elemGoStr(t) {
		return g.goStrType(borrow.Owned)
	}
	return g.rustType(elem)
}

func (g *gen) keyRust(t, key types.Type) string {
	if g.keyGoStr(t) {
		return g.goStrType(borrow.Owned)
	}
	return g.rustType(key)
}

// elemOwned renders e stored as an element of container type t, and
// keyOwned as a key of map type t.
func (g *gen) elemOwned(t types.Type, e ast.Expr) node {
	if g.elemGoStr(t) {
		return g.goStrOwned(e)
	}
	return g.owned(e)
}

func (g *gen) keyOwned(t types.Type, e ast.Expr) node {
	if g.keyGoStr(t) {
		return g.goStrOwned(e)
	}
	return g.owned(e)
}

// elemZero renders the zero value of an element of container type t,
// whose Go element type is elem.
func (g *gen) elemZero(t, elem types.Type) node {
	if g.elemGoStr(t) {
		return text(g.goStrType(borrow.Owned) + "::default()")
	}
	return g.typedZero(elem)
}
