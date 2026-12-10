package subset

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"sort"
	"strings"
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
// A string field of a struct type the program declares has the largest
// kind of the values stored in it, by assignment or in a composite
// literal, as a local does (the containers, first run): a GoStr field is
// an rt::GoStr in the struct. A value holding one may not become an
// interface value (fmt prints those through rt::Show, which holds valid
// strings), nor be a library's exported type or a struct a sync.Mutex
// guards.
//
// A package-level string variable is a place too, its kind the largest of
// the values its initializer and any assignment store in it, and the
// package-level initializers are walked as function bodies are (the
// containers' third run, gostrglobals.go).
//
// A function's result has the largest kind its return statements give it,
// and a call of a function of the program has its result's kind; in a
// multi-value assignment or return from such a call, each variable takes
// its result's kind (step 2). fmt.Sprint, Sprintf and Sprintln of a bytes
// operand are bytes.
//
// Step 1 translates a bytes value used only as follows, and refuses any
// other use by name: stored in a local variable (declared, defined or
// assigned), passed to a parameter of a function of the program called
// directly, measured with len, indexed, sliced, compared (==, !=, <, <=,
// >, >=) and printed by fmt.Println. Step 2 adds concatenation (+, +=),
// range, []byte(s), returning one from a function of the program, and
// fmt's Print, Sprint and Fprint families with %v, %s, %q, %x and %X.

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
	// it one, for -explain; WhyVar the result it took, for a value of a
	// multi-value call (step 2).
	Why    map[*types.Var]ast.Expr
	WhyVar map[*types.Var]*types.Var
	// Params are the parameters among the program's string variables,
	// and Results the results, each with its function's name (step 2).
	Params  map[*types.Var]bool
	Results map[*types.Var]string
	// Elems are the element and key places that hold GoStrs, and
	// Containers their types (the containers' second run).
	Elems      map[*types.Var]bool
	Containers []*GoStrContainer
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
	a := &goStrAnalysis{pkg: pkg, info: pkg.Info, kinds: map[*types.Var]strKind{}, owner: map[*types.Var]ast.Node{}, decl: map[*types.Var]ast.Node{}, fieldOf: map[*types.Var]*ast.TypeSpec{}, odd: map[*types.Var]string{}, synth: map[*types.Var]*strContainer{}, global: map[*types.Var]bool{}}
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
	// fieldOf is the type declaration of each string field of a struct
	// type the program declares.
	fieldOf map[*types.Var]*ast.TypeSpec
	// odd says how a variable is defined other than by an assignment, a
	// declaration or a direct call, which a GoStr cannot be.
	odd map[*types.Var]string
	// flows are the values stored in each variable, and tuples those of
	// multi-value calls, whose types must match (step 2).
	flows, tuples []strFlow
	// containers are the string containers' places, synth the places
	// themselves, and binds the variables a range or a map lookup defines
	// from them (the containers' second run).
	containers []*strContainer
	synth      map[*types.Var]*strContainer
	binds      []strFlow
	// global are the program's package-level string variables (the
	// containers' third run).
	global map[*types.Var]bool
}

type strFlow struct {
	v *types.Var
	e ast.Expr
	// res is set for a value that is a result of a call, or of a return
	// of one, in a multi-value assignment: v takes res's kind.
	res *types.Var
	// cat is set for v += e: v's own value is part of the new one.
	cat bool
}

func (a *goStrAnalysis) eachFunc(f func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt)) {
	(&goSliceAnalysis{pkg: a.pkg}).eachFunc(f)
}

// strVar returns the local string variable, parameter or package-level
// string variable e names, or nil.
func (a *goStrAnalysis) strVar(e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	v, ok := a.info.Uses[id].(*types.Var)
	if !ok {
		v, ok = a.info.Defs[id].(*types.Var)
	}
	if !ok || (a.owner[v] == nil && !a.global[v]) || v.Name() == "_" {
		return nil
	}
	return v
}

// strField returns the string field e selects, x.f of a struct type the
// program declares, or nil.
func (a *goStrAnalysis) strField(e ast.Expr) *types.Var {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return nil
	}
	s := a.info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return nil
	}
	v := s.Obj().(*types.Var)
	if a.fieldOf[v] == nil {
		return nil
	}
	return v
}

// place returns the local or package-level string variable, the field or
// the element place e names, or nil.
func (a *goStrAnalysis) place(e ast.Expr) *types.Var {
	if v := a.strVar(e); v != nil {
		return v
	}
	if v := a.globalSel(e); v != nil {
		return v // pkg.V
	}
	if v := a.strField(e); v != nil {
		return v
	}
	return a.elemPlace(e)
}

// fields records the string fields of the struct types the program
// declares.
func (a *goStrAnalysis) fields() {
	for _, file := range a.pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			ts, ok := n.(*ast.TypeSpec)
			if !ok {
				return true
			}
			st, ok := ts.Type.(*ast.StructType)
			if !ok {
				return true
			}
			for _, f := range st.Fields.List {
				for _, name := range f.Names {
					if v, ok := a.info.Defs[name].(*types.Var); ok && isString(v.Type()) {
						a.fieldOf[v], a.decl[v] = ts, name
					}
				}
			}
			return true
		})
	}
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
	case *ast.SelectorExpr:
		if v := a.strField(x); v != nil {
			return a.kinds[v]
		}
		if v := a.globalSel(x); v != nil {
			return a.kinds[v] // pkg.V
		}
	case *ast.IndexExpr:
		if IsOSArgs(a.info, x.X) {
			return kindBytes // os.Args[i], a seed (decision 2)
		}
		if v := a.elemPlace(x); v != nil {
			return a.kinds[v] // the containers' second run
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
		if sig, ok := a.programSig(x); ok && sig.Results().Len() == 1 && a.owner[sig.Results().At(0)] != nil {
			return a.kinds[sig.Results().At(0)] // step 2
		}
		if name := fmtFunc(a.info, x); name == "Sprint" || name == "Sprintf" || name == "Sprintln" {
			k := kindValid
			for _, arg := range x.Args {
				if isString(a.info.Types[arg].Type) && a.info.Types[arg].Value == nil {
					k = max(k, a.kind(arg))
				}
			}
			return k
		}
	case *ast.BinaryExpr:
		if x.Op == token.ADD {
			return max(a.kind(x.X), a.kind(x.Y))
		}
	}
	return kindValid
}

// programSig returns the signature of the function of the program e calls.
func (a *goStrAnalysis) programSig(e *ast.CallExpr) (*types.Signature, bool) {
	return (&goSliceAnalysis{pkg: a.pkg, info: a.info}).programCall(e)
}

// fmtFunc returns the name of the fmt function e calls, or "".
func fmtFunc(info *types.Info, e *ast.CallExpr) string {
	sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	f, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok || f.Pkg() == nil || f.Pkg().Path() != "fmt" {
		return ""
	}
	return f.Name()
}

// byteConversion reports whether e is string(b) of a []byte.
func (a *goStrAnalysis) byteConversion(e *ast.CallExpr) bool {
	return a.info.Types[e.Fun].IsType() && len(e.Args) == 1 && isString(a.info.Types[e].Type) && isByteSlice(a.info.Types[e.Args[0]].Type)
}

func (a *goStrAnalysis) run() *GoStrPlan {
	p := &GoStrPlan{Vars: map[*types.Var]bool{}, Exprs: map[ast.Expr]bool{}, Seeds: map[ast.Expr]bool{}, Why: map[*types.Var]ast.Expr{}, WhyVar: map[*types.Var]*types.Var{}, Params: map[*types.Var]bool{}, Results: map[*types.Var]string{}, Elems: map[*types.Var]bool{}, problems: map[ast.Node]string{}}
	indirect := a.indirectFuncs()
	a.fields()
	a.globals()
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
		for _, v := range a.resultsOf(fn) {
			if isString(v.Type()) {
				a.owner[v], p.Results[v] = fn, funcName(fn)
				if a.decl[v] == nil {
					a.decl[v] = typ.Results
				}
			}
		}
	})
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		results := a.resultsOf(fn)
		ast.Inspect(body, func(n ast.Node) bool {
			if lit, ok := n.(*ast.FuncLit); ok && lit != fn {
				return false
			}
			a.flowsOf(n, results)
			return true
		})
	})
	a.globalFlows()
	for changed := true; changed; {
		changed = false
		for _, f := range a.flows {
			k := a.kind(f.e)
			if f.res != nil {
				k = a.kinds[f.res]
			}
			if f.cat {
				k = max(k, a.kinds[f.v])
			}
			if a.raise(f.v, k) {
				changed = true
				if k == kindBytes {
					p.Why[f.v], p.WhyVar[f.v] = f.e, f.res
				}
			}
		}
	}
	for v, k := range a.kinds {
		if k == kindBytes && a.synth[v] == nil {
			p.Vars[v] = true
		}
	}
	a.containerPlan(p)
	a.check(p, indirect)
	return p
}

// funcName names function fn, a declaration or a literal.
func funcName(fn ast.Node) string {
	if d, ok := fn.(*ast.FuncDecl); ok {
		return d.Name.Name
	}
	return "a function literal"
}

// resultsOf returns the results of function fn, a declaration or literal.
func (a *goStrAnalysis) resultsOf(fn ast.Node) []*types.Var {
	var sig *types.Signature
	switch f := fn.(type) {
	case *ast.FuncDecl:
		sig = a.info.Defs[f.Name].(*types.Func).Signature()
	case *ast.FuncLit:
		sig = a.info.Types[f].Type.(*types.Signature)
	}
	var out []*types.Var
	for i := 0; i < sig.Results().Len(); i++ {
		out = append(out, sig.Results().At(i))
	}
	return out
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
	for _, field := range typ.Params.List {
		for _, name := range field.Names {
			v, ok := a.info.Defs[name].(*types.Var)
			if !ok || !isString(v.Type()) {
				continue
			}
			p.Params[v] = true
			if open {
				a.kinds[v] = kindValid
			}
		}
	}
}

// flowsOf records the values node n stores in local string variables, and
// in results, the function's.
func (a *goStrAnalysis) flowsOf(n ast.Node, results []*types.Var) {
	a.containerFlows(n)
	switch s := n.(type) {
	case *ast.ReturnStmt:
		if len(s.Results) == len(results) {
			for i, r := range s.Results {
				if isString(results[i].Type()) {
					a.flows = append(a.flows, strFlow{v: results[i], e: r})
				}
			}
			return
		}
		if len(s.Results) == 1 {
			a.tupleFlows(results, s.Results[0], "a return of a call")
		}
	case *ast.AssignStmt:
		if len(s.Lhs) == len(s.Rhs) {
			for i, l := range s.Lhs {
				if v := a.place(l); v != nil {
					a.flows = append(a.flows, strFlow{v: v, e: s.Rhs[i], cat: s.Tok == token.ADD_ASSIGN})
				}
			}
			return
		}
		var lhs []*types.Var
		for _, l := range s.Lhs {
			lhs = append(lhs, a.place(l))
		}
		a.tupleFlows(lhs, s.Rhs[0], "a multi-value assignment")
	case *ast.ValueSpec:
		for i, name := range s.Names {
			v := a.strVar(name)
			switch {
			case v == nil:
			case len(s.Values) == len(s.Names):
				a.flows = append(a.flows, strFlow{v: v, e: s.Values[i]})
			}
		}
		if len(s.Values) == 1 && len(s.Names) > 1 {
			var lhs []*types.Var
			for _, name := range s.Names {
				lhs = append(lhs, a.strVar(name))
			}
			a.tupleFlows(lhs, s.Values[0], "a multi-value declaration")
		}
	case *ast.RangeStmt:
		if a.rangeFlows(s) {
			return // over a string container
		}
		for _, e := range []ast.Expr{s.Key, s.Value} {
			if v := a.strVar(e); v != nil {
				a.oddDef(v, "a range")
			}
		}
	case *ast.UnaryExpr:
		if v := a.place(s.X); v != nil && s.Op == token.AND {
			a.oddDef(v, "a pointer to it")
			if a.synth[v] != nil && a.decl[v] == nil {
				a.decl[v] = s // an element's place has no declaration
			}
		}
	case *ast.CompositeLit:
		for f, e := range a.litFields(s) {
			a.flows = append(a.flows, strFlow{v: f, e: e})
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

// tupleFlows records the values of a multi-value call stored in vars,
// which are nil where not a local string variable. A call of a function of
// the program gives each its result; any other call is a definition by
// how.
func (a *goStrAnalysis) tupleFlows(vars []*types.Var, rhs ast.Expr, how string) {
	if a.lookupFlow(vars, rhs) {
		return // v, ok := m[k]
	}
	c, _ := ast.Unparen(rhs).(*ast.CallExpr)
	sig, ok := (*types.Signature)(nil), false
	if c != nil {
		sig, ok = a.programSig(c)
	}
	for i, v := range vars {
		switch {
		case v == nil:
		case ok && a.owner[sig.Results().At(i)] != nil:
			a.flows = append(a.flows, strFlow{v: v, e: rhs, res: sig.Results().At(i)})
			a.tuples = append(a.tuples, strFlow{v: v, e: rhs, res: sig.Results().At(i)})
		default:
			a.oddDef(v, how)
			if a.synth[v] != nil && a.decl[v] == nil {
				a.decl[v] = rhs // an element's place has no declaration
			}
		}
	}
}

// litFields returns the string fields of the program's struct types that
// composite literal lit sets, with their values.
func (a *goStrAnalysis) litFields(lit *ast.CompositeLit) map[*types.Var]ast.Expr {
	out := map[*types.Var]ast.Expr{}
	u, ok := a.info.Types[lit].Type.Underlying().(*types.Struct)
	if !ok {
		return out
	}
	for i, el := range lit.Elts {
		f, val := u.Field(min(i, u.NumFields()-1)), el
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			f, _ = a.info.Uses[kv.Key.(*ast.Ident)].(*types.Var)
			val = kv.Value
		}
		if a.fieldOf[f] != nil {
			out[f] = val
		}
	}
	return out
}

// setsField reports whether e is the value of a string field of the
// program's struct types in composite literal lit.
func (a *goStrAnalysis) setsField(lit *ast.CompositeLit, e ast.Expr) bool {
	for _, v := range a.litFields(lit) {
		if v == e {
			return true
		}
	}
	return false
}

func (a *goStrAnalysis) oddDef(v *types.Var, how string) {
	a.raise(v, kindValid)
	if a.odd[v] == "" {
		a.odd[v] = how
	}
}

// check finds the GoStr expressions, and refuses the uses step 1 does not
// translate.
func (a *goStrAnalysis) check(p *GoStrPlan, indirect map[*types.Func]bool) {
	for v := range p.Vars {
		if how := a.odd[v]; how != "" {
			p.problems[a.decl[v]] = "a string variable defined by " + how + " that also holds bytes that may not be valid UTF-8 (RFC 0024)"
		}
	}
	for f := range a.fieldOf {
		if !p.Vars[f] {
			continue
		}
		ts := a.fieldOf[f]
		obj := a.info.Defs[ts.Name].(*types.TypeName)
		switch {
		case a.pkg.Types.Name() != "main" && obj.Exported():
			p.problems[a.decl[f]] = "a field of a library's exported type that holds a string that may not be valid UTF-8 (RFC 0024)"
		case MutexField(obj.Type()) != nil:
			p.problems[a.decl[f]] = "a field of a struct a sync.Mutex guards that holds a string that may not be valid UTF-8 (RFC 0024)"
		}
	}
	a.ifaceProblems(p)
	a.containerProblems(p)
	for _, f := range a.tuples {
		if (p.Vars[f.v] || p.Elems[f.v]) != p.Vars[f.res] {
			p.problems[f.e] = "a multi-value call whose string result is stored where a string that may not be valid UTF-8 is not, or the other way (RFC 0024)"
		}
	}
	a.eachFunc(func(fn ast.Node, typ *ast.FuncType, body *ast.BlockStmt) {
		open := true
		if d, ok := fn.(*ast.FuncDecl); ok {
			open = d.Recv != nil || indirect[a.info.Defs[d.Name].(*types.Func)]
		}
		for _, field := range typ.Params.List {
			for _, name := range field.Names {
				if v, _ := a.info.Defs[name].(*types.Var); p.Vars[v] && open {
					p.problems[name] = "a parameter of a method, a function literal, a function used as a value or a library's function that takes a string that may not be valid UTF-8 (RFC 0024)"
				}
			}
		}
		for _, v := range a.resultsOf(fn) {
			if p.Vars[v] && open {
				p.problems[a.decl[v]] = "a method, a function literal, a function used as a value or a library's function that returns a string that may not be valid UTF-8 (RFC 0024)"
			}
		}
		a.checkExprs(p, body, fn)
	})
	a.eachGlobalSpec(func(s *ast.ValueSpec) { a.checkExprs(p, s, nil) })
}

// checkExprs finds the GoStr expressions in root, the body of function fn
// or a package-level var spec, and refuses the uses the runs so far do not
// translate. A function literal in it is checked as its own function.
func (a *goStrAnalysis) checkExprs(p *GoStrPlan, root, fn ast.Node) {
	var stack []ast.Node
	ast.Inspect(root, func(n ast.Node) bool {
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
		case *ast.IndexExpr:
			if IsOSArgs(a.info, x.X) {
				p.Seeds[x] = true
			}
		}
		if msg := a.useProblem(stack); msg != "" {
			p.problems[e] = msg
		}
		return true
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
	const other = "a string that may not be valid UTF-8 (RFC 0024), used other than stored in a local variable, passed to or returned from a function of the program, measured, indexed, sliced, concatenated, compared, ranged over, converted to []byte or printed by fmt,"
	switch parent := stack[i].(type) {
	case *ast.AssignStmt:
		for j, l := range parent.Lhs {
			if l == e && parent.Tok == token.ADD_ASSIGN && a.mapElem(e) {
				return containerMapCat // m[k] += s
			}
			if l == e {
				return "" // stored into: its own flows
			}
			if j < len(parent.Rhs) && parent.Rhs[j] == e && a.place(l) != nil {
				return ""
			}
		}
	case *ast.RangeStmt:
		return "" // its X: the uses of a GoStr are its own
	case *ast.KeyValueExpr:
		if lit, ok := stack[i-1].(*ast.CompositeLit); ok && parent.Value == e && a.setsField(lit, e) {
			return "" // T{f: s}
		}
		if lit, ok := stack[i-1].(*ast.CompositeLit); ok && a.container(a.info.Types[lit].Type) != nil {
			return "" // []string{i: s}, map[string]T{s: v}
		}
	case *ast.CompositeLit:
		if a.setsField(parent, e) || a.container(a.info.Types[parent].Type) != nil {
			return "" // T{s}, []string{s}
		}
	case *ast.ReturnStmt:
		return ""
	case *ast.ValueSpec:
		return ""
	case *ast.IndexExpr:
		if parent.X == e {
			return ""
		}
		if c := a.container(a.info.Types[parent.X].Type); c != nil && c.isMap() && c.key != nil {
			return "" // m[s]
		}
	case *ast.SliceExpr:
		if parent.X == e {
			return ""
		}
	case *ast.BinaryExpr:
		switch parent.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ, token.ADD:
			return ""
		}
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
	if tv := a.info.Types[c.Fun]; tv.IsType() && isByteSlice(tv.Type) {
		return "" // []byte(s)
	}
	switch a.builtin(c) {
	case "append":
		if c.Args[0] != e && !c.Ellipsis.IsValid() {
			return "" // append(xs, s)
		}
	case "delete":
		return "" // delete(m, s)
	}
	if name := fmtFunc(a.info, c); name != "" {
		return a.fmtProblem(c, name, e, other)
	}
	if IsReadFile(a.info, c) {
		return "" // os.ReadFile(name): its bytes name the file
	}
	sig, ok := (&goSliceAnalysis{pkg: a.pkg, info: a.info}).programCall(c)
	if !ok {
		return other
	}
	switch outer[len(outer)-1].(type) {
	case *ast.GoStmt, *ast.DeferStmt:
		return "a string that may not be valid UTF-8 passed to a goroutine or a deferred call (RFC 0024)"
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

// fmtProblem checks a string that may not be valid UTF-8 printed by fmt
// function name: an operand of Print, Sprint or Fprint, or their ln and f
// forms, with %v, %s, %q, %x or %X and no flag, width or precision.
func (a *goStrAnalysis) fmtProblem(c *ast.CallExpr, name string, e ast.Expr, other string) string {
	base := name
	if strings.HasPrefix(name, "Sprint") || strings.HasPrefix(name, "Fprint") {
		base = "P" + name[2:]
	}
	if base != "Print" && base != "Println" && base != "Printf" {
		return other
	}
	args := c.Args
	if strings.HasPrefix(name, "F") {
		args = args[1:]
	}
	if base != "Printf" {
		return ""
	}
	verbs, _ := ParseFormat(constant.StringVal(a.info.Types[args[0]].Value))
	k := 1
	for _, v := range verbs {
		if v.Verb == 0 || v.Verb == '%' {
			continue
		}
		if k < len(args) && args[k] == e {
			if strings.ContainsRune("vsqxX", v.Verb) && v.Width < 0 && v.Prec < 0 && !v.Minus && !v.Plus && !v.Zero && !v.Space && !v.Sharp {
				return ""
			}
			return "a string that may not be valid UTF-8 printed with " + v.Spec + " (RFC 0024 takes %v, %s, %q, %x and %X without flags, width or precision)"
		}
		k++
	}
	return other
}

// holdsGoStr reports whether a value of type t holds a GoStr field: a
// struct with one, or a pointer, slice, array, map or struct of such.
func holdsGoStr(p *GoStrPlan, t types.Type, seen map[types.Type]bool) bool {
	if seen[t] {
		return false
	}
	seen[t] = true
	switch u := t.Underlying().(type) {
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if p.Vars[u.Field(i)] || holdsGoStr(p, u.Field(i).Type(), seen) {
				return true
			}
		}
	case *types.Pointer:
		return holdsGoStr(p, u.Elem(), seen)
	case *types.Slice:
		return holdsGoStr(p, u.Elem(), seen)
	case *types.Array:
		return holdsGoStr(p, u.Elem(), seen)
	case *types.Map:
		return holdsGoStr(p, u.Key(), seen) || holdsGoStr(p, u.Elem(), seen)
	}
	return false
}

// ifaceProblems refuses each value holding a GoStr field that becomes an
// interface value: passed to an interface parameter (fmt's operands among
// them), converted, assigned, returned or put in a literal as one.
func (a *goStrAnalysis) ifaceProblems(p *GoStrPlan) {
	holds := map[types.Type]bool{}
	for f := range a.fieldOf {
		if p.Vars[f] {
			holds[a.info.Defs[a.fieldOf[f].Name].(*types.TypeName).Type()] = true
		}
	}
	if len(holds) == 0 && len(p.Containers) == 0 {
		return
	}
	check := func(e ast.Expr, to types.Type) {
		if to == nil || !types.IsInterface(to) {
			return
		}
		t := a.info.Types[e].Type
		switch {
		case t == nil:
		case holdsGoStr(p, t, map[types.Type]bool{}):
			p.problems[e] = "a value holding a string that may not be valid UTF-8 (in a field) made an interface value, which fmt prints through strings that must be valid (RFC 0024)"
		case holdsContainer(p, t, map[types.Type]bool{}):
			p.problems[e] = "a value holding a string that may not be valid UTF-8 (in an element or a map key) made an interface value, which fmt prints through strings that must be valid (RFC 0024)"
		}
	}
	for _, file := range a.pkg.Files {
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.CallExpr:
				if tv := a.info.Types[x.Fun]; tv.IsType() {
					check(x.Args[0], tv.Type)
					return true
				}
				// A call of a named func type has one underneath. A builtin's
				// call with a constant result records none (go/types gives it
				// the invalid type), and takes no interface value.
				sig, ok := a.info.Types[x.Fun].Type.Underlying().(*types.Signature)
				if !ok {
					return true
				}
				for i, arg := range x.Args {
					if i == 0 && IsSortSlice(a.info, x) {
						continue // sorted where it is, never an interface value (sortslice.go)
					}
					var to types.Type
					switch {
					case sig.Variadic() && i >= sig.Params().Len()-1 && !x.Ellipsis.IsValid():
						to = sig.Params().At(sig.Params().Len() - 1).Type().(*types.Slice).Elem()
					case i < sig.Params().Len():
						to = sig.Params().At(i).Type()
					}
					check(arg, to)
				}
			case *ast.AssignStmt:
				if len(x.Lhs) == len(x.Rhs) {
					for i, l := range x.Lhs {
						check(x.Rhs[i], a.info.Types[l].Type)
					}
				}
			case *ast.ValueSpec:
				if x.Type != nil && len(x.Values) == len(x.Names) {
					for _, v := range x.Values {
						check(v, a.info.Types[x.Type].Type)
					}
				}
			case *ast.CompositeLit:
				t := a.info.Types[x].Type.Underlying()
				for i, el := range x.Elts {
					val, to := el, types.Type(nil)
					if kv, ok := el.(*ast.KeyValueExpr); ok {
						val = kv.Value
					}
					switch u := t.(type) {
					case *types.Slice:
						to = u.Elem()
					case *types.Array:
						to = u.Elem()
					case *types.Map:
						to = u.Elem()
					case *types.Struct:
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							to = a.info.Uses[kv.Key.(*ast.Ident)].Type()
						} else {
							to = u.Field(i).Type()
						}
					}
					check(val, to)
				}
			case *ast.FuncDecl:
				a.returnsIface(x.Type, x.Body, check)
			case *ast.FuncLit:
				a.returnsIface(x.Type, x.Body, check)
			}
			return true
		})
	}
}

// returnsIface checks the values a function's returns make its results.
func (a *goStrAnalysis) returnsIface(typ *ast.FuncType, body *ast.BlockStmt, check func(ast.Expr, types.Type)) {
	if body == nil || typ.Results == nil {
		return
	}
	var results []types.Type
	for _, f := range typ.Results.List {
		for range max(1, len(f.Names)) {
			results = append(results, a.info.Types[f.Type].Type)
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		if _, ok := n.(*ast.FuncLit); ok {
			return false
		}
		if r, ok := n.(*ast.ReturnStmt); ok && len(r.Results) == len(results) {
			for i, e := range r.Results {
				check(e, results[i])
			}
		}
		return true
	})
}
