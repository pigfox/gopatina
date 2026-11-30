package subset

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"sort"
	"sync"

	"github.com/pigfox/gopatina/internal/load"
)

// Go strings that may not be valid UTF-8 (RFC 0024, step 1). A Go string
// holds any bytes; a Rust String holds valid UTF-8 only. A string value
// that may hold other bytes is an rt::GoStr in Rust, its bytes as Go has
// them; every other string stays a String, and its program's Rust is
// unchanged (decision 1).
//
// Each string expression has a kind, one of three, ordered:
//
//   - ascii: its bytes are all below 0x80, so any slice of it is valid;
//   - valid: valid UTF-8, as a Rust String holds it;
//   - bytes: it may hold any bytes, an rt::GoStr.
//
// A constant is ascii or valid. string(b) of a []byte is bytes, a seed. A
// slice s[i:j] is ascii when s is, and otherwise bytes, a seed, since its
// bounds may fall inside a UTF-8 sequence. A concatenation is the larger
// of its operands' kinds. A local string variable or parameter has the
// largest kind of the values the program stores in it: its assignments and
// declarations, and for a parameter the arguments of every direct call. A
// variable defined some other way (a range, a multi-value assignment, a
// type switch, through its address), and a parameter of a function the
// program may call some other way (a method, a function value, a function
// literal, a library's exported function) is at least valid. Anything else
// is valid: Strings everywhere else hold only valid values, since a bytes
// value may not be stored there (below), and the standard functions are
// trusted per decision 2 or translated from source.
//
// The kinds are the least fixed point of those rules, which does not
// depend on the order the program is walked in.
//
// Step 1 translates a bytes value used only as follows, and refuses any
// other use by name: stored in a local variable (declared, defined or
// assigned), passed to a parameter of a function of the program called
// directly, measured with len, indexed, sliced, compared (==, !=, <, <=,
// >, >=) and printed by fmt.Println. Step 2 adds the rest of Go's string
// operations.

type strKind int

const (
	kindASCII strKind = iota
	kindValid
	kindBytes
)

// GoStrPlan is the program's GoStrs.
type GoStrPlan struct {
	// Vars are the GoStr local variables and parameters.
	Vars map[*types.Var]bool
	// Exprs are the expressions whose value is a GoStr: a GoStr
	// variable's uses, the seeds, and slices of either.
	Exprs map[ast.Expr]bool
	// Seeds are the s[i:j] and string(b) that make a GoStr.
	Seeds map[ast.Expr]bool
	// Why is, for each GoStr variable, the value stored in it that made
	// it one, for -explain.
	Why map[*types.Var]ast.Expr
	// Params are the parameters among the program's string variables.
	Params map[*types.Var]bool
	// problems are the uses step 1 refuses, by node.
	problems map[ast.Node]string
}

var (
	goStrMu    sync.Mutex
	goStrCache = map[*load.Package]*GoStrPlan{}
)

// GoStrs returns pkg's GoStrs, computed once.
func GoStrs(pkg *load.Package) *GoStrPlan {
	goStrMu.Lock()
	defer goStrMu.Unlock()
	if p, ok := goStrCache[pkg]; ok {
		return p
	}
	a := &goStrAnalysis{pkg: pkg, info: pkg.Info, kinds: map[*types.Var]strKind{}, owner: map[*types.Var]ast.Node{}, decl: map[*types.Var]ast.Node{}, odd: map[*types.Var]string{}}
	p := a.run()
	goStrCache[pkg] = p
	return p
}

type goStrAnalysis struct {
	pkg   *load.Package
	info  *types.Info
	kinds map[*types.Var]strKind
	// owner is the function that declares each local string variable.
	owner map[*types.Var]ast.Node
	// decl is each local string variable's declaration.
	decl map[*types.Var]ast.Node
	// odd says how a variable is defined other than by an assignment, a
	// declaration or a direct call, which a GoStr cannot be.
	odd map[*types.Var]string
	// flows are the values stored in each variable.
	flows []strFlow
}

type strFlow struct {
	v *types.Var
	e ast.Expr
	// cat is set for v += e: v's own value is part of the new one.
	cat bool
}

func (a *goStrAnalysis) eachFunc(f func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt)) {
	(&goSliceAnalysis{pkg: a.pkg}).eachFunc(f)
}

// strVar returns the local string variable or parameter e names, or nil.
func (a *goStrAnalysis) strVar(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, ok := a.info.Uses[id].(*types.Var)
	if !ok {
		v, ok = a.info.Defs[id].(*types.Var)
	}
	if !ok || a.owner[v] == nil {
		return nil
	}
	return v
}

func (a *goStrAnalysis) raise(v *types.Var, k strKind) bool {
	if k > a.kinds[v] {
		a.kinds[v] = k
		return true
	}
	return false
}

// kind returns the kind of string expression e under the variables' kinds
// so far.
func (a *goStrAnalysis) kind(e ast.Expr) strKind {
	tv := a.info.Types[e]
	if tv.Value != nil {
		for _, b := range []byte(constant.StringVal(tv.Value)) {
			if b >= 0x80 {
				return kindValid
			}
		}
		return kindASCII
	}
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		if v := a.strVar(x); v != nil {
			return a.kinds[v]
		}
	case *ast.SliceExpr:
		if isString(a.info.Types[x.X].Type) && a.kind(x.X) == kindASCII {
			return kindASCII
		}
		return kindBytes
	case *ast.CallExpr:
		if a.byteConversion(x) {
			return kindBytes
		}
		if tv := a.info.Types[x.Fun]; tv.IsType() && len(x.Args) == 1 && isString(a.info.Types[x.Args[0]].Type) {
			return a.kind(x.Args[0]) // string(s) of a named string
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return max(a.kind(x.X), a.kind(x.Y))
		}
	}
	return kindValid
}

// byteConversion reports whether e is string(b) of a []byte.
func (a *goStrAnalysis) byteConversion(e *ast.CallExpr) bool {
	return a.info.Types[e.Fun].IsType() && len(e.Args) == 1 && isString(a.info.Types[e].Type) && isByteSlice(a.info.Types[e.Args[0]].Type)
}

func (a *goStrAnalysis) run() *GoStrPlan {
	p := &GoStrPlan{Vars: map[*types.Var]bool{}, Exprs: map[ast.Expr]bool{}, Seeds: map[ast.Expr]bool{}, Why: map[*types.Var]ast.Expr{}, Params: map[*types.Var]bool{}, problems: map[ast.Node]string{}}
	indirect := a.indirectFuncs()
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		record := func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false // its own owner
			}
			if id, ok := n.(*ast.Ident); ok {
				if v, ok := a.info.Defs[id].(*types.Var); ok && isString(v.Type()) {
					a.owner[v], a.decl[v] = fn, id
				}
			}
			return true
		}
		ast.Inspect(typ, record)
		ast.Inspect(body, record)
		a.params(p, fn, typ, indirect)
	})
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		ast.Inspect(body, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false
			}
			a.flowsOf(n)
			return true
		})
	})
	for changed := true; changed; {
		changed = false
		for _, f := range a.flows {
			k := a.kind(f.e)
			if f.cat {
				k = max(k, a.kinds[f.v])
			}
			if a.raise(f.v, k) {
				changed = true
				if k == kindBytes {
					p.Why[f.v] = f.e
				}
			}
		}
	}
	for v, k := range a.kinds {
		if k == kindBytes {
			p.Vars[v] = true
		}
	}
	a.check(p)
	return p
}

// indirectFuncs returns the functions of the program that may be called
// other than by a direct call the analysis sees.
func (a *goStrAnalysis) indirectFuncs() map[*types.Func]bool {
	out := map[*types.Func]bool{}
	lib := a.pkg.Types.Name() != "main"
	for _, file := range a.pkg.Files {
		var stack []ast.Node
		ast.Inspect(file, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok {
				return true
			}
			fn, ok := a.info.Uses[id].(*types.Func)
			if !ok {
				if fn, ok := a.info.Defs[id].(*types.Func); ok {
					sig := fn.Signature()
					if sig.Recv() != nil || (lib && fn.Exported()) {
						out[fn] = true // a method, or a library's API
					}
				}
				return true
			}
			if !called(stack) {
				out[fn] = true // a function value
			}
			return true
		})
	}
	return out
}

// called reports whether the identifier on top of stack is the function a
// call calls: f(...) or x.f(...).
func called(stack []ast.Node) bool {
	id := stack[len(stack)-1]
	i := len(stack) - 2
	if sel, ok := stack[i].(*ast.SelectorExpr); ok && sel.Sel == id {
		id, i = sel, i-1
	}
	for i >= 0 {
		if p, ok := stack[i].(*ast.ParenExpr); ok {
			id, i = p, i-1
			continue
		}
		break
	}
	c, ok := stack[i].(*ast.CallExpr)
	return ok && c.Fun == id
}

// params sets the floor of the parameters of a function the program may
// call some other way than directly.
func (a *goStrAnalysis) params(p *GoStrPlan, fn ast.Node, typ *ast.FuncType, indirect map[*types.Func]bool) {
	open := true
	if d, ok := fn.(*ast.FuncDecl); ok {
		f, _ := a.info.Defs[d.Name].(*types.Func)
		open = f == nil || indirect[f]
	}
	for _, list := range []*ast.FieldList{typ.Params, typ.Results} {
		if list == nil {
			continue
		}
		for _, field := range list.List {
			for _, name := range field.Names {
				v, ok := a.info.Defs[name].(*types.Var)
				if !ok || !isString(v.Type()) {
					continue
				}
				p.Params[v] = list == typ.Params
				if open || list == typ.Results {
					a.kinds[v] = kindValid
				}
			}
		}
	}
}

// flowsOf records the values node n stores in local string variables.
func (a *goStrAnalysis) flowsOf(n ast.Node) {
	switch s := n.(type) {
	case *ast.AssignStmt:
		if len(s.Lhs) == len(s.Rhs) {
			for i, l := range s.Lhs {
				if v := a.strVar(l); v != nil {
					a.flows = append(a.flows, strFlow{v: v, e: s.Rhs[i], cat: s.Tok == token.ADD_ASSIGN})
				}
			}
			return
		}
		for _, l := range s.Lhs {
			if v := a.strVar(l); v != nil {
				a.oddDef(v, "a multi-value assignment")
			}
		}
	case *ast.ValueSpec:
		for i, name := range s.Names {
			v := a.strVar(name)
			switch {
			case v == nil:
			case len(s.Values) == len(s.Names):
				a.flows = append(a.flows, strFlow{v: v, e: s.Values[i]})
			case len(s.Values) > 0:
				a.oddDef(v, "a multi-value declaration")
			}
		}
	case *ast.RangeStmt:
		for _, e := range []ast.Expr{s.Key, s.Value} {
			if v := a.strVar(e); v != nil {
				a.oddDef(v, "a range")
			}
		}
	case *ast.UnaryExpr:
		if v := a.strVar(s.X); v != nil && s.Op == token.AND {
			a.oddDef(v, "a pointer to it")
		}
	case *ast.CallExpr:
		sig, ok := (&goSliceAnalysis{pkg: a.pkg, info: a.info}).programCall(s)
		if !ok {
			return
		}
		for i, arg := range s.Args {
			if i >= sig.Params().Len() || (sig.Variadic() && i >= sig.Params().Len()-1) {
				break
			}
			if v := sig.Params().At(i); a.owner[v] != nil {
				a.flows = append(a.flows, strFlow{v: v, e: arg})
			}
		}
	case *ast.TypeSwitchStmt:
		if cl := s.Body; cl != nil {
			for _, c := range cl.List {
				if v, ok := a.info.Implicits[c].(*types.Var); ok && isString(v.Type()) {
					a.owner[v], a.decl[v] = s, c
					a.oddDef(v, "a type switch")
				}
			}
		}
	}
}

func (a *goStrAnalysis) oddDef(v *types.Var, how string) {
	a.raise(v, kindValid)
	if a.odd[v] == "" {
		a.odd[v] = how
	}
}

// check finds the GoStr expressions, and refuses the uses step 1 does not
// translate.
func (a *goStrAnalysis) check(p *GoStrPlan) {
	for v := range p.Vars {
		if how := a.odd[v]; how != "" {
			p.problems[a.decl[v]] = "a string variable defined by " + how + " that also holds bytes that may not be valid UTF-8 (RFC 0024, step 2)"
		}
	}
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		if typ.Params != nil {
			for _, field := range typ.Params.List {
				for _, name := range field.Names {
					v, _ := a.info.Defs[name].(*types.Var)
					if !p.Vars[v] {
						continue
					}
					if d, ok := fn.(*ast.FuncDecl); !ok || d.Recv != nil {
						p.problems[name] = "a parameter of a method or a function literal that takes a string that may not be valid UTF-8 (RFC 0024, step 2)"
					}
				}
			}
		}
		if typ.Results != nil {
			for _, field := range typ.Results.List {
				for _, name := range field.Names {
					if v, _ := a.info.Defs[name].(*types.Var); p.Vars[v] {
						p.problems[name] = "a string that may not be valid UTF-8 returned from a function (RFC 0024, step 2)"
					}
				}
			}
		}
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
			e, ok := n.(ast.Expr)
			if !ok || a.info.Types[e].Type == nil || !isString(a.info.Types[e].Type) || a.info.Types[e].Value != nil {
				return true
			}
			if _, ok := e.(*ast.ParenExpr); ok || a.kind(e) != kindBytes {
				return true
			}
			p.Exprs[e] = true
			switch x := e.(type) {
			case *ast.SliceExpr:
				p.Seeds[x] = true
			case *ast.CallExpr:
				if a.byteConversion(x) {
					p.Seeds[x] = true
				}
			case *ast.Ident:
				if v := a.strVar(x); v != nil && a.owner[v] != fn && a.owner[v] != nil {
					p.problems[x] = "a string that may not be valid UTF-8 captured by a function literal (RFC 0024, step 2)"
					return true
				}
			}
			if msg := a.useProblem(stack); msg != "" {
				p.problems[e] = msg
			}
			return true
		})
	})
}

// useProblem says what is refused of the use of the bytes value on top of
// stack, or "".
func (a *goStrAnalysis) useProblem(stack []ast.Node) string {
	e := stack[len(stack)-1].(ast.Expr)
	i := len(stack) - 2
	for {
		if _, ok := stack[i].(*ast.ParenExpr); !ok {
			break
		}
		e, i = stack[i].(ast.Expr), i-1
	}
	const other = "a string that may not be valid UTF-8 (RFC 0024), used other than stored in a local variable, passed to a function of the program, measured, indexed, sliced, compared or printed by fmt.Println, is not supported in patina mode yet (step 2)"
	switch parent := stack[i].(type) {
	case *ast.AssignStmt:
		if parent.Tok == token.ADD_ASSIGN {
			return "a string that may not be valid UTF-8 concatenated (RFC 0024, step 2)"
		}
		for j, l := range parent.Lhs {
			if l == e {
				return "" // stored into: its own flows
			}
			if parent.Rhs[j] == e && a.strVar(l) != nil {
				return ""
			}
		}
	case *ast.ValueSpec:
		return ""
	case *ast.IndexExpr:
		if parent.X == e {
			return ""
		}
	case *ast.SliceExpr:
		if parent.X == e {
			return ""
		}
	case *ast.BinaryExpr:
		switch parent.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			return ""
		case token.ADD:
			return "a string that may not be valid UTF-8 concatenated (RFC 0024, step 2)"
		}
	case *ast.ReturnStmt:
		return "a string that may not be valid UTF-8 returned from a function (RFC 0024, step 2)"
	case *ast.CallExpr:
		return a.argProblem(parent, e, stack[:i], other)
	}
	return other
}

func (a *goStrAnalysis) argProblem(c *ast.CallExpr, e ast.Expr, outer []ast.Node, other string) string {
	if id, ok := ast.Unparen(c.Fun).(*ast.Ident); ok {
		if b, ok := a.info.Uses[id].(*types.Builtin); ok && b.Name() == "len" {
			return ""
		}
	}
	if sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr); ok {
		if f, ok := a.info.Uses[sel.Sel].(*types.Func); ok && f.Pkg() != nil && f.Pkg().Path() == "fmt" && f.Name() == "Println" {
			return ""
		}
	}
	sig, ok := (&goSliceAnalysis{pkg: a.pkg, info: a.info}).programCall(c)
	if !ok {
		return other
	}
	switch outer[len(outer)-1].(type) {
	case *ast.GoStmt, *ast.DeferStmt:
		return "a string that may not be valid UTF-8 passed to a goroutine or a deferred call (RFC 0024, step 2)"
	}
	for i, arg := range c.Args {
		if arg == e && i < sig.Params().Len() && !(sig.Variadic() && i >= sig.Params().Len()-1) {
			return ""
		}
	}
	return other
}

func (c *checker) checkGoStrs() {
	p := GoStrs(c.pkg)
	var nodes []ast.Node
	for n := range p.problems {
		nodes = append(nodes, n)
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Pos() < nodes[j].Pos() })
	for _, n := range nodes {
		c.unsupported(n, p.problems[n])
	}
}
