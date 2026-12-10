package subset

import (
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"github.com/pigfox/gopatina/internal/goescape"
	"github.com/pigfox/gopatina/internal/load"
)

// Go slices (RFC 0021, step 1). A slice whose capacity or nil-ness the
// program can observe is an rt::GoSlice in Rust, the whole backing array
// with the window of Go's slice header, so cap, reslicing within the
// capacity and nil are Go's. Every other slice stays a Vec, and its
// program's Rust is unchanged (decision 1).
//
// The GoSlices are found from seeds and one propagation, both fixed:
//
//   - A seed is a local variable or parameter s of slice type that the
//     program uses in cap(s), compares with nil (s == nil, s != nil), or
//     reslices into itself (s = s[i:j], s = s[i:], s = s[:j]), other than
//     s = s[:0] into a local variable, which reaches no further than the
//     length: on its own that is a Vec's clear (Truncates).
//   - A call f(..., s, ...) of a function of the program joins s and the
//     parameter it is passed to: both are GoSlices or neither is. Nothing
//     else joins two slices, so the GoSlices are the classes of that
//     relation holding a seed.
//
// Step 1 translates a GoSlice used only as follows, and refuses any other
// use by name: declared nil (var s []T), with a literal or with make; read
// with len and cap, indexed, ranged over, printed by fmt, compared with
// nil; changed by s = s[i:j] and s = append(s, x, y, ...); passed to a
// parameter of a function of the program. Its elements are numbers,
// booleans or strings. An append into a GoSlice must be one gc's escape
// analysis reports as growing on the heap (decision 6, package goescape).
//
// Step 2 adds views: t := s[i:j] of a GoSlice or a view s is a view, a
// shared borrow of s's array with a window of its own (rt::View), and
// joins t with s. A view is a seed, since t[:j] may reach past its length.
// In a class with a view, every parameter is a view too, so a function
// takes both a GoSlice (lent as a view) and a view. A view is only read:
// with len and cap, by indexing, range and printing, compared with nil,
// passed to a parameter, or sliced into another view. Nothing changes the
// array a view reads while the view is still used (decision 3, under RFC
// 0017's liveness): a change of the GoSlice whose array it views, between
// the view's declaration and its last use or in a loop that uses the view
// it is not declared in, is refused by name.

// GoSlicePlan is the program's GoSlices.
type GoSlicePlan struct {
	// Vars are the GoSlice variables and parameters.
	Vars map[*types.Var]bool
	// Reslices are the s[i:j] of s = s[i:j] into a GoSlice.
	Reslices map[*ast.SliceExpr]bool
	// Appends are the s = append(s, ...) into a GoSlice.
	Appends map[*ast.CallExpr]bool
	// Nils are the comparisons of a GoSlice with nil.
	Nils map[*ast.BinaryExpr]bool
	// Views are the GoSlices that are rt::Views (step 2): the variables
	// declared by t := s[i:j], and the parameters of a class with one.
	Views map[*types.Var]bool
	// ViewExprs are the s[i:j] of those declarations.
	ViewExprs map[*ast.SliceExpr]bool
	// ViewMuts are the views written through (step 3): rt::ViewMut, a
	// mutable borrow of the slice's array while nothing else uses it.
	ViewMuts map[*types.Var]bool
	// ViewOf is the s[i:j] of each view's declaration.
	ViewOf map[*types.Var]*ast.SliceExpr
	// Assigns are the s = make(...) and s = []T{...} into a GoSlice, and
	// ViewAssigns the t = s[i:j] into a view of s (step 3b).
	Assigns     map[*ast.AssignStmt]bool
	ViewAssigns map[*ast.AssignStmt]bool
	// ArgSlices are the s[i:j] passed straight to a parameter of a
	// function of the program, of a GoSlice, a view or a local array: a
	// view of its array lent for the call (RFC 0023, step 2).
	ArgSlices map[*ast.SliceExpr]bool
	// Truncates are the s[:0] of s = s[:0] into a local slice that stays
	// a Vec: s.clear(). It reaches no further than the length, so it
	// shows nothing of the capacity, and nothing else can see the old
	// elements a Vec keeps for the next append.
	Truncates map[*ast.SliceExpr]bool
	// problems are the uses step 1 refuses, by node.
	problems map[ast.Node]string
}

var (
	goSliceMu    sync.Mutex
	goSliceCache = map[*load.Package]*GoSlicePlan{}
)

// GoSlices returns pkg's GoSlices, computed once.
func GoSlices(pkg *load.Package) *GoSlicePlan {
	goSliceMu.Lock()
	defer goSliceMu.Unlock()
	if p, ok := goSliceCache[pkg]; ok {
		return p
	}
	a := &goSliceAnalysis{pkg: pkg, info: pkg.Info, parent: map[*types.Var]*types.Var{}, seeds: map[*types.Var]bool{}, owner: map[*types.Var]ast.Node{}, decl: map[*types.Var]*ast.Ident{}, viewOf: map[*types.Var]*ast.SliceExpr{}, argSlices: map[*ast.SliceExpr]bool{}}
	p := a.run()
	goSliceCache[pkg] = p
	return p
}

// Of reports whether e names a GoSlice.
func (p *GoSlicePlan) Of(info *types.Info, e ast.Expr) bool {
	id, ok := e.(*ast.Ident)
	if !ok {
		return false
	}
	v, ok := info.Uses[id].(*types.Var)
	return ok && p.Vars[v]
}

// NeedsEscapes reports whether translating pkg needs gc's escape analysis
// (package goescape): an append grows one of its GoSlices.
func NeedsEscapes(pkg *load.Package) bool { return len(GoSlices(pkg).Appends) > 0 }

type goSliceAnalysis struct {
	pkg    *load.Package
	info   *types.Info
	parent map[*types.Var]*types.Var // union-find over slice variables
	seeds  map[*types.Var]bool
	// owner is the function (declaration or literal) that declares each
	// local slice variable or parameter, and decl its identifier.
	owner map[*types.Var]ast.Node
	decl  map[*types.Var]*ast.Ident
	// viewOf is the s[i:j] of each t := s[i:j] (step 2).
	viewOf map[*types.Var]*ast.SliceExpr
	// argSlices are the f(s[i:j]) of the program (RFC 0023, step 2).
	argSlices map[*ast.SliceExpr]bool
}

func (a *goSliceAnalysis) find(v *types.Var) *types.Var {
	for a.parent[v] != nil && a.parent[v] != v {
		v = a.parent[v]
	}
	return v
}

func (a *goSliceAnalysis) union(x, y *types.Var) {
	rx, ry := a.find(x), a.find(y)
	if rx != ry {
		a.parent[rx] = ry
	}
}

// sliceVar returns the local slice variable or parameter e names, or nil.
func (a *goSliceAnalysis) sliceVar(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, ok := a.info.Uses[id].(*types.Var)
	if !ok || a.owner[v] == nil {
		return nil
	}
	return v
}

// funcs calls f with every function body of the program, declared or
// literal, and the node that owns it.
func (a *goSliceAnalysis) eachFunc(f func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt)) {
	for _, file := range a.pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch fn := n.(type) {
			case *ast.FuncDecl:
				if fn.Body != nil {
					f(fn, fn.Type, fn.Body)
				}
			case *ast.FuncLit:
				f(fn, fn.Type, fn.Body)
			}
			return true
		})
	}
}

func (a *goSliceAnalysis) run() *GoSlicePlan {
	p := &GoSlicePlan{Vars: map[*types.Var]bool{}, Reslices: map[*ast.SliceExpr]bool{}, Appends: map[*ast.CallExpr]bool{}, Nils: map[*ast.BinaryExpr]bool{}, Views: map[*types.Var]bool{}, ViewExprs: map[*ast.SliceExpr]bool{}, ViewMuts: map[*types.Var]bool{}, Assigns: map[*ast.AssignStmt]bool{}, ViewAssigns: map[*ast.AssignStmt]bool{}, ArgSlices: map[*ast.SliceExpr]bool{}, Truncates: map[*ast.SliceExpr]bool{}, problems: map[ast.Node]string{}}
	// The owners of the program's local slices: the innermost function
	// declaring each.
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		record := func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false // its own owner
			}
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := a.info.Defs[id].(*types.Var); ok && isSliceType(v.Type()) {
					a.owner[v], a.decl[v] = fn, id
				}
			}
			return true
		}
		ast.Inspect(typ, record)
		ast.Inspect(body, record)
	})
	// Seeds, and the joins of calls.
	truncates := map[*ast.SliceExpr]*types.Var{}
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		ast.Inspect(body, func(n ast.Node) bool {
			switch e := n.(type) {
			case *ast.CallExpr:
				if a.builtin(e, "cap") {
					if v := a.sliceVar(e.Args[0]); v != nil {
						a.seeds[v] = true
					}
				}
				if sig, ok := a.programCall(e); ok {
					for i, arg := range e.Args {
						if v := a.sliceVar(arg); v != nil && i < sig.Params().Len() && !(sig.Variadic() && i >= sig.Params().Len()-1) {
							a.union(v, sig.Params().At(i))
						}
						if x, ok := ast.Unparen(arg).(*ast.SliceExpr); ok {
							// f(s[i:j]): s's capacity bounds j, as a view's
							// does (RFC 0023, step 2). RFC 0004's suffix,
							// f(s[i:]) of a []int, reaches no further than
							// the length, and seeds nothing.
							if v := a.sliceVar(x.X); v != nil {
								if !suffixShape(a.info, e, x) {
									a.seeds[v] = true // seeds' keys are the seeds
								}
								a.argSlices[x] = true
							} else if a.arrayVar(x.X) != nil {
								a.argSlices[x] = true
							}
						}
					}
				}
			case *ast.BinaryExpr:
				if v := a.nilCompared(e); v != nil {
					a.seeds[v] = true
				}
			case *ast.AssignStmt:
				if v, x := a.selfReslice(e); v != nil {
					if a.truncation(v, x) {
						truncates[x] = v // a seed only with another
					} else {
						a.seeds[v] = true
					}
				}
				if t, x := a.viewDecl(e); t != nil {
					a.addView(t, x)
				}
			case *ast.ValueSpec:
				if t, x := a.viewSpec(e); t != nil {
					a.addView(t, x) // var t []T = s[i:j] (step 3b)
				}
			}
			return true
		})
	})
	roots := map[*types.Var]bool{}
	for v := range a.seeds {
		roots[a.find(v)] = true
	}
	for x, v := range truncates {
		if !roots[a.find(v)] {
			p.Truncates[x] = true
		}
	}
	if len(roots) == 0 {
		return p
	}
	for v := range a.owner {
		if roots[a.find(v)] {
			p.Vars[v] = true
		}
	}
	viewed := map[*types.Var]bool{}
	for t, x := range a.viewOf {
		p.Views[t], p.ViewExprs[x] = true, true
		viewed[a.find(t)] = true
	}
	for v := range p.Vars {
		if viewed[a.find(v)] && a.isParam(v) {
			p.Views[v] = true
		}
	}
	a.findViewMuts(p)
	p.ViewOf = a.viewOf
	for x := range a.argSlices {
		// A suffix of a slice that stays a Vec is RFC 0004's.
		if v := a.sliceVar(x.X); v == nil || p.Vars[v] {
			p.ArgSlices[x] = true
		}
	}
	a.check(p)
	a.checkViewLiveness(p)
	return p
}

// findViewMuts marks the views an element of which is changed, t[i] = x
// or t[i]++ (step 3).
func (a *goSliceAnalysis) findViewMuts(p *GoSlicePlan) {
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		var stack []ast.Node
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := a.info.Uses[id].(*types.Var); ok && a.viewOf[v] != nil && len(stack) >= 2 {
					switch stack[len(stack)-2].(type) {
					case *ast.IndexExpr, *ast.CallExpr: // t[i] = x, copy(t, s)
						if a.changes(stack) {
							p.ViewMuts[v] = true
						}
					}
				}
			}
			return true
		})
	})
}

// viewDecl returns t and s[i:j] of t := s[i:j], a two-index slice of a
// slice variable declaring another (step 2).
func (a *goSliceAnalysis) viewDecl(s *ast.AssignStmt) (*types.Var, *ast.SliceExpr) {
	if s.Tok != token.DEFINE || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil, nil
	}
	x, ok := ast.Unparen(s.Rhs[0]).(*ast.SliceExpr)
	if !ok || a.srcVar(x.X) == nil {
		return nil, nil
	}
	// One name declared with a slice: a new local slice variable.
	return a.info.Defs[s.Lhs[0].(*ast.Ident)].(*types.Var), x
}

// viewSpec returns t and s[i:j] of var t []T = s[i:j] (step 3b).
func (a *goSliceAnalysis) viewSpec(s *ast.ValueSpec) (*types.Var, *ast.SliceExpr) {
	if len(s.Names) != 1 || len(s.Values) != 1 {
		return nil, nil
	}
	x, ok := ast.Unparen(s.Values[0]).(*ast.SliceExpr)
	if !ok || a.srcVar(x.X) == nil {
		return nil, nil
	}
	// The slice or array is local, so the spec declares a local too.
	return a.info.Defs[s.Names[0]].(*types.Var), x
}

// addView records t, a view declared with x, a seed joined with the slice
// it views; a view of an array joins nothing (step 3b).
func (a *goSliceAnalysis) addView(t *types.Var, x *ast.SliceExpr) {
	a.seeds[t] = true
	if s := a.sliceVar(x.X); s != nil {
		a.union(t, s)
	}
	a.viewOf[t] = x
}

// srcVar returns the variable a view's s[i:j] slices: a local slice
// variable, or a local array of numbers, bools or strings (step 3b).
func (a *goSliceAnalysis) srcVar(e ast.Expr) *types.Var {
	if v := a.sliceVar(e); v != nil {
		return v
	}
	return a.arrayVar(e)
}

// arrayVar returns the local array variable e names, of elements a
// GoSlice may hold, or nil.
func (a *goSliceAnalysis) arrayVar(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, ok := a.info.Uses[id].(*types.Var)
	if !ok || v.Parent() == v.Pkg().Scope() {
		return nil // not a variable, or a package-level one
	}
	arr, ok := v.Type().Underlying().(*types.Array)
	if !ok || !goSliceElem(arr.Elem()) {
		return nil
	}
	return v
}

// isParam reports whether v is a parameter of the function that owns it.
func (a *goSliceAnalysis) isParam(v *types.Var) bool {
	if fn, ok := a.owner[v].(*ast.FuncDecl); ok {
		return isParamOf(a.info, fn.Type, v)
	}
	return isParamOf(a.info, a.owner[v].(*ast.FuncLit).Type, v)
}

// builtin reports whether e calls the built-in function name.
func (a *goSliceAnalysis) builtin(e *ast.CallExpr, name string) bool {
	id, ok := ast.Unparen(e.Fun).(*ast.Ident)
	if !ok {
		return false
	}
	b, ok := a.info.Uses[id].(*types.Builtin)
	return ok && b.Name() == name
}

// programCall returns the signature of the function of the program e
// calls, a declared function or method.
func (a *goSliceAnalysis) programCall(e *ast.CallExpr) (*types.Signature, bool) {
	var id *ast.Ident
	switch f := ast.Unparen(e.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return nil, false
	}
	fn, ok := a.info.Uses[id].(*types.Func)
	if !ok || fn.Pkg() == nil || !a.pkg.Local[fn.Pkg()] {
		return nil, false
	}
	return fn.Signature(), true
}

// nilCompared returns the slice variable e compares with nil, or nil.
func (a *goSliceAnalysis) nilCompared(e *ast.BinaryExpr) *types.Var {
	if e.Op != token.EQL && e.Op != token.NEQ {
		return nil
	}
	if a.info.Types[e.Y].IsNil() {
		return a.sliceVar(e.X)
	}
	if a.info.Types[e.X].IsNil() {
		return a.sliceVar(e.Y)
	}
	return nil
}

// selfReslice returns s and s[i:j] of s = s[i:j], a two-index slice of a
// slice variable assigned to itself.
func (a *goSliceAnalysis) selfReslice(s *ast.AssignStmt) (*types.Var, *ast.SliceExpr) {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil, nil
	}
	x, ok := ast.Unparen(s.Rhs[0]).(*ast.SliceExpr)
	if !ok {
		return nil, nil
	}
	v := a.sliceVar(s.Lhs[0])
	if v == nil || a.sliceVar(x.X) != v {
		return nil, nil
	}
	return v, x
}

// truncation reports whether s = x, x of selfReslice, is s = s[:0] (or
// s[0:0]) into a local variable, which seeds nothing: a slice that stays a
// Vec is cleared, and its capacity is never seen.
func (a *goSliceAnalysis) truncation(v *types.Var, x *ast.SliceExpr) bool {
	zero := func(e ast.Expr) bool {
		tv, ok := a.info.Types[e]
		return ok && tv.Value != nil && constant.Sign(tv.Value) == 0
	}
	return !x.Slice3 && (x.Low == nil || zero(x.Low)) && x.High != nil && zero(x.High) && !a.isParam(v)
}

// selfAppend returns s and the call of s = append(s, ...) into a slice
// variable.
func (a *goSliceAnalysis) selfAppend(s *ast.AssignStmt) (*types.Var, *ast.CallExpr) {
	if s.Tok != token.ASSIGN || len(s.Lhs) != 1 || len(s.Rhs) != 1 {
		return nil, nil
	}
	c, ok := ast.Unparen(s.Rhs[0]).(*ast.CallExpr)
	if !ok || !a.builtin(c, "append") || len(c.Args) == 0 {
		return nil, nil
	}
	v := a.sliceVar(s.Lhs[0])
	if v == nil || a.sliceVar(c.Args[0]) != v {
		return nil, nil
	}
	return v, c
}

// check finds the uses of p's GoSlices that step 1 translates, and the
// ones it refuses.
func (a *goSliceAnalysis) check(p *GoSlicePlan) {
	goLits := map[ast.Node]bool{} // the function literals go statements start
	for _, file := range a.pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				if lit, ok := ast.Unparen(g.Call.Fun).(*ast.FuncLit); ok {
					goLits[lit] = true
				}
			}
			return true
		})
	}
	refuseStep := func(n ast.Node, v *types.Var, what, step string) {
		if _, ok := p.problems[n]; !ok {
			p.problems[n] = fmt.Sprintf("%s of %s, a slice whose capacity or nil-ness the program observes (RFC 0021, %s),", what, v.Name(), step)
		}
	}
	refuse := func(n ast.Node, v *types.Var, what string) { refuseStep(n, v, what, "step 1") }
	for v := range p.Vars {
		if !goSliceElem(v.Type().Underlying().(*types.Slice).Elem()) {
			refuse(a.decl[v], v, "a slice of elements other than numbers, booleans and strings")
		}
		if lit, ok := a.owner[v].(*ast.FuncLit); ok && isParamOf(a.info, lit.Type, v) {
			refuse(a.decl[v], v, "a parameter of a function literal")
		}
		if fd, ok := a.owner[v].(*ast.FuncDecl); ok && Library(a.pkg) && fd.Name.IsExported() && isParamOf(a.info, fd.Type, v) {
			refuse(a.decl[v], v, "a parameter of an exported function of a library")
		}
	}
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		var stack []ast.Node
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false // checked as its own function
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			if v, ok := a.info.Defs[id].(*types.Var); ok && p.Vars[v] {
				if a.viewOf[v] != nil {
					return true // t := s[i:j], a view
				}
				if what := a.declProblem(stack); what != "" {
					refuse(id, v, what)
				}
				return true
			}
			v, ok := a.info.Uses[id].(*types.Var)
			if !ok || !p.Vars[v] {
				return true
			}
			if p.Views[v] {
				switch {
				case a.owner[v] != fn && goLits[fn]:
					refuseStep(id, v, "a view of an array used in a goroutine", "step 2")
				case a.owner[v] != fn:
					refuseStep(id, v, "a view of an array used in a function literal", "step 2")
				default:
					if what := a.viewUseProblem(p, v, stack); what != "" {
						refuseStep(id, v, what, "step 2")
					}
				}
				return true
			}
			if a.owner[v] != fn {
				refuse(id, v, "a use inside a function literal")
				return true
			}
			if what := a.useProblem(p, v, stack); what != "" {
				refuse(id, v, what)
			}
			return true
		})
	})
}

// isParamOf reports whether v is a parameter of typ.
func isParamOf(info *types.Info, typ *ast.FuncType, v *types.Var) bool {
	for _, f := range typ.Params.List {
		for _, id := range f.Names {
			if info.Defs[id] == v {
				return true
			}
		}
	}
	return false
}

// declProblem says what is refused of the declaration whose identifier
// ends stack, or "".
func (a *goSliceAnalysis) declProblem(stack []ast.Node) string {
	id := stack[len(stack)-1].(*ast.Ident)
	switch d := stack[len(stack)-2].(type) {
	case *ast.ValueSpec:
		if len(d.Values) == 0 {
			return "" // var s []T: nil
		}
		if len(d.Values) == len(d.Names) {
			for i, n := range d.Names {
				if n == id {
					return a.sourceProblem(d.Values[i])
				}
			}
		}
	case *ast.AssignStmt:
		if d.Tok == token.DEFINE && len(d.Lhs) == len(d.Rhs) {
			for i, l := range d.Lhs {
				if l == id {
					return a.sourceProblem(d.Rhs[i])
				}
			}
		}
	}
	return "a declaration other than var s []T, a literal or make"
}

// sourceProblem says what is refused of e, the value a GoSlice is
// declared with, or "".
func (a *goSliceAnalysis) sourceProblem(e ast.Expr) string {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return ""
	case *ast.CallExpr:
		if a.builtin(x, "make") {
			return ""
		}
	}
	return "a declaration other than var s []T, a literal or make"
}

// useProblem says what is refused of the use of GoSlice v whose
// identifier ends stack, or "".
func (a *goSliceAnalysis) useProblem(p *GoSlicePlan, v *types.Var, stack []ast.Node) string {
	id := stack[len(stack)-1].(*ast.Ident)
	parent := stack[len(stack)-2]
	switch e := parent.(type) {
	case *ast.ParenExpr:
		return "a parenthesized use"
	case *ast.CallExpr:
		if a.builtin(e, "len") || a.builtin(e, "cap") || a.builtin(e, "copy") {
			return "" // copy is checked as the built-in it is (step 3b)
		}
		if a.builtin(e, "append") && len(stack) >= 3 {
			if s, ok := stack[len(stack)-3].(*ast.AssignStmt); ok {
				if sv, c := a.selfAppend(s); sv == v && c == e && e.Args[0] == id {
					if e.Ellipsis.IsValid() {
						return "an append of a slice's elements (s = append(s, t...))"
					}
					p.Appends[e] = true
					return ""
				}
			}
			return "an append other than s = append(s, x, ...)"
		}
		if isFmtPrint(a.info, e) {
			for _, arg := range e.Args {
				if arg == id {
					return ""
				}
			}
		}
		if _, ok := a.programCall(e); ok {
			for i, arg := range e.Args {
				if arg == id {
					if len(stack) >= 3 {
						switch stack[len(stack)-3].(type) {
						case *ast.GoStmt, *ast.DeferStmt:
							return "passing it in a go or defer statement"
						}
					}
					if sig, _ := a.programCall(e); sig.Variadic() && i >= sig.Params().Len()-1 {
						return "passing it to a variadic parameter"
					}
					return ""
				}
			}
		}
	case *ast.IndexExpr:
		if e.X == id {
			return ""
		}
	case *ast.BinaryExpr:
		if a.nilCompared(e) == v {
			p.Nils[e] = true
			return ""
		}
	case *ast.RangeStmt:
		if e.X == id {
			return ""
		}
	case *ast.SliceExpr:
		if p.ViewExprs[e] && e.X == id {
			return "" // t := s[i:j]
		}
		if p.ArgSlices[e] {
			return a.argSliceProblem(p, e, stack[len(stack)-3]) // f(s[i:j])
		}
		if s, ok := stack[len(stack)-3].(*ast.AssignStmt); ok && e.X == id { // the slice is inside a statement
			if sv, x := a.selfReslice(s); sv == v && x == e {
				p.Reslices[e] = true
				return ""
			}
		}
		return "a slice expression other than s = s[i:j], s = s[i:j:k] and t := s[i:j] (step 3b)"
	case *ast.AssignStmt:
		for _, l := range e.Lhs {
			if l == id {
				if sv, _ := a.selfReslice(e); sv == v {
					return ""
				}
				if sv, _ := a.selfAppend(e); sv == v {
					return ""
				}
				if len(e.Lhs) == 1 && len(e.Rhs) == 1 && e.Tok == token.ASSIGN && a.sourceProblem(e.Rhs[0]) == "" {
					p.Assigns[e] = true // s = make(...), s = []T{...} (step 3b)
					return ""
				}
				return "an assignment other than s = s[i:j], s = append(s, x, ...), s = make(...) and s = []T{...}"
			}
		}
	}
	return "a use other than len, cap, indexing, range, printing, s = s[i:j], s = append(s, x, ...), comparing with nil or passing to a parameter"
}

// viewUseProblem says what is refused of the use of view v whose
// identifier ends stack, or "" (step 2).
func (a *goSliceAnalysis) viewUseProblem(p *GoSlicePlan, v *types.Var, stack []ast.Node) string {
	id := stack[len(stack)-1].(*ast.Ident)
	var grand ast.Node
	if len(stack) >= 3 {
		grand = stack[len(stack)-3]
	}
	switch e := stack[len(stack)-2].(type) {
	case *ast.ParenExpr:
		return "a parenthesized use"
	case *ast.CallExpr:
		switch {
		case a.builtin(e, "len") || a.builtin(e, "cap"):
			return ""
		case a.builtin(e, "append"):
			return "an append to a view of an array (RFC 0021, decision 4)"
		case a.builtin(e, "copy"):
			if e.Args[0] == id && a.viewOf[v] == nil {
				return "copying into a parameter that takes views"
			}
			return "" // into a view written through, or from any view (step 3b)
		case isFmtPrint(a.info, e):
			return ""
		}
		if sig, ok := a.programCall(e); ok {
			for i, arg := range e.Args {
				if arg != id {
					continue
				}
				switch grand.(type) {
				case *ast.GoStmt:
					return "passing a view of an array to a goroutine"
				case *ast.DeferStmt:
					return "passing a view of an array in a defer statement"
				}
				if sig.Variadic() && i >= sig.Params().Len()-1 {
					return "passing it to a variadic parameter"
				}
				return ""
			}
		}
	case *ast.IndexExpr: // a slice is never an index
		if g, ok := grand.(*ast.UnaryExpr); ok && g.Op == token.AND {
			return "the address of an element of a view of an array"
		}
		if !a.changes(stack) {
			return ""
		}
		if a.viewOf[v] == nil {
			return "a change through a parameter that takes views"
		}
		if src := a.sliceVar(a.viewOf[v].X); p.Views[src] {
			return "a change through a view of a view or of a parameter (step 3 writes through a view of the slice itself)"
		}
		return "" // a view written through (step 3)
	case *ast.BinaryExpr: // a slice is only compared with nil
		p.Nils[e] = true
		return ""
	case *ast.RangeStmt:
		if e.X == id {
			return ""
		}
	case *ast.SliceExpr: // of the view: a slice is never an index
		switch {
		case p.ArgSlices[e] && !p.ViewMuts[v]:
			return a.argSliceProblem(p, e, grand) // f(t[i:j])
		case p.ViewMuts[v]:
			return "a view of a view written through (step 3b)"
		case p.ViewExprs[e]:
			return "" // u := t[i:j], u := t[i:j:k]
		default:
			return "a reslice of a view of an array other than u := t[i:j] (step 3b)"
		}
	case *ast.ReturnStmt:
		return "returning a view of an array, which would outlive the array's owner"
	case *ast.CompositeLit, *ast.KeyValueExpr:
		return "a view of an array in a struct or other composite value"
	case *ast.AssignStmt:
		for _, l := range e.Lhs {
			if l != id {
				continue
			}
			if x, ok := ast.Unparen(e.Rhs[0]).(*ast.SliceExpr); ok && len(e.Lhs) == 1 && e.Tok == token.ASSIGN && a.viewOf[v] != nil && a.srcVar(x.X) != nil && a.srcVar(x.X) == a.srcVar(a.viewOf[v].X) {
				p.ViewExprs[x] = true
				p.ViewAssigns[e] = true // t = s[i:j] again (step 3b)
				return ""
			}
			return "an assignment to a view of an array other than t = s[i:j] of the slice it views"
		}
		return "copying a view of an array into another variable"
	}
	return "a use of a view of an array other than len, cap, reading an element, range, printing, u := t[i:j], comparing with nil or passing to a parameter"
}

// A site is a use of a slice variable, with the loops around it and the
// end of the statement it is in.
type site struct {
	n     *ast.Ident
	loops []ast.Node
	end   token.Pos
}

// checkViewLiveness refuses each change of a GoSlice while a view of its
// array is still used (decision 3): between the view's declaration and
// its last use, or inside a loop that uses the view and does not declare
// it, where the change comes before a later iteration's use.
func (a *goSliceAnalysis) checkViewLiveness(p *GoSlicePlan) {
	// The uses of each variable, and the changes of each GoSlice that is
	// not a view, with the loops around each.
	uses := map[*types.Var][]site{}
	changes := map[*types.Var][]site{}
	arrays := map[*types.Var]bool{} // the arrays views are of (step 3b)
	for _, x := range a.viewOf {
		if v := a.arrayVar(x.X); v != nil {
			arrays[v] = true
		}
	}
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		var stack []ast.Node
		ast.Inspect(body, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			v, ok := a.info.Uses[id].(*types.Var)
			if !ok || !p.Vars[v] && !arrays[v] {
				return true
			}
			var loops []ast.Node
			end := id.End()
			for _, s := range stack {
				switch s.(type) {
				case *ast.ForStmt, *ast.RangeStmt:
					loops = append(loops, s)
				}
				if st, ok := s.(ast.Stmt); ok && !isBlockish(st) {
					end = st.End() // the innermost statement, last
				}
			}
			uses[v] = append(uses[v], site{id, loops, end})
			if !p.Views[v] && a.changes(stack) {
				changes[v] = append(changes[v], site{id, loops, end})
			}
			return true
		})
	})
	var views []*types.Var
	for t := range a.viewOf {
		views = append(views, t)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].Pos() < views[j].Pos() })
	for _, t := range views {
		decl := a.decl[t].Pos()
		last := decl
		for _, u := range uses[t] {
			last = max(last, u.end) // a borrow lasts to the end of its statement
		}
		// The arrays t views: of the variable it slices, and of the
		// variables that one views, back to a GoSlice.
		for o := a.srcVar(a.viewOf[t].X); o != nil; o = a.viewSource(o) {
			for _, c := range changes[o] {
				if c.n.Pos() < decl {
					continue
				}
				live := c.n.Pos() < last
				for _, l := range c.loops {
					if l.Pos() <= decl && decl < l.End() {
						continue // t is declared again in each iteration
					}
					for _, u := range uses[t] {
						if l.Pos() <= u.n.Pos() && u.n.Pos() < l.End() {
							live = true
						}
					}
				}
				if _, ok := p.problems[c.n]; live && !ok {
					p.problems[c.n] = fmt.Sprintf("a change of %s while %s, a view of its array, is still used (RFC 0021, step 2),", o.Name(), t.Name())
				}
			}
		}
		if p.ViewMuts[t] {
			a.checkViewMut(p, t, decl, last, uses)
		}
	}
}

// checkViewMut refuses each use of the slice view t writes through, and
// each other view of its array, while t is still used (step 3): t is a
// mutable borrow of the array, which Rust lets nothing else touch.
func (a *goSliceAnalysis) checkViewMut(p *GoSlicePlan, t *types.Var, decl, last token.Pos, uses map[*types.Var][]site) {
	x := a.viewOf[t]
	o := a.srcVar(x.X)
	for _, u := range uses[o] {
		if u.n.Pos() < x.Pos() || u.n.Pos() >= last && !inLoopUsing(u.loops, decl, uses[t]) || u.n == x.X {
			continue
		}
		if _, ok := p.problems[u.n]; !ok {
			p.problems[u.n] = fmt.Sprintf("a use of %s while %s, a view of its array written through, is still used (RFC 0021, step 3),", o.Name(), t.Name())
		}
	}
	for w, wx := range a.viewOf {
		if w == t || a.srcVar(wx.X) != o {
			continue
		}
		wlast := a.decl[w].Pos()
		for _, u := range uses[w] {
			wlast = max(wlast, u.end)
		}
		if a.decl[w].Pos() < last && decl < wlast {
			if _, ok := p.problems[a.decl[t]]; !ok {
				p.problems[a.decl[t]] = fmt.Sprintf("a view of %s written through while %s, another view of its array, is still used (RFC 0021, step 3),", o.Name(), w.Name())
			}
		}
	}
}

// isBlockish reports whether st holds other statements, so that a use is
// in a statement inside it, not in it: a block, if, for, range, switch or
// select.
func isBlockish(st ast.Stmt) bool {
	switch st.(type) {
	case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt, *ast.CaseClause, *ast.CommClause, *ast.LabeledStmt:
		return true
	}
	return false
}

// inLoopUsing reports whether one of loops, the loops around a use, does
// not hold decl, a view's declaration, and holds one of its uses: the use
// comes before a later iteration's use of the view.
func inLoopUsing(loops []ast.Node, decl token.Pos, uses []site) bool {
	for _, l := range loops {
		if l.Pos() <= decl && decl < l.End() {
			continue
		}
		for _, u := range uses {
			if l.Pos() <= u.n.Pos() && u.n.Pos() < l.End() {
				return true
			}
		}
	}
	return false
}

// viewSource returns the variable view v slices, or nil if v is not a
// view declared by t := s[i:j].
func (a *goSliceAnalysis) viewSource(v *types.Var) *types.Var {
	if x := a.viewOf[v]; x != nil {
		return a.srcVar(x.X)
	}
	return nil
}

// changes reports whether the use of a GoSlice whose identifier ends
// stack changes it or its array: an assignment to it or to an element,
// ++ or -- of an element.
func (a *goSliceAnalysis) changes(stack []ast.Node) bool {
	n := stack[len(stack)-1]
	if x, ok := stack[len(stack)-2].(*ast.IndexExpr); ok { // a slice is never an index
		n = x
		stack = stack[:len(stack)-1]
	}
	switch s := stack[len(stack)-2].(type) {
	case *ast.AssignStmt:
		for _, l := range s.Lhs {
			if l == n {
				return true
			}
		}
	case *ast.IncDecStmt:
		return s.X == n
	case *ast.CallExpr:
		return a.builtin(s, "copy") && s.Args[0] == n // copy(dst, src) changes dst (step 3b)
	}
	return false
}

// isFmtPrint reports whether e calls a print function of package fmt.
func isFmtPrint(info *types.Info, e *ast.CallExpr) bool {
	sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	fn, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok || fn.Pkg() == nil || fn.Pkg().Path() != "fmt" {
		return false
	}
	switch fn.Name() {
	case "Print", "Println", "Printf", "Sprint", "Sprintln", "Sprintf", "Fprint", "Fprintln", "Fprintf", "Errorf":
		return true
	}
	return false
}

// goSliceElem reports whether a GoSlice may hold t in step 1: a number, a
// boolean or a string (rt::GoElem knows its Go size).
func goSliceElem(t types.Type) bool {
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsInteger|types.IsFloat|types.IsBoolean|types.IsString) != 0 && b.Info()&types.IsUntyped == 0 && b.Kind() != types.UnsafePointer
}

func isSliceType(t types.Type) bool {
	_, ok := t.Underlying().(*types.Slice)
	return ok
}

// checkGoSlices refuses the uses of GoSlices step 1 does not translate,
// and each append into one that gc's escape analysis does not report as
// growing on the heap.
func (c *checker) checkGoSlices() {
	p := GoSlices(c.pkg)
	var nodes []ast.Node
	for n := range p.problems {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Pos() < nodes[j].Pos() })
	for _, n := range nodes {
		c.unsupported(n, p.problems[n])
	}
	var appends []*ast.CallExpr
	for e := range p.Appends {
		appends = append(appends, e)
	}
	sort.Slice(appends, func(i, j int) bool { return appends[i].Pos() < appends[j].Pos() })
	if len(appends) > 0 && c.pkg.Escapes == nil && c.pkg.EscapesErr == nil {
		c.pkg.Escapes, c.pkg.EscapesErr = findEscapes(goCommand, os.Environ(), c.pkg.Dir)
	}
	for _, e := range appends {
		if c.pkg.EscapesErr != nil {
			c.unsupported(e, fmt.Sprintf("an append to a slice whose capacity the program observes, while %v (%s; RFC 0021, decision 6),", c.pkg.EscapesErr, goescape.Hint))
			continue
		}
		q := c.pkg.Fset.Position(e.Lparen)
		if !c.pkg.Escapes.Escapes(goescape.Pos{File: filepath.Base(q.Filename), Line: q.Line, Col: q.Column}) {
			c.unsupported(e, "an append to a slice whose capacity the program observes and that gc keeps on the stack, where the capacity follows gc's stack buffers (RFC 0021, decision 6),")
		}
	}
}

// findEscapes is goescape.Find; tests replace it. The checker asks gc
// itself unless its caller did (pkg.Escapes, pkg.EscapesErr).
var findEscapes = goescape.Find

// goCommand is the go command the checker runs.
const goCommand = "go"

// suffixShape reports whether s, an argument of call, is RFC 0004's
// read-only suffix, f(s[i:]) of a []int as a call's only argument, which
// the borrow checker plans on its own.
func suffixShape(info *types.Info, call *ast.CallExpr, s *ast.SliceExpr) bool {
	return len(call.Args) == 1 && s.Low != nil && s.High == nil && !s.Slice3 && types.Identical(info.Types[s.X].Type, types.NewSlice(types.Typ[types.Int]))
}

// argSliceProblem says what is refused of f(s[i:j]), s[i:j] passed to the
// call call, or "": a parameter whose capacity or nil-ness the callee
// observes takes a GoSlice, not a view.
func (a *goSliceAnalysis) argSliceProblem(p *GoSlicePlan, x *ast.SliceExpr, call ast.Node) string {
	c := call.(*ast.CallExpr)
	sig, _ := a.programCall(c)
	for i, arg := range c.Args {
		if arg == x && p.Vars[sig.Params().At(i)] {
			return "a slice expression passed to a parameter whose capacity or nil-ness the function observes"
		}
	}
	return ""
}
