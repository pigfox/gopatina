package subset

import (
	"fmt"
	"go/ast"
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
//     reslices into itself (s = s[i:j], s = s[i:], s = s[:j]).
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
	a := &goSliceAnalysis{pkg: pkg, info: pkg.Info, parent: map[*types.Var]*types.Var{}, seeds: map[*types.Var]bool{}, owner: map[*types.Var]ast.Node{}, decl: map[*types.Var]*ast.Ident{}}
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
	p := &GoSlicePlan{Vars: map[*types.Var]bool{}, Reslices: map[*ast.SliceExpr]bool{}, Appends: map[*ast.CallExpr]bool{}, Nils: map[*ast.BinaryExpr]bool{}, problems: map[ast.Node]string{}}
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
					}
				}
			case *ast.BinaryExpr:
				if v := a.nilCompared(e); v != nil {
					a.seeds[v] = true
				}
			case *ast.AssignStmt:
				if v, _ := a.selfReslice(e); v != nil {
					a.seeds[v] = true
				}
			}
			return true
		})
	})
	roots := map[*types.Var]bool{}
	for v := range a.seeds {
		roots[a.find(v)] = true
	}
	if len(roots) == 0 {
		return p
	}
	for v := range a.owner {
		if roots[a.find(v)] {
			p.Vars[v] = true
		}
	}
	a.check(p)
	return p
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
	if !ok || x.Slice3 {
		return nil, nil
	}
	v := a.sliceVar(s.Lhs[0])
	if v == nil || a.sliceVar(x.X) != v {
		return nil, nil
	}
	return v, x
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
	refuse := func(n ast.Node, v *types.Var, what string) {
		if _, ok := p.problems[n]; !ok {
			p.problems[n] = fmt.Sprintf("%s of %s, a slice whose capacity or nil-ness the program observes (RFC 0021, step 1),", what, v.Name())
		}
	}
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
				if what := a.declProblem(stack); what != "" {
					refuse(id, v, what)
				}
				return true
			}
			v, ok := a.info.Uses[id].(*types.Var)
			if !ok || !p.Vars[v] {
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
		if a.builtin(e, "len") || a.builtin(e, "cap") {
			return ""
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
		if s, ok := stack[len(stack)-3].(*ast.AssignStmt); ok && e.X == id { // the slice is inside a statement
			if sv, x := a.selfReslice(s); sv == v && x == e {
				p.Reslices[e] = true
				return ""
			}
		}
		if e.Slice3 {
			return "a three-index slice (step 3)"
		}
		return "a slice expression other than s = s[i:j] (a view of the array, step 2)"
	case *ast.AssignStmt:
		for _, l := range e.Lhs {
			if l == id {
				if sv, _ := a.selfReslice(e); sv == v {
					return ""
				}
				if sv, _ := a.selfAppend(e); sv == v {
					return ""
				}
				return "an assignment other than s = s[i:j] and s = append(s, x, ...)"
			}
		}
	}
	return "a use other than len, cap, indexing, range, printing, s = s[i:j], s = append(s, x, ...), comparing with nil or passing to a parameter"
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
