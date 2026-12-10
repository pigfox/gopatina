package load

import (
	"bytes"
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sort"
)

// Types declared inside a function are moved out to the package, in Go
// source, before anything else sees the program: the declaration is blanked
// out where it is, keeping every other position, and written again at the
// end of its file behind a /*line*/ directive, so every position is still
// the program's own. Go names a local type as it names a package-level one
// (%T and %#v print main.kv for both), and a local type has no methods, so
// the program means the same once the type is moved, as long as its name
// means the same everywhere. A type is moved only then:
//   - nothing else in the package (no other type, variable, constant,
//     function or import, in any scope) and nothing predeclared has its name;
//   - it is not inside a generic function, where it would be one type per
//     instantiation;
//   - its type uses nothing declared inside a function but other types
//     that are moved too.
//
// A type that stays is refused by the subset checker, with the reason.

// localKey is the key of a local type's position in Package.LocalTypes.
func localKey(p token.Position) string {
	return fmt.Sprintf("%s:%d:%d", p.Filename, p.Line, p.Column)
}

// LocalTypeReason returns why the type declared inside a function at pos
// was not moved out to the package, as the end of a refusal.
func (p *Package) LocalTypeReason(pos token.Pos) string {
	return p.LocalTypes[localKey(p.Fset.Position(pos))]
}

// localSpec is one type declared inside a function.
type localSpec struct {
	decl *ast.GenDecl
	spec *ast.TypeSpec
	obj  *types.TypeName
	file *ast.File
}

// hoistLocalTypes moves pkg's local types out to the package. It returns
// the files as they are then, or nil when none moved, and why each type
// that stays stays, by localKey.
func hoistLocalTypes(pkg *Package) (map[string][]byte, map[string]string) {
	var locals []*localSpec
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			ds, ok := n.(*ast.DeclStmt)
			if !ok {
				return true
			}
			if gd := ds.Decl.(*ast.GenDecl); gd.Tok == token.TYPE {
				for _, s := range gd.Specs {
					ts := s.(*ast.TypeSpec)
					locals = append(locals, &localSpec{decl: gd, spec: ts, obj: pkg.Info.Defs[ts.Name].(*types.TypeName), file: f})
				}
			}
			return true
		})
	}
	if len(locals) == 0 {
		return nil, nil
	}
	pkgScope := pkg.Types.Scope()
	outside := map[*types.Scope]bool{types.Universe: true, pkgScope: true}
	for _, f := range pkg.Files {
		outside[pkg.Info.Scopes[f]] = true
	}
	// named: the objects the package's names stand for, by name (another
	// package's only through a dot import: a selector's name is not
	// counted); a field, a method or a label is never found by its name
	// alone.
	named := map[string]map[types.Object]bool{}
	sels := map[*ast.Ident]bool{}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				sels[sel.Sel] = true
			}
			return true
		})
	}
	note := func(id *ast.Ident, o types.Object) {
		if o == nil || sels[id] || o.Pkg() == nil {
			return
		}
		switch o := o.(type) {
		case *types.Var:
			if o.IsField() {
				return
			}
		case *types.Func:
			if o.Signature().Recv() != nil {
				return
			}
		case *types.Label:
			return
		}
		if named[o.Name()] == nil {
			named[o.Name()] = map[types.Object]bool{}
		}
		named[o.Name()][o] = true
	}
	for id, o := range pkg.Info.Defs {
		note(id, o)
	}
	for id, o := range pkg.Info.Uses {
		note(id, o)
	}
	for _, o := range pkg.Info.Implicits {
		note(nil, o)
	}

	// A name a dot import brings into a file is the imported package's
	// there: a type moved out beside it would be declared twice.
	for _, f := range pkg.Files {
		for _, imp := range f.Imports {
			if imp.Name != nil && imp.Name.Name == "." {
				for _, name := range pkg.Info.PkgNameOf(imp).Imported().Scope().Names() {
					note(nil, pkg.Info.PkgNameOf(imp).Imported().Scope().Lookup(name))
				}
			}
		}
	}

	reasons := map[string]string{}
	moved := map[*types.TypeName]bool{}
	for _, l := range locals {
		name := l.obj.Name()
		switch {
		case types.Universe.Lookup(name) != nil || len(named[name]) > 1:
			reasons[localKey(pkg.Fset.Position(l.spec.Pos()))] = fmt.Sprintf(" whose name, %s, the package also gives something else", name)
		case inGenericFunc(l.obj, pkgScope):
			reasons[localKey(pkg.Fset.Position(l.spec.Pos()))] = " of a generic function"
		default:
			moved[l.obj] = true
		}
	}
	// A type that uses one that stays, or anything else declared inside a
	// function, stays too.
	for changed := true; changed; {
		changed = false
		for _, l := range locals {
			if !moved[l.obj] {
				continue
			}
			var used types.Object
			ast.Inspect(l.spec.Type, func(n ast.Node) bool {
				id, ok := n.(*ast.Ident)
				if !ok || used != nil {
					return used == nil
				}
				o := pkg.Info.Uses[id]
				if o == nil || o.Pkg() != pkg.Types || outside[o.Parent()] {
					return true
				}
				if tn, ok := o.(*types.TypeName); ok && moved[tn] {
					return true
				}
				used = o
				return false
			})
			if used != nil {
				moved[l.obj] = false
				changed = true
				reasons[localKey(pkg.Fset.Position(l.spec.Pos()))] = fmt.Sprintf(" that uses %s, declared inside a function too", used.Name())
			}
		}
	}

	srcs := map[string][]byte{}
	tails := map[string]*bytes.Buffer{}
	for _, l := range locals {
		if !moved[l.obj] {
			continue
		}
		tf := pkg.Fset.File(l.file.Package)
		path := tf.Name()
		src, ok := srcs[path]
		if !ok {
			src = append([]byte(nil), pkg.Src[path]...)
			srcs[path] = src
			tails[path] = &bytes.Buffer{}
		}
		from, to := l.spec.Pos(), l.spec.End()
		if !l.decl.Lparen.IsValid() {
			from, to = l.decl.Pos(), l.decl.End() // no bare "type" left
		}
		p := pkg.Fset.Position(l.spec.Pos())
		k := pkg.Fset.Position(l.decl.Pos())
		fmt.Fprintf(tails[path], "\n/*line %s:%d:%d*/type /*line %s:%d:%d*/%s\n", k.Filename, k.Line, k.Column, p.Filename, p.Line, p.Column, src[tf.Offset(l.spec.Pos()):tf.Offset(l.spec.End())])
		for i := tf.Offset(from); i < tf.Offset(to); i++ {
			if src[i] != '\n' {
				src[i] = ' '
			}
		}
	}
	if len(srcs) == 0 {
		return nil, reasons
	}
	out := map[string][]byte{}
	for path, src := range pkg.Src {
		out[path] = src
	}
	var paths []string
	for path := range srcs {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	for _, path := range paths {
		out[path] = append(append(srcs[path], '\n'), tails[path].Bytes()...)
	}
	return out, reasons
}

// inGenericFunc reports whether a type parameter is in scope where tn is
// declared.
func inGenericFunc(tn *types.TypeName, pkgScope *types.Scope) bool {
	for s := tn.Parent(); s != pkgScope; s = s.Parent() {
		for _, name := range s.Names() {
			if _, ok := s.Lookup(name).Type().(*types.TypeParam); ok {
				return true
			}
		}
	}
	return false
}
