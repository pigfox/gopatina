package subset

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The containers' third run (RFC 0024): GoStrs in package-level variables.
//
// A package-level string variable of the program is a place, as a local
// is: its kind is the largest of the values stored in it, by its
// initializer and by every assignment in the program (any function may
// assign it). A GoStr global is an rt::GoStr in Rust: a static LazyLock
// when nothing changes it after initialization, else a thread-local
// RefCell, as a String global is (RFC 0010), or an rt::Shared, made on
// first use, when goroutines share it (RFC 0002).
//
// The initializers of package-level variables are walked as function
// bodies are, so the values they store in elements, keys and fields count
// too: a global slice, array or map (which the program may only read, RFC
// 0010 and RFC 0019) or struct holding GoStrs is a static of rt::GoStr.
//
// A library exports no variable but a sentinel error (RFC 0014), so its
// users never see a GoStr global.

// globalSel returns the package-level variable of the program e names, v
// or pkg.V, when it is a string, or nil.
func (a *goStrAnalysis) globalSel(e ast.Expr) *types.Var {
	var id *ast.Ident
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		id = x
	case *ast.SelectorExpr:
		pkg, ok := x.X.(*ast.Ident)
		if !ok {
			return nil
		}
		if _, ok := a.info.Uses[pkg].(*types.PkgName); !ok {
			return nil
		}
		id = x.Sel
	default:
		return nil
	}
	v, ok := a.info.Uses[id].(*types.Var)
	if !ok {
		v, _ = a.info.Defs[id].(*types.Var)
	}
	if v == nil || !a.global[v] {
		return nil
	}
	return v
}

// eachGlobalSpec calls f with each package-level var spec of the program.
func (a *goStrAnalysis) eachGlobalSpec(f func(s *ast.ValueSpec)) {
	for _, file := range a.pkg.Files {
		for _, d := range file.Decls {
			gd, ok := d.(*ast.GenDecl)
			if !ok || gd.Tok != token.VAR {
				continue
			}
			for _, s := range gd.Specs {
				f(s.(*ast.ValueSpec))
			}
		}
	}
}

// globals records the program's package-level string variables as places.
func (a *goStrAnalysis) globals() {
	a.eachGlobalSpec(func(s *ast.ValueSpec) {
		for _, name := range s.Names {
			if v, ok := a.info.Defs[name].(*types.Var); ok && name.Name != "_" && isString(v.Type()) {
				a.global[v], a.decl[v] = true, name
			}
		}
	})
}

// globalFlows records the values the package-level initializers store:
// in the variables themselves, and in the elements, keys and fields of
// their composite values. A function literal there is a function of its
// own, walked with the others.
func (a *goStrAnalysis) globalFlows() {
	a.eachGlobalSpec(func(s *ast.ValueSpec) {
		ast.Inspect(s, func(n ast.Node) bool {
			if _, ok := n.(*ast.FuncLit); ok {
				return false
			}
			a.flowsOf(n, nil)
			return true
		})
	})
}
