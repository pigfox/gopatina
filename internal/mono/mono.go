// Package mono expands a package's generic functions and types into one
// ordinary function or type per instantiation, in Go source (RFC 0022,
// steps 1 and 2).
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
// is the generic source's position. Every generic declaration is blanked
// out where it is, keeping every other position, so one the program never
// instantiates gives no Rust, as gc gives no code (decision 4). An
// instance of a generic type is a type of its own (List[int] is
// List_int) with each of the type's methods written out for it, so it has
// the method set Go gives it, and satisfies the interfaces it does in Go.
// A generic type alias's instance is an alias.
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
	"strconv"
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
	// TypeNames are the instances of generic types, each with Go's own
	// name for it, which %T and panics print.
	TypeNames []TypeName
}

// A TypeName is an instance of a generic type: in package Pkg (by its
// name), named Name, which Go prints as Go (main.Pair[string,int]).
type TypeName struct {
	Pkg, Name, Go string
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
	x := &expander{fset: fset, info: info, tpkg: tpkg, srcs: srcs, files: files, identityKeys: map[string]string{}, funcs: map[*types.Func]*ast.FuncDecl{}, types: map[*types.TypeName]*ast.TypeSpec{}, specDecl: map[*ast.TypeSpec]*ast.GenDecl{}, fileOf: map[ast.Node]*ast.File{}, byKey: map[string]*inst{}, taken: map[string]bool{}, identities: map[string]string{}, imports: map[string]string{}, realName: map[string]string{}}
	// The generic declarations: those that stay (a library's exported
	// generic functions and types, with the types' methods: decision 6),
	// and the rest, written out where instantiated and blanked out.
	var kept, blank []ast.Node
	methods := map[*types.TypeName][]*ast.FuncDecl{}
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				if d.Recv != nil {
					if tn := recvType(info, d); isGenericType(tn) {
						x.fileOf[d] = f
						methods[tn] = append(methods[tn], d)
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
					ts, ok := sp.(*ast.TypeSpec)
					if !ok || ts.TypeParams == nil {
						continue
					}
					tn := info.Defs[ts.Name].(*types.TypeName)
					x.fileOf[ts] = f
					if library && ts.Name.IsExported() {
						kept = append(kept, ts)
						continue
					}
					x.types[tn] = ts
					x.specDecl[ts] = d
				}
			}
		}
	}
	x.methods = methods
	for tn, ms := range methods {
		if x.types[tn] == nil {
			for _, m := range ms {
				kept = append(kept, m) // a kept type's
			}
		}
	}
	// A generic function or type that kept code uses stays too, still
	// written out for its uses elsewhere.
	stays := map[types.Object]bool{}
	for i := 0; i < len(kept); i++ {
		ast.Inspect(kept[i], func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				if obj := x.generic(id); obj != nil && !stays[obj] && (x.funcs[typeFunc(obj)] != nil || x.types[typeName(obj)] != nil) {
					stays[obj] = true
					kept = append(kept, x.declOf(obj)...)
				}
			}
			return true
		})
	}
	var objs []types.Object
	for fn := range x.funcs {
		objs = append(objs, fn)
	}
	for tn := range x.types {
		objs = append(objs, tn)
	}
	sort.Slice(objs, func(i, j int) bool { return objs[i].Pos() < objs[j].Pos() })
	for _, obj := range objs {
		if !stays[obj] {
			blank = append(blank, x.blankOf(obj)...)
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
	// The instantiations outside generic code, in source order.
	// In a package other than main, an instantiation in a declaration
	// nothing reaches from the package's roots is neither written out nor
	// refused: the declaration is blanked out, as load would leave it out
	// (RFC 0023, decision 2).
	var reached map[ast.Node]bool
	if library {
		reached = x.reachable(files)
	}
	var roots []*ast.Ident
	unreached := false
	for id := range info.Instances {
		if fn := x.generic(id); fn != nil && !x.inGeneric(id) {
			if reached != nil && !reached[x.topDecl(files, id.Pos())] {
				unreached = true
				continue
			}
			roots = append(roots, id)
		}
	}
	sort.Slice(roots, func(i, j int) bool { return roots[i].Pos() < roots[j].Pos() })
	if unreached {
		// Every declaration nothing reaches goes, so none is left using
		// one that went; what main reaches is reached from the roots.
		blank = append(blank, x.unreachedDecls(files, reached, blank)...)
	}
	x.blank = blank
	if len(blank) == 0 && len(roots) == 0 {
		return nil, nil // no generic code, or only a library's, kept
	}
	var refusals []Refusal
	edits := map[*ast.File][]edit{}
	covered := token.NoPos // the end of the last renamed use
	for _, id := range roots {
		in, r := x.instance(id, x.generic(id), info.Instances[id].TypeArgs, nil, nil)
		if r != nil {
			refusals = append(refusals, *r)
			continue
		}
		if id.Pos() < covered {
			continue // a type argument of a use renamed whole: Box[Pair[K, V]]
		}
		e := x.useEdit(id, in.name)
		covered = token.Pos(e.to)
		x.renamed = append(x.renamed, [2]token.Pos{token.Pos(e.from), token.Pos(e.to)})
		f := x.fileContaining(files, id)
		edits[f] = append(edits[f], e)
	}
	// Each instance, written out, may instantiate more.
	var out bytes.Buffer
	var instances []Instance
	var body bytes.Buffer
	for i := 0; i < len(x.order); i++ {
		in := x.order[i]
		if len(x.order) > Budget {
			refusals = append(refusals, Refusal{in.pos, fmt.Sprintf("a program with more than %d instances of generic functions and types (RFC 0022)", Budget)})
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
	fmt.Fprintf(&out, "// Code generated by gopatina from the program's generic functions and types (RFC 0022). DO NOT EDIT.\n\npackage %s\n", tpkg.Name())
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
	exp.TypeNames = x.typeNames
	return exp, nil
}

type expander struct {
	fset       *token.FileSet
	info       *types.Info
	tpkg       *types.Package
	srcs       map[string][]byte
	files      []*ast.File
	funcs      map[*types.Func]*ast.FuncDecl     // the generic functions to expand
	types      map[*types.TypeName]*ast.TypeSpec // the generic types to expand
	specDecl   map[*ast.TypeSpec]*ast.GenDecl
	methods    map[*types.TypeName][]*ast.FuncDecl // each generic type's methods
	blank      []ast.Node                          // the declarations blanked out
	generics   []ast.Node                          // every generic declaration
	fileOf     map[ast.Node]*ast.File
	byKey      map[string]*inst
	order      []*inst
	taken      map[string]bool   // every name the package declares, and the names given
	identities map[string]string // identity functions: name to type
	imports    map[string]string // the instances file's imports: path to name
	realName   map[string]string // each imported package's own name, by path
	// identityKeys are the identity functions' type parameters and types.
	identityKeys map[string]string
	typeNames    []TypeName
	renamed      [][2]token.Pos // the uses renamed whole, explicit type arguments and all
}

// goName is Go's name for the instance of generic type tn with args, as
// %T prints it: main.Pair[string,int], its type arguments by their own Go
// names and without a space between them.
func (x *expander) goName(tn *types.TypeName, args []types.Type) string {
	var strs []string
	for _, a := range args {
		strs = append(strs, x.goArg(a))
	}
	return x.tpkg.Name() + "." + tn.Name() + "[" + strings.Join(strs, ",") + "]"
}

// goArg is Go's name for a type argument.
func (x *expander) goArg(t types.Type) string {
	switch t := t.(type) {
	case *types.Named:
		if x.types[t.Origin().Obj()] != nil && t.TypeArgs().Len() > 0 {
			var args []types.Type
			for i := range t.TypeArgs().Len() {
				args = append(args, t.TypeArgs().At(i))
			}
			return x.goName(t.Origin().Obj(), args)
		}
	case *types.Pointer:
		return "*" + x.goArg(t.Elem())
	case *types.Slice:
		return "[]" + x.goArg(t.Elem())
	case *types.Map:
		return "map[" + x.goArg(t.Key()) + "]" + x.goArg(t.Elem())
	}
	return types.TypeString(t, func(p *types.Package) string { return p.Name() })
}

// An inst is one instance to write out: of a generic function, a generic
// type, or a method of a generic type's instance.
type inst struct {
	obj    types.Object // the generic function or type
	args   []types.Type
	name   string
	of     string
	pos    token.Pos     // where it was first instantiated
	method *ast.FuncDecl // for a method, its declaration; obj is its type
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
// blanked out and the uses renamed whole use, which Go would refuse once
// they are gone. An import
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
		for _, r := range x.renamed {
			in = in || r[0] <= id.Pos() && id.Pos() < r[1] // time in Box[time.Duration], renamed Box_time_Duration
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

// generic returns the generic function or type of the package that id
// names, to expand, or nil.
func (x *expander) generic(id *ast.Ident) types.Object {
	switch obj := x.info.Uses[id].(type) {
	case *types.Func:
		if x.funcs[obj.Origin()] != nil || shim(obj.Origin()) != nil {
			return obj.Origin()
		}
	case *types.TypeName:
		if x.types[obj] != nil {
			return obj
		}
	}
	return nil
}

// declOf returns the declarations of generic function or type obj, the
// type's with its methods.
func (x *expander) declOf(obj types.Object) []ast.Node {
	if fn, ok := obj.(*types.Func); ok {
		return []ast.Node{x.funcs[fn]}
	}
	tn := obj.(*types.TypeName)
	out := []ast.Node{x.types[tn]}
	for _, m := range x.methods[tn] {
		out = append(out, m)
	}
	return out
}

// blankOf returns what to blank out of generic function or type obj: a
// type alone in its declaration with the declaration, so no bare "type"
// is left.
func (x *expander) blankOf(obj types.Object) []ast.Node {
	out := x.declOf(obj)
	if ts, ok := out[0].(*ast.TypeSpec); ok {
		if d := x.specDecl[ts]; len(d.Specs) == 1 {
			x.fileOf[d] = x.fileOf[ts]
			out[0] = d
		}
	}
	return out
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
func (x *expander) instance(at *ast.Ident, obj types.Object, targs *types.TypeList, sub map[*types.TypeParam]types.Type, _ *ast.FuncDecl) (*inst, *Refusal) {
	var args []types.Type
	var strs []string
	for i := range targs.Len() {
		t := unlocal(subst(targs.At(i), sub))
		if what := x.unwritable(t); what != "" {
			return nil, &Refusal{at.Pos(), fmt.Sprintf("a type argument %s (RFC 0022)", what)}
		}
		args = append(args, t)
		strs = append(strs, types.TypeString(t, x.qualifier))
	}
	return x.instanceOf(at.Pos(), obj, args, strs), nil
}

// instanceOf returns the instance of obj with args, written strs, made
// and queued when it is new; a type's comes with its methods.
func (x *expander) instanceOf(pos token.Pos, obj types.Object, args []types.Type, strs []string) *inst {
	name := obj.Name()
	if obj.Pkg() != x.tpkg && obj.Pkg() != nil {
		name = obj.Pkg().Name() + "." + name // a standard-library function's (step 3)
	}
	of := name + "[" + strings.Join(strs, ", ") + "]"
	if in := x.byKey[of]; in != nil {
		return in
	}
	parts := []string{strings.ReplaceAll(name, ".", "_")}
	for _, t := range args {
		parts = append(parts, x.ident(t))
	}
	in := &inst{obj: obj, args: args, of: of, pos: pos, name: x.unique(strings.Join(parts, "_"), of)}
	x.byKey[of] = in
	x.order = append(x.order, in)
	if tn, ok := obj.(*types.TypeName); ok && !tn.IsAlias() {
		x.typeNames = append(x.typeNames, TypeName{Pkg: x.tpkg.Name(), Name: in.name, Go: x.goName(tn, args)})
	}
	if tn, ok := obj.(*types.TypeName); ok {
		for _, m := range x.methods[tn] {
			x.order = append(x.order, &inst{obj: obj, args: args, of: of + "." + m.Name.Name, pos: pos, name: m.Name.Name, method: m})
		}
	}
	return in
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
	fun := x.funOf(id)
	from, to := fun.Pos(), fun.End()
	if e := x.explicit(fun); e != nil {
		to = e.End()
	}
	return edit{from: int(from), to: int(to), text: name}
}

// funOf returns the expression naming what id names: id, or the selector
// pkg.F of a standard-library function F (step 3).
func (x *expander) funOf(id *ast.Ident) ast.Expr {
	var fun ast.Expr = id
	for _, f := range x.files {
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil || n.Pos() > id.Pos() || n.End() < id.End() {
				return false
			}
			if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel == id {
				fun = sel
			}
			return true
		})
	}
	return fun
}

// explicit returns the index expression around id giving its type
// arguments, as in Index[int], or nil.
func (x *expander) explicit(id ast.Expr) ast.Expr {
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
	// The declaration, its type parameters, the list declaring them (taken
	// out with the type parameters, giving the instance its name), and
	// what the text starts with.
	if fn, ok := in.obj.(*types.Func); ok && shim(fn) != nil {
		return x.writeShim(in, fn)
	}
	var d ast.Node
	var tps *types.TypeParamList
	var list *ast.FieldList
	var name *ast.Ident
	lead := ""
	switch {
	case in.method != nil:
		d = in.method
		tps = x.info.Defs[in.method.Name].(*types.Func).Signature().RecvTypeParams()
	case x.types[typeName(in.obj)] != nil:
		ts := x.types[typeName(in.obj)]
		d, list, name, lead = ts, ts.TypeParams, ts.Name, "type "
		tps = typeParams(in.obj)
	default:
		fd := x.funcs[in.obj.(*types.Func)]
		d, list, name = fd, fd.Type.TypeParams, fd.Name
		tps = in.obj.(*types.Func).Signature().TypeParams()
	}
	sub := map[*types.TypeParam]types.Type{}
	for i := range tps.Len() {
		sub[tps.At(i)] = in.args[i]
	}
	file := x.fileOf[d]
	var es []edit
	if name != nil {
		es = append(es, edit{from: x.offset(name.Pos()), to: x.offset(list.Closing) + 1, text: in.name})
	}
	var refusal *Refusal
	skip := map[*ast.Ident]bool{}
	ast.Inspect(d, func(n ast.Node) bool {
		if (list != nil && n == list) || refusal != nil {
			return false
		}
		switch e := n.(type) {
		case *ast.SelectorExpr:
			if obj := x.generic(e.Sel); obj != nil && shim(obj.(*types.Func)) != nil {
				// pkg.F(x), inferred: renamed with its selector (step 3).
				inner, r := x.instance(e.Sel, obj, x.info.Instances[e.Sel].TypeArgs, sub, nil)
				if r != nil {
					refusal = r
					return false
				}
				es = append(es, edit{from: x.offset(e.Pos()), to: x.offset(e.End()), text: inner.name})
				return false
			}
		case *ast.IndexExpr, *ast.IndexListExpr:
			// An instantiation with explicit type arguments is renamed
			// whole, so the type parameters in its brackets are not.
			var fun ast.Expr
			if ix, ok := e.(*ast.IndexExpr); ok {
				fun = ix.X
			} else {
				fun = e.(*ast.IndexListExpr).X
			}
			if sel, ok := fun.(*ast.SelectorExpr); ok {
				fun = sel.Sel // pkg.F[T](x) (step 3)
			}
			if id, ok := fun.(*ast.Ident); ok && x.generic(id) != nil {
				inner, r := x.instance(id, x.generic(id), x.info.Instances[id].TypeArgs, sub, nil)
				if r != nil {
					refusal = r
					return false
				}
				es = append(es, edit{from: x.offset(n.Pos()), to: x.offset(n.End()), text: inner.name})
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
			if skip[e] || e == name {
				return true
			}
			if tp := x.typeParam(e, sub); tp != nil {
				es = append(es, edit{from: x.offset(e.Pos()), to: x.offset(e.End()), text: x.typeText(sub[tp])})
				return true
			}
			if fn := x.generic(e); fn != nil { // inferred: Id(x)
				inner, r := x.instance(e, fn, x.info.Instances[e].TypeArgs, sub, nil)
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
	text = lead + apply(src[start:end], es, func(off int) string { return x.directive(file, start+off) })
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
	s := x.typeString(t)
	if strings.HasPrefix(s, "*") || strings.HasPrefix(s, "func") || strings.HasPrefix(s, "chan") || strings.HasPrefix(s, "<-") {
		return "(" + s + ")"
	}
	return s
}

// typeString writes t as Go source in the instances file: an instance of
// one of the package's generic types or aliases by its instance's name,
// made when it is new, and every other type as go/types writes it.
func (x *expander) typeString(t types.Type) string {
	switch t := t.(type) {
	case *types.Named:
		if x.types[t.Origin().Obj()] != nil && t.TypeArgs().Len() > 0 {
			return x.typeInstance(t.Origin().Obj(), t.TypeArgs()).name
		}
		return types.TypeString(t, x.qualifier)
	case *types.Alias:
		if o := t.Origin(); x.types[o.Obj()] != nil && t.TypeArgs().Len() > 0 {
			return x.typeInstance(o.Obj(), t.TypeArgs()).name
		}
		return types.TypeString(t, x.qualifier)
	case *types.Pointer:
		return "*" + x.typeString(t.Elem())
	case *types.Slice:
		return "[]" + x.typeString(t.Elem())
	case *types.Array:
		return fmt.Sprintf("[%d]%s", t.Len(), x.typeString(t.Elem()))
	case *types.Map:
		return "map[" + x.typeString(t.Key()) + "]" + x.typeString(t.Elem())
	case *types.Chan:
		prefix := map[types.ChanDir]string{types.SendRecv: "chan ", types.SendOnly: "chan<- ", types.RecvOnly: "<-chan "}[t.Dir()]
		elem := x.typeString(t.Elem())
		if c, ok := t.Elem().(*types.Chan); ok && c.Dir() == types.RecvOnly && t.Dir() == types.SendRecv {
			elem = "(" + elem + ")" // chan (<-chan T), as Go writes it
		}
		return prefix + elem
	case *types.Signature:
		return "func" + x.tuple(t.Params(), t.Variadic()) + x.results(t.Results())
	case *types.Struct:
		var fields []string
		for i := range t.NumFields() {
			f := t.Field(i)
			field := x.typeString(f.Type())
			if !f.Embedded() {
				field = f.Name() + " " + field
			}
			if tag := t.Tag(i); tag != "" {
				field += " " + strconv.Quote(tag)
			}
			fields = append(fields, field)
		}
		return "struct{" + strings.Join(fields, "; ") + "}"
	}
	return types.TypeString(t, x.qualifier)
}

// tuple writes a signature's parameters.
func (x *expander) tuple(tu *types.Tuple, variadic bool) string {
	var ps []string
	for i := range tu.Len() {
		t := tu.At(i).Type()
		if variadic && i == tu.Len()-1 {
			ps = append(ps, "..."+x.typeString(t.(*types.Slice).Elem()))
			continue
		}
		ps = append(ps, x.typeString(t))
	}
	return "(" + strings.Join(ps, ", ") + ")"
}

// results writes a signature's results.
func (x *expander) results(tu *types.Tuple) string {
	switch tu.Len() {
	case 0:
		return ""
	case 1:
		return " " + x.typeString(tu.At(0).Type())
	}
	return " " + x.tuple(tu, false)
}

// typeInstance returns the instance of generic type tn with args, which
// are written out already, so writable.
func (x *expander) typeInstance(tn *types.TypeName, targs *types.TypeList) *inst {
	var args []types.Type
	var strs []string
	for i := range targs.Len() {
		args = append(args, targs.At(i))
		strs = append(strs, types.TypeString(targs.At(i), x.qualifier))
	}
	return x.instanceOf(tn.Pos(), tn, args, strs)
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
	case *types.Alias:
		if t.TypeArgs().Len() > 0 {
			var args []types.Type
			for i := range t.TypeArgs().Len() {
				args = append(args, subst(t.TypeArgs().At(i), sub))
			}
			a, _ := types.Instantiate(nil, t.Origin(), args, false)
			return a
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

// typeName returns obj as a type name, or nil.
func typeName(obj types.Object) *types.TypeName {
	tn, _ := obj.(*types.TypeName)
	return tn
}

// typeParams returns the type parameters of generic type or alias tn.
func typeParams(obj types.Object) *types.TypeParamList {
	if a, ok := obj.Type().(*types.Alias); ok {
		return a.TypeParams()
	}
	return obj.Type().(*types.Named).TypeParams()
}

// A shimFunc writes the instance of a standard-library generic function
// with types t (each as Go source): its parameters, results and body.
// It returns "" with a reason when the instance is refused.
type shimFunc func(t []string, args []types.Type) (sig, body, refused string)

// shims are the standard library's generic functions patina mode writes
// out (RFC 0022, step 3), each as the Go of its standard-library source,
// so the pipeline translates it like the program's own code.
var shims = map[string]shimFunc{
	"slices.Index": func(t []string, _ []types.Type) (string, string, string) {
		return "(s " + t[0] + ", v " + t[1] + ") int", "\tfor i := range s {\n\t\tif v == s[i] {\n\t\t\treturn i\n\t\t}\n\t}\n\treturn -1\n", ""
	},
	"slices.Contains": func(t []string, _ []types.Type) (string, string, string) {
		return "(s " + t[0] + ", v " + t[1] + ") bool", "\tfor i := range s {\n\t\tif v == s[i] {\n\t\t\treturn true\n\t\t}\n\t}\n\treturn false\n", ""
	},
	"slices.Reverse": func(t []string, _ []types.Type) (string, string, string) {
		return "(s " + t[0] + ")", "\tfor i := 0; i < len(s)/2; i++ {\n\t\tj := len(s) - 1 - i\n\t\ts[i], s[j] = s[j], s[i]\n\t}\n", ""
	},
	"slices.Max": minMax("Max", ">"),
	"slices.Min": minMax("Min", "<"),
	"cmp.Compare": func(t []string, _ []types.Type) (string, string, string) {
		return "(x, y " + t[0] + ") int", "\tif x != x {\n\t\tif y != y {\n\t\t\treturn 0\n\t\t}\n\t\treturn -1\n\t}\n\tif y != y {\n\t\treturn +1\n\t}\n\tif x < y {\n\t\treturn -1\n\t}\n\tif x > y {\n\t\treturn +1\n\t}\n\treturn 0\n", ""
	},
	// errors.AsType is errors.As with a target of its own, as its
	// documentation says.
	"errors.AsType": func(t []string, _ []types.Type) (string, string, string) {
		return "(err error) (" + t[0] + ", bool)", "\tvar target " + t[0] + "\n\tok := errors.As(err, &target)\n\treturn target, ok\n", ""
	},
}

// minMax writes slices.Max or slices.Min of integers or strings. Floats
// are refused: Go's max and min take a NaN, and order -0 below +0, which
// a comparison does not.
func minMax(name, op string) shimFunc {
	return func(t []string, args []types.Type) (string, string, string) {
		if b, ok := args[1].Underlying().(*types.Basic); ok && b.Info()&types.IsFloat != 0 {
			return "", "", "slices." + name + " of floats (Go's NaN and signed zeros; RFC 0022, step 3)"
		}
		return "(x " + t[0] + ") " + t[1], "\tif len(x) < 1 {\n\t\tpanic(\"slices." + name + ": empty list\")\n\t}\n\tm := x[0]\n\tfor i := 1; i < len(x); i++ {\n\t\tif x[i] " + op + " m {\n\t\t\tm = x[i]\n\t\t}\n\t}\n\treturn m\n", ""
	}
}

// shim returns the shim of fn, a standard-library generic function, or
// nil.
func shim(fn *types.Func) shimFunc {
	if fn.Pkg() == nil {
		return nil
	}
	return shims[fn.Pkg().Path()+"."+fn.Name()]
}

// writeShim writes instance in of standard-library function fn, at the
// position it was first instantiated.
func (x *expander) writeShim(in *inst, fn *types.Func) (head, text string, _ *Refusal) {
	var ts []string
	for _, a := range in.args {
		ts = append(ts, x.typeText(a))
	}
	sig, body, refused := shim(fn)(ts, in.args)
	if refused != "" {
		return "", "", &Refusal{in.pos, refused}
	}
	if strings.Contains(body, "errors.") {
		x.imports["errors"], x.realName["errors"] = "errors", "errors"
	}
	p := x.fset.Position(in.pos)
	return fmt.Sprintf("// %s, written out as its standard-library source (RFC 0022, step 3).\n//line %s:%d:%d\n", in.of, p.Filename, p.Line, p.Column), "func " + in.name + sig + " {\n" + body + "}", nil
}

// typeFunc returns obj as a function, or nil.
func typeFunc(obj types.Object) *types.Func {
	fn, _ := obj.(*types.Func)
	return fn
}

// unlocal returns t with each alias declared inside a function replaced by
// the type it stands for: type F = float64 in a function is written
// float64 where the instance goes, at package level.
func unlocal(t types.Type) types.Type {
	switch t := t.(type) {
	case *types.Alias:
		if o := t.Obj(); o.Pkg() != nil && o.Parent() != o.Pkg().Scope() {
			return unlocal(types.Unalias(t))
		}
	case *types.Pointer:
		return types.NewPointer(unlocal(t.Elem()))
	case *types.Slice:
		return types.NewSlice(unlocal(t.Elem()))
	case *types.Array:
		return types.NewArray(unlocal(t.Elem()), t.Len())
	case *types.Map:
		return types.NewMap(unlocal(t.Key()), unlocal(t.Elem()))
	case *types.Chan:
		return types.NewChan(t.Dir(), unlocal(t.Elem()))
	}
	return t
}

// topDecl returns the package-level declaration holding pos: a function or
// method, or one spec of a var, const or type declaration.
func (x *expander) topDecl(files []*ast.File, pos token.Pos) ast.Node {
	var decls []ast.Node // in the file set's order
	for _, f := range files {
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok {
				for _, sp := range g.Specs {
					decls = append(decls, sp)
				}
				continue
			}
			decls = append(decls, d)
		}
	}
	return decls[sort.Search(len(decls), func(i int) bool { return decls[i].End() > pos })]
}

// reachable returns the package-level declarations reached from the
// package's roots (RFC 0023, decision 2): its exported functions and
// types, its init functions, and every package-level variable, whose
// initializer may run. A declaration is reached when a reached one uses
// what it declares; a type brings its methods. The closure is a set, so
// it is the same whatever the order it is found in.
func (x *expander) reachable(files []*ast.File) map[ast.Node]bool {
	declOf := map[types.Object]ast.Node{}
	methods := map[*types.TypeName][]ast.Node{}
	var roots []ast.Node
	for _, f := range files {
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				obj := x.info.Defs[d.Name]
				declOf[obj] = d
				if d.Recv != nil {
					tn := recvType(x.info, d)
					methods[tn] = append(methods[tn], d)
					continue
				}
				if d.Name.IsExported() || d.Name.Name == "init" || d.Name.Name == "main" {
					roots = append(roots, d)
				}
			case *ast.GenDecl:
				for _, sp := range d.Specs {
					switch sp := sp.(type) {
					case *ast.TypeSpec:
						declOf[x.info.Defs[sp.Name]] = sp
						if sp.Name.IsExported() {
							roots = append(roots, sp)
						}
					case *ast.ValueSpec:
						for _, n := range sp.Names {
							declOf[x.info.Defs[n]] = sp
						}
						if d.Tok == token.VAR || exportedName(sp.Names) {
							roots = append(roots, sp)
						}
					}
				}
			}
		}
	}
	reached := map[ast.Node]bool{}
	var visit func(n ast.Node)
	visit = func(n ast.Node) {
		if n == nil || reached[n] {
			return
		}
		reached[n] = true
		if ts, ok := n.(*ast.TypeSpec); ok {
			for _, m := range methods[x.info.Defs[ts.Name].(*types.TypeName)] {
				visit(m)
			}
		}
		ast.Inspect(n, func(c ast.Node) bool {
			if id, ok := c.(*ast.Ident); ok {
				if obj := x.info.Uses[id]; obj != nil {
					if fn, ok := obj.(*types.Func); ok {
						obj = fn.Origin()
					}
					visit(declOf[obj])
				}
			}
			return true
		})
	}
	for _, r := range roots {
		visit(r)
	}
	return reached
}

// exportedName reports whether one of names is exported.
func exportedName(names []*ast.Ident) bool {
	for _, n := range names {
		if n.IsExported() {
			return true
		}
	}
	return false
}

// unreachedDecls returns the package-level declarations not in reached
// and not blanked out already, in source order, each spec of a group on
// its own and a group of only unreached specs whole.
func (x *expander) unreachedDecls(files []*ast.File, reached map[ast.Node]bool, blank []ast.Node) []ast.Node {
	blanked := map[ast.Node]bool{}
	for _, d := range blank {
		blanked[d] = true
	}
	var out []ast.Node
	for _, f := range files {
		for _, d := range f.Decls {
			if blanked[d] {
				continue
			}
			switch d := d.(type) {
			case *ast.FuncDecl:
				if !reached[d] {
					x.fileOf[d] = f
					out = append(out, d)
				}
			case *ast.GenDecl:
				if d.Tok == token.IMPORT {
					continue
				}
				var gone []ast.Node
				for _, sp := range d.Specs {
					if !reached[sp] && !blanked[sp] {
						gone = append(gone, sp)
					}
				}
				if len(gone) == len(d.Specs) {
					gone = []ast.Node{d}
				}
				for _, g := range gone {
					x.fileOf[g] = f
				}
				out = append(out, gone...)
			}
		}
	}
	return out
}
