package subset

import (
	"go/ast"
	"go/token"
	"go/types"
)

// The containers' second run (RFC 0024): GoStrs in the elements of slices
// and arrays, and in the keys and values of maps.
//
// An element is a place, as a local or a field is, but a slice is shared
// by every value that aliases it, and a value moves between the variables,
// fields, parameters and results of its type. So the place is the
// container's type: each slice, array or map type whose elements (or
// keys) are strings has one element place (and one key place), whose kind
// is the largest of the values stored in any value of that type. Types
// with the same underlying type share it, since Go assigns one to the
// other freely. A GoStr element place makes the type's elements
// rt::GoStr in Rust, everywhere in the package.
//
// Values are stored in an element by x[i] = s (and +=), m[k] = s, a
// composite literal, append, and in a key by any m[k], delete(m, k) and a
// literal's keys. A variable defined by a range over such a container, or
// by v, ok := m[k], takes the element's (or key's) kind.
//
// A value of such a type may not leave the package's own code: it is
// refused by name when passed to or returned from another package or a
// function, read from another package's variable, held by a named type
// of another package, made an interface value, taken out of one by a
// type assertion, held by a global (the third run), passed in go or defer,
// held by a struct a sync.Mutex guards, or seen by a library's users.

// strContainer is a slice, array or map type, by its underlying type,
// whose elements or keys are strings, with the places that hold them.
type strContainer struct {
	t         types.Type
	elem, key *types.Var // nil where not a string
}

// GoStrContainer is a container type whose elements or keys are GoStrs,
// and the value stored that made each one, for -explain.
type GoStrContainer struct {
	Type            types.Type // underlying: a slice, array or map
	Elem, Key       bool
	ElemWhy, KeyWhy ast.Expr
	// elemVar and keyVar are the places, for the reasons' chains.
	elemVar, keyVar *types.Var
}

// Container reports whether the elements, and the keys, of slice, array
// or map type t are GoStrs. A pointer to an array is its array.
func (p *GoStrPlan) Container(t types.Type) (elem, key bool) {
	c := p.containerOf(t)
	if c == nil {
		return false, false
	}
	return c.Elem, c.Key
}

func (p *GoStrPlan) containerOf(t types.Type) *GoStrContainer {
	u := derefArray(t).Underlying()
	for _, c := range p.Containers {
		if types.Identical(c.Type, u) {
			return c
		}
	}
	return nil
}

// derefArray returns the array a pointer to an array points to, and any
// other type as it is.
func derefArray(t types.Type) types.Type {
	if p, ok := t.Underlying().(*types.Pointer); ok {
		if _, ok := p.Elem().Underlying().(*types.Array); ok {
			return p.Elem()
		}
	}
	return t
}

// container returns the places of container type t (a pointer to an
// array is its array), made on first use, or nil.
func (a *goStrAnalysis) container(t types.Type) *strContainer {
	u := derefArray(t).Underlying()
	var elem, key types.Type
	switch x := u.(type) {
	case *types.Slice:
		elem = x.Elem()
	case *types.Array:
		elem = x.Elem()
	case *types.Map:
		elem, key = x.Elem(), x.Key()
	default:
		return nil
	}
	es, ks := isString(elem), key != nil && isString(key)
	if !es && !ks {
		return nil
	}
	for _, c := range a.containers {
		if types.Identical(c.t, u) {
			return c
		}
	}
	// A place's kind is at least valid: a container may also be made
	// where no store is seen, by another package (strings.Split).
	c := &strContainer{t: u}
	if es {
		c.elem = types.NewVar(token.NoPos, nil, "", elem)
		a.synth[c.elem], a.kinds[c.elem] = c, kindValid
	}
	if ks {
		c.key = types.NewVar(token.NoPos, nil, "", key)
		a.synth[c.key], a.kinds[c.key] = c, kindValid
	}
	a.containers = append(a.containers, c)
	return c
}

// elemPlace returns the element place e, x[i] of a string container,
// names, or nil.
func (a *goStrAnalysis) elemPlace(e ast.Expr) *types.Var {
	ix, ok := ast.Unparen(e).(*ast.IndexExpr)
	if !ok {
		return nil
	}
	if c := a.container(a.info.Types[ix.X].Type); c != nil {
		return c.elem
	}
	return nil
}

// isMap reports whether container c is a map.
func (c *strContainer) isMap() bool {
	_, ok := c.t.(*types.Map)
	return ok
}

// containerFlows records the values node n stores in elements and keys,
// and reports whether n is one it handles.
func (a *goStrAnalysis) containerFlows(n ast.Node) {
	switch s := n.(type) {
	case *ast.IndexExpr:
		if c := a.container(a.info.Types[s.X].Type); c != nil && c.isMap() && c.key != nil {
			a.flows = append(a.flows, strFlow{v: c.key, e: s.Index}) // any key used
		}
	case *ast.CompositeLit:
		c := a.container(a.info.Types[s].Type)
		if c == nil {
			return
		}
		for _, el := range s.Elts {
			val := el
			if kv, ok := el.(*ast.KeyValueExpr); ok {
				val = kv.Value
				if c.isMap() && c.key != nil {
					a.flows = append(a.flows, strFlow{v: c.key, e: kv.Key})
				}
			}
			if c.elem != nil {
				a.flows = append(a.flows, strFlow{v: c.elem, e: val})
			}
		}
	case *ast.CallExpr:
		switch a.builtin(s) {
		case "append":
			if c := a.container(a.info.Types[s].Type); c != nil && c.elem != nil && !s.Ellipsis.IsValid() {
				for _, arg := range s.Args[1:] {
					a.flows = append(a.flows, strFlow{v: c.elem, e: arg})
				}
			}
		case "delete":
			if c := a.container(a.info.Types[s.Args[0]].Type); c != nil && c.key != nil {
				a.flows = append(a.flows, strFlow{v: c.key, e: s.Args[1]})
			}
		}
	}
}

// builtin returns the name of the builtin function c calls, or "".
func (a *goStrAnalysis) builtin(c *ast.CallExpr) string {
	id, ok := ast.Unparen(c.Fun).(*ast.Ident)
	if !ok {
		return ""
	}
	if b, ok := a.info.Uses[id].(*types.Builtin); ok {
		return b.Name()
	}
	return ""
}

// rangeFlows records a range over a string container: its key and value
// variables take the key's and the element's kinds. It reports whether
// the range is over one.
func (a *goStrAnalysis) rangeFlows(s *ast.RangeStmt) bool {
	c := a.container(a.info.Types[s.X].Type)
	if c == nil {
		return false
	}
	bind := func(e ast.Expr, from *types.Var) {
		v := a.place(e) // a string place only where from is a string
		if v == nil {
			return
		}
		f := strFlow{v: v, e: s.X, res: from}
		a.flows = append(a.flows, f)
		a.binds = append(a.binds, f)
	}
	if s.Key != nil && c.isMap() {
		bind(s.Key, c.key)
	}
	if s.Value != nil {
		bind(s.Value, c.elem)
	}
	return true
}

// lookupFlow records v, ok := m[k] of a map whose values are strings, and
// reports whether rhs is one.
func (a *goStrAnalysis) lookupFlow(vars []*types.Var, rhs ast.Expr) bool {
	ix, ok := ast.Unparen(rhs).(*ast.IndexExpr)
	if !ok {
		return false
	}
	c := a.container(a.info.Types[ix.X].Type)
	if c == nil || !c.isMap() || c.elem == nil {
		return false
	}
	if vars[0] != nil {
		f := strFlow{v: vars[0], e: rhs, res: c.elem}
		a.flows = append(a.flows, f)
		a.binds = append(a.binds, f)
	}
	return true
}

// containerPlan records the GoStr containers in p.
func (a *goStrAnalysis) containerPlan(p *GoStrPlan) {
	for _, c := range a.containers {
		gc := &GoStrContainer{Type: c.t, elemVar: c.elem, keyVar: c.key}
		if c.elem != nil && a.kinds[c.elem] == kindBytes {
			gc.Elem, gc.ElemWhy = true, p.Why[c.elem]
			p.Elems[c.elem] = true
		}
		if c.key != nil && a.kinds[c.key] == kindBytes {
			gc.Key, gc.KeyWhy = true, p.Why[c.key]
			p.Elems[c.key] = true
		}
		if gc.Elem || gc.Key {
			p.Containers = append(p.Containers, gc)
		}
	}
}

// holdsContainer reports whether a value of type t holds a GoStr
// container: is one, or a pointer, slice, array, map, struct or channel
// holding one.
func holdsContainer(p *GoStrPlan, t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if u, ok := t.Underlying().(*types.Pointer); ok {
		return holdsContainer(p, u.Elem(), seen)
	}
	if e, k := p.Container(t); e || k {
		return true
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if holdsContainer(p, u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Tuple: // v, ok := x.([]string) records the pair
		for i := 0; i < u.Len(); i++ {
			if holdsContainer(p, u.At(i).Type(), seen) {
				return true
			}
		}
	case *types.Slice:
		return holdsContainer(p, u.Elem(), seen)
	case *types.Array:
		return holdsContainer(p, u.Elem(), seen)
	case *types.Map:
		return holdsContainer(p, u.Key(), seen) || holdsContainer(p, u.Elem(), seen)
	case *types.Chan:
		return holdsContainer(p, u.Elem(), seen)
	}
	return false
}

// foreignHolds reports whether type t mentions a named type of another
// package that holds a GoStr container.
func (a *goStrAnalysis) foreignHolds(p *GoStrPlan, t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	if n, ok := types.Unalias(t).(*types.Named); ok {
		if n.Obj().Pkg() != nil && n.Obj().Pkg() != a.pkg.Types {
			return holdsContainer(p, n.Underlying(), map[types.Type]bool{})
		}
	}
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if a.foreignHolds(p, u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Pointer:
		return a.foreignHolds(p, u.Elem(), seen)
	case *types.Slice:
		return a.foreignHolds(p, u.Elem(), seen)
	case *types.Array:
		return a.foreignHolds(p, u.Elem(), seen)
	case *types.Map:
		return a.foreignHolds(p, u.Key(), seen) || a.foreignHolds(p, u.Elem(), seen)
	case *types.Chan:
		return a.foreignHolds(p, u.Elem(), seen)
	}
	return false
}

const (
	containerOut    = "a slice, array or map holding strings that may not be valid UTF-8 passed to or returned from another package (RFC 0024)"
	containerGlobal = "a global holding a slice, array or map of strings that may not be valid UTF-8 (RFC 0024, the containers' third run)"
	containerGo     = "a slice, array or map holding strings that may not be valid UTF-8 passed to a goroutine or a deferred call (RFC 0024)"
	containerAssert = "a slice, array or map holding strings that may not be valid UTF-8 taken out of an interface value (RFC 0024)"
	containerType   = "a type of another package holding strings that may not be valid UTF-8 (RFC 0024)"
	containerPtr    = "a pointer to an element of a slice, array or map holding strings that may not be valid UTF-8 (RFC 0024)"
	containerBind   = "a string variable defined by a range or a map lookup that holds bytes that may not be valid UTF-8 where its container's strings do not (RFC 0024)"
	containerLib    = "a library's exported function, type or variable holding a slice, array or map of strings that may not be valid UTF-8 (RFC 0024)"
	containerGuard  = "a field of a struct a sync.Mutex guards that holds a slice, array or map of strings that may not be valid UTF-8 (RFC 0024)"
	containerMapCat = "a map value that may not be valid UTF-8 changed by += (RFC 0024)"
)

// mapElem reports whether e is m[k] of a map whose values are strings.
func (a *goStrAnalysis) mapElem(e ast.Expr) bool {
	ix, ok := ast.Unparen(e).(*ast.IndexExpr)
	if !ok {
		return false
	}
	c := a.container(a.info.Types[ix.X].Type)
	return c != nil && c.isMap() && c.elem != nil
}

// containerProblems refuses the uses of a GoStr container its run does
// not translate.
func (a *goStrAnalysis) containerProblems(p *GoStrPlan) {
	for v := range p.Elems {
		switch how := a.odd[v]; {
		case how == "a pointer to it":
			p.problems[a.decl[v]] = containerPtr
		case how != "":
			p.problems[a.decl[v]] = "an element of a slice, array or map holding strings that may not be valid UTF-8, stored by " + how + " (RFC 0024)"
		}
	}
	for _, f := range a.binds {
		if (p.Vars[f.v] || p.Elems[f.v]) && !p.Elems[f.res] {
			at := a.decl[f.v]
			if at == nil || a.synth[f.v] != nil {
				at = f.e
			}
			p.problems[at] = containerBind
		}
	}
	if len(p.Containers) == 0 {
		return
	}
	holds := func(t types.Type) bool { return holdsContainer(p, t, map[types.Type]bool{}) }
	lib := a.pkg.Types.Name() != "main"
	for _, file := range a.pkg.Files {
		for _, d := range file.Decls {
			switch d := d.(type) {
			case *ast.GenDecl:
				a.declProblems(p, d, lib, holds)
			case *ast.FuncDecl:
				fn := a.info.Defs[d.Name].(*types.Func)
				if lib && d.Name.IsExported() && exportedRecv(fn) && tupleHolds(fn.Signature(), holds) {
					p.problems[d.Name] = containerLib
				}
			}
		}
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			e, ok := n.(ast.Expr)
			if !ok {
				if cc, ok := n.(*ast.CaseClause); ok {
					if v, ok := a.info.Implicits[cc].(*types.Var); ok && holds(v.Type()) {
						p.problems[cc] = containerAssert
					}
				}
				return true
			}
			t := a.info.Types[e].Type
			if t == nil || a.info.Types[e].IsType() || !holds(t) {
				return true
			}
			if _, done := p.problems[e]; done {
				return true // an interface value, say
			}
			if msg := a.containerUse(p, e, stack); msg != "" {
				p.problems[e] = msg
			}
			return true
		})
	}
}

// exportedRecv reports whether fn is a function, or a method whose
// receiver's type is exported.
func exportedRecv(fn *types.Func) bool {
	r := fn.Signature().Recv()
	if r == nil {
		return true
	}
	t := r.Type()
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Exported()
}

// tupleHolds reports whether a parameter or result of sig holds a GoStr
// container.
func tupleHolds(sig *types.Signature, holds func(types.Type) bool) bool {
	for _, tup := range []*types.Tuple{sig.Params(), sig.Results()} {
		for i := 0; i < tup.Len(); i++ {
			if holds(tup.At(i).Type()) {
				return true
			}
		}
	}
	return false
}

// declProblems refuses a library's exported type or variable, a global
// and a struct a sync.Mutex guards that hold a GoStr container.
func (a *goStrAnalysis) declProblems(p *GoStrPlan, d *ast.GenDecl, lib bool, holds func(types.Type) bool) {
	for _, s := range d.Specs {
		switch s := s.(type) {
		case *ast.ValueSpec:
			for _, name := range s.Names { // a constant is never a container
				if v, ok := a.info.Defs[name].(*types.Var); ok && holds(v.Type()) {
					p.problems[name] = containerGlobal
				}
			}
		case *ast.TypeSpec:
			obj := a.info.Defs[s.Name].(*types.TypeName)
			switch {
			case lib && s.Name.IsExported() && holds(obj.Type().Underlying()):
				p.problems[s.Name] = containerLib
			case MutexField(obj.Type()) != nil && holds(obj.Type().Underlying()):
				p.problems[s.Name] = containerGuard
			}
		}
	}
}

// containerUse says what is refused of expression e, of a type holding a
// GoStr container, on top of stack, or "".
func (a *goStrAnalysis) containerUse(p *GoStrPlan, e ast.Expr, stack []ast.Node) string {
	if a.foreignHolds(p, a.info.Types[e].Type, map[types.Type]bool{}) {
		return containerType
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v, ok := a.info.Uses[x].(*types.Var); ok && v.Parent() == a.pkg.Types.Scope() {
			return containerGlobal
		}
	case *ast.SelectorExpr:
		if v, ok := a.info.Uses[x.Sel].(*types.Var); ok && a.info.Selections[x] == nil && v.Pkg() != a.pkg.Types {
			return containerOut // another package's variable
		}
	case *ast.CallExpr:
		if a.outsideCall(x) {
			return containerOut // its result
		}
	case *ast.TypeAssertExpr:
		return containerAssert
	}
	i := len(stack) - 2 // the file is at the bottom: an expression has a parent
	for {
		if _, ok := stack[i].(*ast.ParenExpr); !ok {
			break
		}
		i--
	}
	c, ok := stack[i].(*ast.CallExpr)
	if !ok || ast.Unparen(c.Fun) == ast.Unparen(e) || a.info.Types[c.Fun].IsType() {
		return ""
	}
	if i > 0 {
		switch stack[i-1].(type) {
		case *ast.GoStmt, *ast.DeferStmt:
			return containerGo
		}
	}
	if a.outsideCall(c) {
		return containerOut
	}
	return ""
}

// outsideCall reports whether c calls a function of another package,
// rather than a builtin, a conversion or a function of the package. (A
// generic function of the package is one of its own by now: the loader
// has made each instance a function of its own.)
func (a *goStrAnalysis) outsideCall(c *ast.CallExpr) bool {
	if a.info.Types[c.Fun].IsType() || a.builtin(c) != "" {
		return false
	}
	var id *ast.Ident
	switch f := ast.Unparen(c.Fun).(type) {
	case *ast.Ident:
		id = f
	case *ast.SelectorExpr:
		id = f.Sel
	default:
		return false // a function value the package made
	}
	obj := a.info.Uses[id]
	return obj != nil && obj.Pkg() != nil && obj.Pkg() != a.pkg.Types
}
