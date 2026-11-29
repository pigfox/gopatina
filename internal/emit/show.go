package emit

import (
	"go/ast"
	"go/types"
	"sort"
	"strings"
)

// showKey is a struct type printed with %v, or with %+v (plus), which
// names each field.
type showKey struct {
	obj  *types.TypeName
	plus bool
}

// showFnOf names the function that renders %v of a struct of named type t,
// or %+v with plus (show_<type>_plus), and records that structShowItems
// writes it.
func (g *gen) showFnOf(t types.Type, plus bool) string {
	k := showKey{types.Unalias(t).(*types.Named).Obj(), plus}
	if name, ok := g.shows[k]; ok {
		return name
	}
	if g.shows == nil {
		g.shows = map[showKey]string{}
	}
	taken := map[string]bool{}
	for _, n := range g.funcs {
		taken[n] = true
	}
	for _, n := range g.shows {
		taken[n] = true
	}
	name := "show_" + strings.ToLower(g.types[k.obj])
	if plus {
		name += "_plus"
	}
	for taken[name] {
		name += "_"
	}
	g.shows[k] = name
	return name
}

// structShowItems writes a show_ function for each struct type printed
// with %v or %+v: fmt's {f1 f2 ...}, or {Name1:f1 Name2:f2 ...}, each field
// by its own %v (the checker has limited them to the printable basic types,
// slices of them and such structs). A nested struct's function is written
// too.
func (g *gen) structShowItems() {
	written := map[showKey]bool{}
	for {
		var next []showKey
		for k := range g.shows {
			if !written[k] {
				next = append(next, k)
			}
		}
		if len(next) == 0 {
			g.ptrShowImpls()
			return
		}
		sort.Slice(next, func(i, j int) bool { return g.shows[next[i]] < g.shows[next[j]] })
		for _, k := range next {
			written[k] = true
			g.structShow(k)
		}
	}
}

// ptrShowImpls writes, for each struct type printed through a pointer,
// rt::PtrShow for the struct itself: an owned pointer that is never nil
// is held unboxed, as the struct (RFC 0017).
func (g *gen) ptrShowImpls() {
	var objs []*types.TypeName
	for obj := range g.ptrShows {
		objs = append(objs, obj)
	}
	sort.Slice(objs, func(i, j int) bool { return g.types[objs[i]] < g.types[objs[j]] })
	for _, obj := range objs {
		name := g.rustType(obj.Type())
		if g.out.Len() > 0 {
			g.line("")
		}
		g.line("impl rt::PtrShow<" + name + "> for " + name + " {")
		g.line("    fn shown(&self) -> Option<&" + name + "> {")
		g.line("        Some(self)")
		g.line("    }")
		g.line("}")
	}
}

// structShow writes the show_ function of struct type k.obj.
func (g *gen) structShow(k showKey) {
	obj := k.obj
	t := obj.Type()
	st := t.Underlying().(*types.Struct)
	if g.out.Len() > 0 {
		g.line("")
	}
	if k.plus {
		g.line("/// %+v of a " + obj.Name() + ": {Name1:f1 Name2:f2 ...}, each field by its %+v.")
	} else {
		g.line("/// %v of a " + obj.Name() + ": {f1 f2 ...}, each field by its %v.")
	}
	g.line("fn " + g.shows[k] + "(s: &" + g.rustType(t) + ") -> String {")
	g.ind++
	if st.NumFields() == 0 {
		g.line("String::from(\"{}\")")
	} else {
		holes := make([]string, st.NumFields())
		args := []node{}
		for i := 0; i < st.NumFields(); i++ {
			f := st.Field(i)
			holes[i] = "{}"
			if k.plus {
				holes[i] = f.Name() + ":{}"
			}
			args = append(args, g.showField(f.Type(), "s."+g.fields[f], k.plus))
		}
		format := text("\"{{" + strings.Join(holes, " ") + "}}\"")
		g.stmtLine("", &call{head: "format!", open: "(", close: ")", args: append([]node{format}, args...)}, "")
	}
	g.ind--
	g.line("}")
}

// showField renders %v of the field at place p, of type t, as a Display;
// %+v with plus, which names a nested struct's fields too.
func (g *gen) showField(t types.Type, p string, plus bool) node {
	switch u := t.Underlying().(type) {
	case *types.Struct:
		return &call{head: g.showFnOf(t, plus), open: "(", close: ")", args: []node{text("&" + p)}}
	case *types.Slice:
		g.rt["show_slice"] = true
		return &call{head: "rt::show_slice", open: "(", close: ")", args: []node{text("&" + p), text("|e| " + g.show(u.Elem(), "e"))}}
	}
	switch b := t.Underlying().(*types.Basic); {
	case b.Kind() == types.Float32:
		g.rt["Float32"] = true
		return &call{head: "rt::Float32", open: "(", close: ")", args: []node{text(p)}}
	case b.Info()&types.IsFloat != 0:
		g.rt["Float"] = true
		return &call{head: "rt::Float", open: "(", close: ")", args: []node{text(p)}}
	}
	return text(p)
}

// ptrStructShow renders %v (or %+v, with plus) of e, a pointer of type t to
// a struct fmt prints at the top level as & and the struct's %v, or <nil>
// for nil (subset.PtrStructPrint).
func (g *gen) ptrStructShow(p node, t types.Type, plus bool) node {
	g.rt["show_ptr"] = true
	elem := t.Underlying().(*types.Pointer).Elem()
	if g.ptrShows == nil {
		g.ptrShows = map[*types.TypeName]bool{}
	}
	g.ptrShows[types.Unalias(elem).(*types.Named).Obj()] = true
	return &call{head: "rt::show_ptr", open: "(", close: ")", args: []node{p, text(g.showFnOf(elem, plus))}}
}

// tuplePrint writes fmt.Print(f()) or fmt.Println(f()), s, of a call f()
// with several results (the checker allows it only as a statement): the
// results bound to locals, then printed as operands. It reports whether s
// is one.
func (g *gen) tuplePrint(s ast.Stmt) bool {
	es, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := ast.Unparen(es.X).(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	tup, ok := g.info.Types[call.Args[0]].Type.(*types.Tuple)
	if !ok {
		return false
	}
	var names []string
	var ids []ast.Expr
	for i := 0; i < tup.Len(); i++ {
		name := g.lnames.name("", func(string) string { return "result" + itoa(i) })
		names = append(names, name)
		id := &ast.Ident{Name: name, NamePos: call.Args[0].Pos()}
		g.info.Types[id] = types.TypeAndValue{Type: tup.At(i).Type()}
		g.temps[id] = name
		ids = append(ids, id)
	}
	g.stmtLine("let ("+strings.Join(names, ", ")+") = ", g.value(call.Args[0]), ";")
	g.stmt(&ast.ExprStmt{X: &ast.CallExpr{Fun: call.Fun, Lparen: call.Lparen, Args: ids, Rparen: call.Rparen}})
	return true
}
