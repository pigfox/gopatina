// Package mono expands a package's generic functions into one ordinary
// function per instantiation, in Go source (RFC 0022, step 1).
//
// The package is type-checked first. Expand then finds every
// instantiation of the package's own generic functions, writes each
// instance out again with its type arguments in place of the type
// parameters, and renames every use. The caller type-checks the expanded
// files again, and the rest of the pipeline sees only ordinary Go.
//
// The instances go into one more file of the package, FileName. Every
// instance there, and every renamed use in the program's own files, is
// followed by a /*line*/ directive, so a position in the expanded source
// is the generic source's position. A generic function the program never
// instantiates is blanked out where it is, keeping every other position,
// and gives no Rust, as gc gives no code (decision 4). So is a generic type
// nothing instantiates; one that is instantiated stays, for step 2.
//
// Two rules keep the expansion Go's meaning. A conversion of a constant to
// a type parameter, T(100), is not a constant in Go, so it is written as a
// call of an identity function of the type argument (decision 2) instead
// of int8(100), which would be one. And an instance's name comes from its
// function's name and its type arguments, made unique against every name
// the package declares (decision 3).
package mono

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
	"strings"
)

// FileName is the file of the package that holds the instances.
const FileName = "gopatina_instances.go"

// Budget is the most instances a package may have (the RFC's instance
// budget).
const Budget = 512

// maxName is the longest instance name; a longer one is cut, and a hash of
// the instance added.
const maxName = 60

// An Instance is one instantiation of a generic function.
type Instance struct {
	Name string // its name in the expanded source
	Of   string // the generic function with its type arguments: Index[[]byte]
	// Start and End are the byte offsets of its declaration in FileName.
	Start, End int
}

// An Expansion is the expanded files of a package.
type Expansion struct {
	// Srcs holds every file of the package by name, the changed ones
	// changed, and FileName.
	Srcs      map[string][]byte
	File      string // FileName's path
	Instances []Instance
	// Identities are the names of the identity functions that keep a
	// constant converted to a type parameter a run-time value.
	Identities map[string]bool
}

// A Refusal is an instantiation Expand cannot write out.
type Refusal struct {
	Pos  token.Pos
	What string
}

// Expand expands the generic functions of a type-checked package, whose
// files are files (each named as in srcs) and whose info has Instances.
// It returns nil when the package declares no generic function or type.
// Library packages keep their exported generic functions (decision 6), for
// the subset to refuse.
func Expand(fset *token.FileSet, files []*ast.File, info *types.Info, tpkg *types.Package, srcs map[string][]byte, library bool) (*Expansion, []Refusal) {
	x := &expander{fset: fset, info: info, tpkg: tpkg, srcs: srcs, files: files, identityKeys: map[string]string{}, funcs: map[*types.Func]*ast.FuncDecl{}, fileOf: map[ast.Node]*ast.File{}, byKey: map[string]*inst{}, taken: map[string]bool{}, identities: map[string]string{}, imports: map[string]string{}, realName: map[string]string{}}
	// The generic types something instantiates: a use inside the type's
	// own declaration or methods, such as a receiver List[T], does not
	// count.
	own := map[*types.TypeName][]ast.Node{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					tn := recvType(info, d)
					own[tn] = append(own[tn], d)
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok {
						tn := info.Defs[ts.Name].(*types.TypeName)
						own[tn] = append(own[tn], ts)
					}
				}
			}
		}
	}
	typeUsed := map[*types.TypeName]bool{}
	for id, in := range info.Instances {
		n, ok := in.Type.(*types.Named)
		if !ok {
			continue
		}
		tn, inOwn := n.Origin().Obj(), false
		for _, d := range own[tn] {
			inOwn = inOwn || d.Pos() <= id.Pos() && id.Pos() < d.End()
		}
		typeUsed[tn] = typeUsed[tn] || !inOwn
	}
	// The generic declarations: those that stay (a library's exported
	// generic functions, and generic types something instantiates, with
	// their methods: decision 6 and step 2), and the rest, blanked out.
	var kept, blank []ast.Node
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					if tn := recvType(info, d); isGenericType(tn) {
						x.fileOf[d] = f
						if typeUsed[tn] {
							kept = append(kept, d)
						} else {
							blank = append(blank, d) // a method of a generic type nothing uses
						}
					}
					continue
				}
				if d.Type.TypeParams == nil {
					continue
				}
				x.fileOf[d] = f
				if library && d.Name.IsExported() {
					kept = append(kept, d)
					continue
				}
				x.funcs[info.Defs[d.Name].(*types.Func)] = d
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok && ts.TypeParams != nil {
						x.fileOf[d] = f
						if !typeUsed[info.Defs[ts.Name].(*types.TypeName)] && len(d.Specs) == 1 {
							blank = append(blank, d)
						} else {
							kept = append(kept, d)
						}
					}
				}
			}
		}
	}
	// A generic function that kept code uses stays too, still written out
	// for its uses elsewhere.
	stays := map[*types.Func]bool{}
	for i := 0; i < len(kept); i++ {
		ast.Inspect(kept[i], func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if fn := x.generic(id); fn != nil && !stays[fn] {
					stays[fn] = true
					kept = append(kept, x.funcs[fn])
				}
			}
			return true
		})
	}
	var fns []*types.Func
	for fn := range x.funcs {
		fns = append(fns, fn)
	}
	sort.Slice(fns, func(i, j int) bool { return fns[i].Pos() < fns[j].Pos() })
	for _, fn := range fns {
		if !stays[fn] {
			blank = append(blank, x.funcs[fn])
		}
	}
	x.generics = append(append([]ast.Node(nil), kept...), blank...)
	blank = append(blank, x.constraints(files, kept, blank)...)
	x.blank = blank
	for id, obj := range info.Defs {
		if obj != nil {
			x.taken[id.Name] = true
		}
	}
	// The instantiations outside generic functions, in source order.
	var roots []*ast.Ident
	for id := range info.Instances {
		if fn := x.generic(id); fn != nil && !x.inGeneric(id) {
			roots = append(roots, id)
		}
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].Pos() < roots[j].Pos() })
	if len(blank) == 0 && len(roots) == 0 {
		return nil, nil // no generic code, or only a library's, kept
	}
	var refusals []Refusal
	edits := map[*ast.File][]edit{}
	for _, id := range roots {
		in, r := x.instance(id, x.generic(id), info.Instances[id].TypeArgs, nil)
		if r != nil {
			refusals = append(refusals, *r)
			continue
		}
		f := x.fileContaining(files, id)
		edits[f] = append(edits[f], x.useEdit(id, in.name))
	}
	// Each instance, written out, may instantiate more.
	var out bytes.Buffer
	var instances []Instance
	var body bytes.Buffer
	for i := 0; i < len(x.order); i++ {
		in := x.order[i]
		if len(x.order) > Budget {
			refusals = append(refusals, Refusal{in.pos, fmt.Sprintf("a program with more than %d instances of generic functions (RFC 0022)", Budget)})
			break
		}
		head, text, r := x.write(in)
		if r != nil {
			refusals = append(refusals, *r)
			continue
		}
		body.WriteString(head)
		start := body.Len()
		body.WriteString(text)
		instances = append(instances, Instance{Name: in.name, Of: in.of, Start: start, End: body.Len()})
		body.WriteString("\n")
	}
	if len(refusals) > 0 {
		return nil, refusals
	}
	exp := &Expansion{Srcs: map[string][]byte{}, Identities: map[string]bool{}}
	for _, f := range files {
		name := fset.Position(f.Package).Filename
		src := srcs[name]
		var es []edit
		for _, d := range blank {
			if x.fileOf[d] == f {
				es = append(es, edit{from: x.offset(d.Pos()), to: x.offset(d.End()), blank: true})
			}
		}
		for _, e := range edits[f] {
			e.from, e.to = x.offset(token.Pos(e.from)), x.offset(token.Pos(e.to))
			es = append(es, e)
		}
		for _, spec := range x.unusedImports(f) {
			es = append(es, edit{from: x.offset(spec.Pos()), to: x.offset(spec.End()), blank: true})
		}
		if len(es) == 0 {
			exp.Srcs[name] = src
			continue
		}
		exp.Srcs[name] = []byte(apply(src, es, func(off int) string { return x.directive(f, off) }))
		if exp.File == "" {
			exp.File = name[:strings.LastIndex(name, "/")+1] + FileName
		}
	}
	// The instances file: the imports the instances use, the identity
	// functions, then the instances.
	fmt.Fprintf(&out, "// Code generated by gopatina from the program's generic functions (RFC 0022). DO NOT EDIT.\n\npackage %s\n", tpkg.Name())
	var paths []string
	for p := range x.imports {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if name := x.imports[p]; name != x.realName[p] {
			fmt.Fprintf(&out, "\nimport %s %q\n", name, p)
		} else {
			fmt.Fprintf(&out, "\nimport %q\n", p)
		}
	}
	var ids []string
	for n := range x.identities {
		ids = append(ids, n)
	}
	sort.Strings(ids)
	for _, n := range ids {
		fmt.Fprintf(&out, "\nfunc %s(x %s) %s { return x }\n", n, x.identities[n], x.identities[n])
		exp.Identities[n] = true
	}
	out.WriteString("\n")
	base := out.Len()
	out.Write(body.Bytes())
	for i := range instances {
		instances[i].Start += base
		instances[i].End += base
	}
	exp.Srcs[exp.File] = out.Bytes()
	exp.Instances = instances
	return exp, nil
}

type expander struct {
	fset       *token.FileSet
	info       *types.Info
	tpkg       *types.Package
	srcs       map[string][]byte
	files      []*ast.File
	funcs      map[*types.Func]*ast.FuncDecl // the generic functions to expand
	blank      []ast.Node                    // the declarations blanked out
	generics   []ast.Node                    // every generic declaration
	fileOf     map[ast.Node]*ast.File
	byKey      map[string]*inst
	order      []*inst
	taken      map[string]bool   // every name the package declares, and the names given
	identities map[string]string // identity functions: name to type
	imports    map[string]string // the instances file's imports: path to name
	realName   map[string]string // each imported package's own name, by path
	// identityKeys are the identity functions' type parameters and types.
	identityKeys map[string]string
}

// An inst is one instance to write out.
type inst struct {
	fn   *types.Func
	args []types.Type
	name string
	of   string
	pos  token.Pos // where it was first instantiated
}

// An edit replaces src[from:to] with text, or blanks it.
type edit struct {
	from, to int
	text     string
	blank    bool
}

// constraints returns the declarations of interfaces with a type set
// (constraints such as ~int | ~int64) that nothing but declarations
// blanked out uses, a constraint embedded in a constraint blanked out
// included: once those are gone, nothing does. An interface a kept
// declaration uses, or declared with others, stays.
func (x *expander) constraints(files []*ast.File, kept, blank []ast.Node) []ast.Node {
	within := func(ds []ast.Node, p token.Pos) bool {
		for _, d := range ds {
			if d.Pos() <= p && p < d.End() {
				return true
			}
		}
		return false
	}
	var cands []*ast.GenDecl
	for _, f := range files {
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.TYPE || len(g.Specs) != 1 {
				continue
			}
			tn := x.info.Defs[g.Specs[0].(*ast.TypeSpec).Name].(*types.TypeName)
			if it, ok := tn.Type().Underlying().(*types.Interface); ok && !it.IsMethodSet() {
				x.fileOf[g] = f
				cands = append(cands, g)
			}
		}
	}
	gone := map[*ast.GenDecl]bool{}
	var out []ast.Node
	for changed := true; changed; {
		changed = false
		for _, g := range cands {
			if gone[g] {
				continue
			}
			tn := x.info.Defs[g.Specs[0].(*ast.TypeSpec).Name]
			used := false
			for id, obj := range x.info.Uses {
				if obj == tn && (within(kept, id.Pos()) || !within(blank, id.Pos()) && !within(out, id.Pos())) {
					used = true
				}
			}
			if !used {
				gone[g], changed = true, true
				out = append(out, g)
			}
		}
	}
	return out
}

// unusedImports returns the imports of f that only the declarations
// blanked out use, which Go would refuse once they are gone. An import
// alone in its declaration is blanked with the declaration.
func (x *expander) unusedImports(f *ast.File) []ast.Node {
	used := map[*types.PkgName]bool{}
	for id, obj := range x.info.Uses {
		pn, ok := obj.(*types.PkgName)
		if !ok || id.Pos() < f.FileStart || id.Pos() > f.FileEnd {
			continue
		}
		in := false
		for _, d := range x.blank {
			if d.Pos() <= id.Pos() && id.Pos() < d.End() {
				in = true
			}
		}
		used[pn] = used[pn] || !in
	}
	var out []ast.Node
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok || g.Tok != token.IMPORT {
			continue
		}
		var gone []ast.Node
		for _, spec := range g.Specs {
			is := spec.(*ast.ImportSpec)
			obj := x.info.Defs[is.Name]
			if is.Name == nil {
				obj = x.info.Implicits[is]
			}
			if pn, ok := obj.(*types.PkgName); ok && !used[pn] {
				gone = append(gone, spec) // used only where blanked: Go refuses an import never used
			}
		}
		if len(gone) == len(g.Specs) && len(gone) > 0 {
			gone = []ast.Node{g}
		}
		out = append(out, gone...)
	}
	return out
}

// generic returns the generic function of the package that id
// instantiates, or nil.
func (x *expander) generic(id *ast.Ident) *types.Func {
	fn, ok := x.info.Uses[id].(*types.Func)
	if !ok {
		return nil
	}
	fn = fn.Origin()
	if x.funcs[fn] == nil {
		return nil
	}
	return fn
}

// inGeneric reports whether id is inside a generic declaration, where
// what it instantiates is in terms of type parameters.
func (x *expander) inGeneric(id *ast.Ident) bool {
	for _, d := range x.generics {
		if d.Pos() <= id.Pos() && id.Pos() < d.End() {
			return true
		}
	}
	return false
}

func (x *expander) fileContaining(files []*ast.File, id *ast.Ident) *ast.File {
	i := sort.Search(len(files), func(i int) bool { return files[i].FileEnd >= id.Pos() })
	return files[i] // the files are in the file set's order
}

func (x *expander) offset(p token.Pos) int { return x.fset.File(p).Offset(p) }

// directive returns the /*line*/ comment giving the position of offset off
// in f's file.
func (x *expander) directive(f *ast.File, off int) string {
	tf := x.fset.File(f.Package)
	p := tf.Position(tf.Pos(off))
	return fmt.Sprintf("/*line %s:%d:%d*/", p.Filename, p.Line, p.Column)
}

// instance returns the instance of fn with args, made and queued when it
// is new. sub maps the type parameters of the function being expanded,
// for args written in terms of them.
func (x *expander) instance(at *ast.Ident, fn *types.Func, targs *types.TypeList, sub map[*types.TypeParam]types.Type) (*inst, *Refusal) {
	var args []types.Type
	var strs []string
	for i := range targs.Len() {
		t := subst(targs.At(i), sub)
		if what := x.unwritable(t); what != "" {
			return nil, &Refusal{at.Pos(), fmt.Sprintf("a type argument %s (RFC 0022)", what)}
		}
		args = append(args, t)
		strs = append(strs, types.TypeString(t, x.qualifier))
	}
	of := fn.Name() + "[" + strings.Join(strs, ", ") + "]"
	if in := x.byKey[of]; in != nil {
		return in, nil
	}
	parts := []string{fn.Name()}
	for _, t := range args {
		parts = append(parts, x.ident(t))
	}
	in := &inst{fn: fn, args: args, of: of, pos: at.Pos(), name: x.unique(strings.Join(parts, "_"), of)}
	x.byKey[of] = in
	x.order = append(x.order, in)
	return in, nil
}

// unique returns name, or name with a number, that no declaration of the
// package and no other instance has. A name past maxName is cut, with a
// hash of key, the instance, added.
func (x *expander) unique(name, key string) string {
	if len(name) > maxName {
		sum := sha256.Sum256([]byte(key))
		name = name[:maxName-9] + "_" + hex.EncodeToString(sum[:4])
	}
	n := name
	for i := 2; x.taken[n]; i++ {
		n = fmt.Sprintf("%s_%d", name, i)
	}
	x.taken[n] = true
	return n
}

// qualifier writes a type of another package with its name, and imports
// that package into the instances file.
func (x *expander) qualifier(p *types.Package) string {
	if p == x.tpkg {
		return ""
	}
	x.imports[p.Path()] = p.Name()
	x.realName[p.Path()] = p.Name()
	return p.Name()
}

// unwritable says why t cannot be written in the instances file, or "".
func (x *expander) unwritable(t types.Type) string {
	why := ""
	walk(t, func(t types.Type) {
		var obj *types.TypeName
		switch t := t.(type) {
		case *types.Named:
			obj = t.Obj()
		case *types.Alias:
			obj = t.Obj()
		}
		if obj == nil || why != "" {
			return
		}
		switch {
		case obj.Pkg() != nil && obj.Parent() != obj.Pkg().Scope():
			why = "declared inside a function, " + obj.Name()
		case obj.Pkg() != nil && obj.Pkg() != x.tpkg && !obj.Exported():
			why = "of an unexported type of another package, " + obj.Name()
		}
	})
	return why
}

// walk calls f with t and each type t is made of.
func walk(t types.Type, f func(types.Type)) {
	f(t)
	switch t := t.(type) {
	case *types.Named:
		for i := range t.TypeArgs().Len() {
			walk(t.TypeArgs().At(i), f)
		}
	case *types.Pointer:
		walk(t.Elem(), f)
	case *types.Slice:
		walk(t.Elem(), f)
	case *types.Array:
		walk(t.Elem(), f)
	case *types.Chan:
		walk(t.Elem(), f)
	case *types.Map:
		walk(t.Key(), f)
		walk(t.Elem(), f)
	case *types.Struct:
		for i := range t.NumFields() {
			walk(t.Field(i).Type(), f)
		}
	case *types.Signature:
		for _, tu := range []*types.Tuple{t.Params(), t.Results()} {
			for i := range tu.Len() {
				walk(tu.At(i).Type(), f)
			}
		}
	}
}

// ident writes t as part of an identifier.
func (x *expander) ident(t types.Type) string {
	switch t := t.(type) {
	case *types.Basic:
		return t.Name()
	case *types.Named:
		s := t.Obj().Name()
		if p := t.Obj().Pkg(); p != nil && p != x.tpkg {
			s = p.Name() + "_" + s
		}
		for i := range t.TypeArgs().Len() {
			s += "_" + x.ident(t.TypeArgs().At(i))
		}
		return s
	case *types.Alias:
		return x.ident(types.Unalias(t))
	case *types.Pointer:
		return "ptr_" + x.ident(t.Elem())
	case *types.Slice:
		return "slice_" + x.ident(t.Elem())
	case *types.Array:
		return fmt.Sprintf("array%d_%s", t.Len(), x.ident(t.Elem()))
	case *types.Map:
		return "map_" + x.ident(t.Key()) + "_" + x.ident(t.Elem())
	case *types.Chan:
		return "chan_" + x.ident(t.Elem())
	case *types.Interface:
		if t.Empty() {
			return "any"
		}
		return "iface"
	case *types.Signature:
		return "func"
	}
	return "struct"
}

// useEdit renames a use of an instance outside generic code, with its
// explicit type arguments, if any, taken out.
func (x *expander) useEdit(id *ast.Ident, name string) edit {
	from, to := id.Pos(), id.End()
	if e := x.explicit(id); e != nil {
		to = e.End()
	}
	return edit{from: int(from), to: int(to), text: name}
}

// explicit returns the index expression around id giving its type
// arguments, as in Index[int], or nil.
func (x *expander) explicit(id *ast.Ident) ast.Expr {
	var found ast.Expr
	for _, f := range x.files {
		ast.Inspect(f, func(n ast.Node) bool {
			if found != nil || n == nil || n.Pos() > id.Pos() || n.End() < id.End() {
				return false
			}
			switch e := n.(type) {
			case *ast.IndexExpr:
				if e.X == id {
					found = e
				}
			case *ast.IndexListExpr:
				if e.X == id {
					found = e
				}
			}
			return true
		})
	}
	return found
}

// write returns instance in, after its doc comment and the directive
// giving its position, head: its function's declaration with the type
// parameters' list taken out, its name changed, each type parameter
// replaced by its type argument, each constant converted to one by an
// identity call, and each instantiation in it by its instance's name.
func (x *expander) write(in *inst) (head, text string, _ *Refusal) {
	d := x.funcs[in.fn]
	sub := map[*types.TypeParam]types.Type{}
	tps := in.fn.Signature().TypeParams()
	for i := range tps.Len() {
		sub[tps.At(i)] = in.args[i]
	}
	file := x.fileOf[d]
	var es []edit
	es = append(es, edit{from: x.offset(d.Name.Pos()), to: x.offset(d.Type.TypeParams.Closing) + 1, text: in.name})
	var refusal *Refusal
	skip := map[*ast.Ident]bool{}
	ast.Inspect(d, func(n ast.Node) bool {
		if n == d.Type.TypeParams || refusal != nil {
			return false
		}
		switch e := n.(type) {
		case *ast.IndexExpr, *ast.IndexListExpr:
			// An instantiation with explicit type arguments is renamed
			// whole, so the type parameters in its brackets are not.
			var fun ast.Expr
			if ix, ok := e.(*ast.IndexExpr); ok {
				fun = ix.X
			} else {
				fun = e.(*ast.IndexListExpr).X
			}
			if id, ok := fun.(*ast.Ident); ok && x.generic(id) != nil {
				inner, r := x.instance(id, x.generic(id), x.info.Instances[id].TypeArgs, sub)
				if r != nil {
					refusal = r
					return false
				}
				es = append(es, edit{from: x.offset(id.Pos()), to: x.offset(n.End()), text: inner.name})
				return false
			}
		case *ast.CallExpr:
			if id, ok := ast.Unparen(e.Fun).(*ast.Ident); ok && len(e.Args) == 1 && x.info.Types[e.Args[0]].Value != nil {
				if tp := x.typeParam(id, sub); tp != nil {
					es = append(es, edit{from: x.offset(id.Pos()), to: x.offset(id.End()), text: x.identity(id.Name, sub[tp])})
					skip[id] = true
				}
			}
		case *ast.Ident:
			if skip[e] || e == d.Name {
				return true
			}
			if tp := x.typeParam(e, sub); tp != nil {
				es = append(es, edit{from: x.offset(e.Pos()), to: x.offset(e.End()), text: x.typeText(sub[tp])})
				return true
			}
			if fn := x.generic(e); fn != nil { // inferred: Id(x)
				inner, r := x.instance(e, fn, x.info.Instances[e].TypeArgs, sub)
				if r != nil {
					refusal = r
					return false
				}
				es = append(es, edit{from: x.offset(e.Pos()), to: x.offset(e.End()), text: inner.name})
			}
			if pn, ok := x.info.Uses[e].(*types.PkgName); ok {
				x.imports[pn.Imported().Path()] = pn.Name()
				x.realName[pn.Imported().Path()] = pn.Imported().Name()
			}
		}
		return true
	})
	if refusal != nil {
		return "", "", refusal
	}
	src := x.fileSrc(file)
	start, end := x.offset(d.Pos()), x.offset(d.End())
	for i := range es {
		es[i].from -= start
		es[i].to -= start
	}
	text = apply(src[start:end], es, func(off int) string { return x.directive(file, start+off) })
	p := x.fset.Position(d.Pos())
	return fmt.Sprintf("// %s, written out (RFC 0022).\n//line %s:%d:%d\n", in.of, p.Filename, p.Line, p.Column), text, nil
}

// fileSrc returns the source of f, from the file set's view of it.
func (x *expander) fileSrc(f *ast.File) []byte { return x.srcs[x.fset.Position(f.Package).Filename] }

// typeParam returns the type parameter of the function being expanded
// that id names, or nil.
func (x *expander) typeParam(id *ast.Ident, sub map[*types.TypeParam]types.Type) *types.TypeParam {
	tn, ok := x.info.Uses[id].(*types.TypeName)
	if !ok {
		return nil
	}
	tp, ok := tn.Type().(*types.TypeParam)
	if !ok || sub[tp] == nil {
		return nil
	}
	return tp
}

// typeText writes t where a type parameter was, in parentheses where the
// type would otherwise bind differently (*T, func, chan).
func (x *expander) typeText(t types.Type) string {
	s := types.TypeString(t, x.qualifier)
	if strings.HasPrefix(s, "*") || strings.HasPrefix(s, "func") || strings.HasPrefix(s, "chan") || strings.HasPrefix(s, "<-") {
		return "(" + s + ")"
	}
	return s
}

// identity returns the identity function converting a constant to t, for
// the type parameter named param (decision 2).
func (x *expander) identity(param string, t types.Type) string {
	key := param + "\x00" + types.TypeString(t, x.qualifier)
	for n, k := range x.identityKeys {
		if k == key {
			return n
		}
	}
	n := x.unique(strings.ToLower(param[:1])+param[1:]+"_"+x.ident(t), key) // unexported, so never in a library's API
	x.identityKeys[n] = key
	x.identities[n] = x.typeText(t)
	return n
}

// apply makes the edits to src, each followed by the directive dir gives
// for the offset after it. Edits are sorted and do not overlap; a blank
// keeps the newlines it covers.
func apply(src []byte, es []edit, dir func(off int) string) string {
	sort.Slice(es, func(i, j int) bool { return es[i].from < es[j].from })
	var b strings.Builder
	at := 0
	for _, e := range es {
		b.Write(src[at:e.from])
		if e.blank {
			for _, c := range src[e.from:e.to] {
				if c == '\n' {
					b.WriteByte('\n')
				} else {
					b.WriteByte(' ')
				}
			}
		} else {
			b.WriteString(e.text)
			b.WriteString(dir(e.to))
		}
		at = e.to
	}
	b.Write(src[at:])
	return b.String()
}

// recvType returns the named type of method d's receiver, which Go
// declares in the package.
func recvType(info *types.Info, d *ast.FuncDecl) *types.TypeName {
	t := info.Defs[d.Name].(*types.Func).Signature().Recv().Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	return t.(*types.Named).Origin().Obj()
}

func isGenericType(tn *types.TypeName) bool { return tn.Type().(*types.Named).TypeParams().Len() > 0 }

// subst returns t with each type parameter in sub replaced by its type.
func subst(t types.Type, sub map[*types.TypeParam]types.Type) types.Type {
	if len(sub) == 0 {
		return t
	}
	switch t := t.(type) {
	case *types.TypeParam:
		return sub[t] // an instance's body uses only its own type parameters
	case *types.Pointer:
		return types.NewPointer(subst(t.Elem(), sub))
	case *types.Slice:
		return types.NewSlice(subst(t.Elem(), sub))
	case *types.Array:
		return types.NewArray(subst(t.Elem(), sub), t.Len())
	case *types.Map:
		return types.NewMap(subst(t.Key(), sub), subst(t.Elem(), sub))
	case *types.Chan:
		return types.NewChan(t.Dir(), subst(t.Elem(), sub))
	case *types.Named:
		if t.TypeArgs().Len() > 0 {
			var args []types.Type
			for i := range t.TypeArgs().Len() {
				args = append(args, subst(t.TypeArgs().At(i), sub))
			}
			n, _ := types.Instantiate(nil, t.Origin(), args, false)
			return n
		}
	case *types.Struct:
		var fields []*types.Var
		var tags []string
		for i := range t.NumFields() {
			f := t.Field(i)
			fields = append(fields, types.NewField(f.Pos(), f.Pkg(), f.Name(), subst(f.Type(), sub), f.Embedded()))
			tags = append(tags, t.Tag(i))
		}
		return types.NewStruct(fields, tags)
	case *types.Signature:
		tuple := func(tu *types.Tuple) *types.Tuple {
			var vs []*types.Var
			for i := range tu.Len() {
				v := tu.At(i)
				vs = append(vs, types.NewParam(v.Pos(), v.Pkg(), v.Name(), subst(v.Type(), sub)))
			}
			return types.NewTuple(vs...)
		}
		return types.NewSignatureType(nil, nil, nil, tuple(t.Params()), tuple(t.Results()), t.Variadic())
	}
	return t
}
