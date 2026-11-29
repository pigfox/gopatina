package subset

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"strings"
	"sync"

	"github.com/pigfox/gopatina/internal/load"
)

// sync.Mutex owning the fields it guards (RFC 0002, step 3b, decision 5).
// A struct type with one sync.Mutex field, type c struct { mu sync.Mutex;
// n int }, is a guarded struct: its other fields are the mutex's, and in
// Rust the type is rt::Mutex<CFields>, a handle a clone of which is the
// same value, as goroutines share a Go struct through a pointer. Every
// access to a guarded field is between c.mu.Lock() and c.mu.Unlock() in one
// block, or after c.mu.Lock() with defer c.mu.Unlock() in a function's
// body: a guard, held for exactly the statements Go holds the lock for.
//
// The one exception (the coordinator's amendment to decision 5,
// 2026-11-28): in main, after a wg.Wait() whose WaitGroup counted every
// goroutine the program starts, and with no go statement after it, no
// other goroutine can be live, so a guarded field may be used without the
// lock; the statement that uses it takes the lock for itself.

// IsMutex reports whether t is sync.Mutex.
func IsMutex(t types.Type) bool {
	n, ok := types.Unalias(t).(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "sync" && n.Obj().Name() == "Mutex"
}

// MutexField returns the sync.Mutex field of t when t is a guarded struct
// type, or a pointer to one, or nil.
func MutexField(t types.Type) *types.Var {
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := types.Unalias(t).(*types.Named)
	if !ok {
		return nil
	}
	st, ok := n.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	var mu *types.Var
	for i := 0; i < st.NumFields(); i++ {
		if IsMutex(st.Field(i).Type()) {
			if mu != nil {
				return nil // two mutexes: which guards what is not known (refused)
			}
			mu = st.Field(i)
		}
	}
	return mu
}

// Guarded reports whether t is a guarded struct type (not a pointer).
func Guarded(t types.Type) bool {
	_, isPtr := types.Unalias(t).(*types.Pointer)
	return !isPtr && MutexField(t) != nil
}

// A Guard is one variable's held mutex.
type Guard struct {
	Var   *types.Var // the guarded struct: a local variable or a method's receiver
	Mutex *types.Var // its sync.Mutex field
	Mut   bool       // a guarded field is changed while it is held
}

// GuardPlan is where pkg holds each guard.
type GuardPlan struct {
	Locks    map[*ast.ExprStmt]*Guard     // c.mu.Lock(): the guard is taken
	Unlocks  map[*ast.ExprStmt]*Guard     // c.mu.Unlock(): it is dropped
	Deferred map[*ast.DeferStmt]bool      // defer c.mu.Unlock(): it is held to the end of the function
	Access   map[*ast.SelectorExpr]*Guard // c.n, through the guard held
	Around   map[ast.Stmt][]*Guard        // a statement of main after its last Wait, locked whole (the amendment)
	problems []guardProblem
}

type guardProblem struct {
	n    ast.Node
	what string
}

var (
	guardMu    sync.Mutex
	guardCache = map[*load.Package]*GuardPlan{}
)

// Guards returns pkg's guard plan.
func Guards(pkg *load.Package) *GuardPlan {
	guardMu.Lock()
	defer guardMu.Unlock()
	if p, ok := guardCache[pkg]; ok {
		return p
	}
	p := &GuardPlan{
		Locks:    map[*ast.ExprStmt]*Guard{},
		Unlocks:  map[*ast.ExprStmt]*Guard{},
		Deferred: map[*ast.DeferStmt]bool{},
		Access:   map[*ast.SelectorExpr]*Guard{},
		Around:   map[ast.Stmt][]*Guard{},
	}
	a := &guardAnalysis{info: pkg.Info, plan: p}
	if a.anyGuarded(pkg) {
		a.run(pkg)
	}
	guardCache[pkg] = p
	return p
}

type guardAnalysis struct {
	info *types.Info
	plan *GuardPlan
}

func (a *guardAnalysis) refuse(n ast.Node, format string, args ...any) {
	a.plan.problems = append(a.plan.problems, guardProblem{n, fmt.Sprintf(format, args...)})
}

func (a *guardAnalysis) anyGuarded(pkg *load.Package) bool {
	for _, obj := range pkg.Info.Defs {
		if tn, ok := obj.(*types.TypeName); ok && MutexField(tn.Type()) != nil {
			return true
		}
		if v, ok := obj.(*types.Var); ok && IsMutex(v.Type()) {
			return true
		}
	}
	return false
}

// mutexCall returns the variable and method of c.mu.Lock() or
// c.mu.Unlock(), with c a variable.
func (a *guardAnalysis) mutexCall(e ast.Expr) (*types.Var, string) {
	call, ok := ast.Unparen(e).(*ast.CallExpr)
	if !ok {
		return nil, ""
	}
	sel, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	if !ok || (sel.Sel.Name != "Lock" && sel.Sel.Name != "Unlock") {
		return nil, ""
	}
	mu, ok := ast.Unparen(sel.X).(*ast.SelectorExpr)
	if !ok || !IsMutex(a.info.Types[mu].Type) {
		return nil, ""
	}
	id, _ := ast.Unparen(mu.X).(*ast.Ident)
	v, _ := a.info.Uses[id].(*types.Var) // nil unless c is a variable
	if v == nil || MutexField(v.Type()) == nil {
		return nil, ""
	}
	return v, sel.Sel.Name
}

// guardedSel returns the variable of c.n, a field of a guarded struct
// other than its mutex, and whether e is one.
func (a *guardAnalysis) guardedSel(sel *ast.SelectorExpr) (*types.Var, bool) {
	s := a.info.Selections[sel]
	if s == nil || s.Kind() != types.FieldVal {
		return nil, false
	}
	mu := MutexField(s.Recv())
	if mu == nil || s.Obj() == mu {
		return nil, false
	}
	id, _ := ast.Unparen(sel.X).(*ast.Ident)
	v, _ := a.info.Uses[id].(*types.Var) // nil unless c is a variable
	return v, true
}

func (a *guardAnalysis) run(pkg *load.Package) {
	a.types(pkg)
	for _, f := range pkg.Files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Body == nil {
				continue
			}
			a.function(fd.Body)
			ast.Inspect(fd.Body, func(n ast.Node) bool {
				if lit, ok := n.(*ast.FuncLit); ok {
					a.function(lit.Body)
				}
				return true
			})
		}
	}
	a.afterWait(pkg)
	a.uses(pkg)
}

// types checks the guarded struct types and every variable of one.
func (a *guardAnalysis) types(pkg *load.Package) {
	recvs, params := map[*types.Var]bool{}, map[*types.Var]bool{}
	for _, obj := range pkg.Info.Defs {
		if fn, ok := obj.(*types.Func); ok {
			sig := fn.Signature()
			if sig.Recv() != nil {
				recvs[sig.Recv()] = true
			}
			for _, t := range []*types.Tuple{sig.Params(), sig.Results()} {
				for i := 0; i < t.Len(); i++ {
					params[t.At(i)] = true
				}
			}
		}
	}
	for _, e := range pkg.Info.Types {
		if sig, ok := e.Type.(*types.Signature); ok {
			for _, t := range []*types.Tuple{sig.Params(), sig.Results()} {
				for i := 0; i < t.Len(); i++ {
					params[t.At(i)] = true // a function literal's
				}
			}
		}
	}
	for id, obj := range pkg.Info.Defs {
		switch obj := obj.(type) {
		case *types.TypeName:
			st, ok := obj.Type().Underlying().(*types.Struct)
			if !ok || obj.IsAlias() {
				continue
			}
			mutexes := 0
			for i := 0; i < st.NumFields(); i++ {
				if IsMutex(st.Field(i).Type()) {
					mutexes++
				}
			}
			if mutexes > 1 {
				a.refuse(id, "a struct with more than one sync.Mutex (step 3b of RFC 0002 takes one, guarding the other fields)")
				continue
			}
			if mutexes == 0 {
				continue
			}
			for i := 0; i < st.NumFields(); i++ {
				f := st.Field(i)
				if !IsMutex(f.Type()) && !guardableType(f.Type()) {
					a.refuse(id, "a field %s of type %s guarded by a sync.Mutex (step 3b of RFC 0002 takes numbers, bools, strings, slices of them, and maps)", f.Name(), f.Type())
				}
			}
			for _, m := range methodsOf(pkg, obj) {
				switch strings.ToLower(m.Name.Name) {
				case "lock", "new", "clone", "default":
					a.refuse(m.Name, "a method %s of a struct a sync.Mutex guards (the name of rt::Mutex's own; step 3b of RFC 0002)", m.Name.Name)
				}
				if _, ptr := pkg.Info.Types[m.Recv.List[0].Type].Type.(*types.Pointer); !ptr {
					a.refuse(m.Name, "a method of %s with a value receiver (a copy of its sync.Mutex; step 3b of RFC 0002)", obj.Name())
				}
			}
		case *types.Var:
			if IsMutex(obj.Type()) {
				if !obj.IsField() {
					a.refuse(id, "a sync.Mutex other than the field of a struct it guards (step 3b of RFC 0002)")
				}
				continue
			}
			if !mentionsGuarded(obj.Type()) {
				continue
			}
			switch {
			case recvs[obj]:
			case Guarded(obj.Type()) && !obj.IsField() && obj.Parent() != obj.Pkg().Scope() && !params[obj]:
				// a local variable
			default:
				a.refuse(id, "a value of type %s, a struct a sync.Mutex guards, other than a local variable or a method's receiver (step 3b of RFC 0002)", obj.Type())
			}
		}
	}
}

// guardableType reports whether t may be a guarded field's type.
func guardableType(t types.Type) bool {
	if m, ok := t.Underlying().(*types.Map); ok {
		return mapTypeProblem(m) == "" // a map field (RFC 0019, step 4)
	}
	if s, ok := t.Underlying().(*types.Slice); ok {
		t = s.Elem()
	}
	b, ok := t.Underlying().(*types.Basic)
	return ok && b.Info()&(types.IsNumeric|types.IsString|types.IsBoolean) != 0 && b.Info()&types.IsComplex == 0
}

// mentionsGuarded reports whether t is or holds a guarded struct.
func mentionsGuarded(t types.Type) bool {
	switch u := types.Unalias(t).(type) {
	case *types.Map:
		return mentionsGuarded(u.Key()) || mentionsGuarded(u.Elem())
	case interface{ Elem() types.Type }: // a pointer, slice, array or channel
		return mentionsGuarded(u.Elem())
	case *types.Named:
		return MutexField(u) != nil // its fields are checked with its type
	}
	return false
}

// methodsOf returns the method declarations of type obj.
func methodsOf(pkg *load.Package, obj *types.TypeName) []*ast.FuncDecl {
	var out []*ast.FuncDecl
	for _, f := range pkg.Files {
		for _, d := range f.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok || fd.Recv == nil {
				continue
			}
			t := pkg.Info.Types[fd.Recv.List[0].Type].Type
			if p, ok := t.(*types.Pointer); ok {
				t = p.Elem()
			}
			if n, ok := types.Unalias(t).(*types.Named); ok && n.Obj() == obj {
				out = append(out, fd)
			}
		}
	}
	return out
}

// region is the span a guard is held in, in one function's body.
type region struct {
	g          *Guard
	from, to   token.Pos
	body       *ast.BlockStmt // the function's
	unlockedBy ast.Stmt
}

// function finds the guards held in body, a function's, and checks them.
func (a *guardAnalysis) function(body *ast.BlockStmt) {
	var regions []region
	var lists [][]ast.Stmt
	inspectFunc(body, func(n ast.Node) {
		switch n := n.(type) {
		case *ast.BlockStmt:
			lists = append(lists, n.List)
		case *ast.CaseClause:
			lists = append(lists, n.Body)
		case *ast.CommClause:
			lists = append(lists, n.Body)
		}
	})
	matched := map[ast.Stmt]bool{}
	for _, list := range lists {
		for i, st := range list {
			es, ok := st.(*ast.ExprStmt)
			if !ok {
				continue
			}
			v, m := a.mutexCall(es.X)
			if v == nil || m != "Lock" {
				continue
			}
			g := &Guard{Var: v, Mutex: MutexField(v.Type())}
			found := false
			for j := i + 1; j < len(list) && !found; j++ {
				switch end := list[j].(type) {
				case *ast.ExprStmt:
					if w, m := a.mutexCall(end.X); w == v && m == "Unlock" {
						found = true
						matched[end] = true
						a.plan.Unlocks[end] = g
						regions = append(regions, region{g: g, from: es.End(), to: end.Pos(), body: body, unlockedBy: end})
						a.explicitRegion(g, list[i+1:j])
					}
				case *ast.DeferStmt:
					if w, m := a.mutexCall(end.Call); w == v && m == "Unlock" && sameList(body.List, list) {
						found = true
						matched[end] = true
						a.plan.Deferred[end] = true
						regions = append(regions, region{g: g, from: es.End(), to: body.End(), body: body})
						a.deferRegion(g, body, end)
					}
				}
			}
			if !found {
				a.refuse(es, "a %s.%s.Lock() without its Unlock later in the same block, or a defer %s.%s.Unlock() in the function's own body (step 3b of RFC 0002)", v.Name(), g.Mutex.Name(), v.Name(), g.Mutex.Name())
				continue
			}
			matched[es] = true
			a.plan.Locks[es] = g
		}
	}
	// Every other Lock and Unlock; a Lock while the same mutex is held.
	inspectFunc(body, func(n ast.Node) {
		var call ast.Expr
		var st ast.Stmt
		switch n := n.(type) {
		case *ast.ExprStmt:
			call, st = n.X, n
		case *ast.DeferStmt:
			call, st = n.Call, n
		default:
			return
		}
		v, m := a.mutexCall(call)
		if v == nil {
			return
		}
		if !matched[st] {
			a.refuse(st, "a %s.%s.%s() other than one that starts or ends a guard (step 3b of RFC 0002)", v.Name(), MutexField(v.Type()).Name(), m)
			return
		}
		if m == "Lock" {
			for _, r := range regions {
				if r.g.Var == v && r.from <= st.Pos() && st.End() <= r.to {
					a.refuse(st, "a second %s.%s.Lock() while it is held (a deadlock in Go)", v.Name(), r.g.Mutex.Name())
				}
			}
		}
	})
	// Each guarded field used where its guard is held.
	inspectFunc(body, func(n ast.Node) {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return
		}
		v, ok := a.guardedSel(sel)
		if !ok {
			return
		}
		for _, r := range regions {
			if r.g.Var == v && r.from <= sel.Pos() && sel.End() <= r.to {
				a.plan.Access[sel] = r.g
				return
			}
		}
	})
	for _, r := range regions {
		a.unseenCalls(r)
		a.changes(r.g, r.body, r.from, r.to)
	}
}

// sameList reports whether list is the function body's own statements.
func sameList(body, list []ast.Stmt) bool {
	return len(body) > 0 && len(list) > 0 && &body[0] == &list[0]
}

// inspectFunc calls f for every node of body, not entering function
// literals, whose bodies are functions of their own.
func inspectFunc(body ast.Node, f func(ast.Node)) {
	ast.Inspect(body, func(n ast.Node) bool {
		if _, lit := n.(*ast.FuncLit); lit && n != body {
			return false
		}
		if n != nil {
			f(n)
		}
		return true
	})
}

// explicitRegion checks the statements between c.mu.Lock() and
// c.mu.Unlock(): none leaves them, which in Go would leave the mutex
// locked, where the Rust guard would be dropped.
func (a *guardAnalysis) explicitRegion(g *Guard, stmts []ast.Stmt) {
	for _, st := range stmts {
		var walk func(n ast.Node, loop, brk bool)
		walk = func(n ast.Node, loop, brk bool) {
			switch n.(type) {
			case *ast.ForStmt, *ast.RangeStmt:
				loop, brk = true, true // its break and continue are its own
			case *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
				brk = true
			}
			ast.Inspect(n, func(m ast.Node) bool {
				switch m := m.(type) {
				case *ast.FuncLit:
					return false
				case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
					if m != n {
						walk(m, loop, brk)
						return false
					}
				case *ast.ReturnStmt:
					a.refuse(m, "a return while %s.%s is held, before its Unlock (Go would leave it locked; step 3b of RFC 0002)", g.Var.Name(), g.Mutex.Name())
				case *ast.BranchStmt:
					leaves := m.Label != nil || m.Tok == token.GOTO ||
						m.Tok == token.BREAK && !brk || m.Tok == token.CONTINUE && !loop
					if leaves && m.Tok != token.FALLTHROUGH {
						a.refuse(m, "a %s that leaves the statements %s.%s is held for (Go would leave it locked; step 3b of RFC 0002)", m.Tok, g.Var.Name(), g.Mutex.Name())
					}
				}
				return true
			})
		}
		walk(st, false, false)
	}
}

// deferRegion checks a function holding a guard to its end: no call
// deferred after the Unlock, which Go would run before unlocking, where
// the Rust guard is dropped first.
func (a *guardAnalysis) deferRegion(g *Guard, body *ast.BlockStmt, unlock *ast.DeferStmt) {
	inspectFunc(body, func(n ast.Node) {
		if d, ok := n.(*ast.DeferStmt); ok && d.Pos() > unlock.Pos() {
			a.refuse(d, "a call deferred after defer %s.%s.Unlock() (Go runs it before unlocking; step 3b of RFC 0002)", g.Var.Name(), g.Mutex.Name())
		}
	})
}

// unseenCalls refuses, while a guard is held, a call the checker cannot
// see into: a function value or an interface's method, which could Lock
// the same mutex.
func (a *guardAnalysis) unseenCalls(r region) {
	inspectFunc(r.body, func(n ast.Node) {
		call, ok := n.(*ast.CallExpr)
		if !ok || call.Pos() < r.from || call.End() > r.to || a.seenCall(call) {
			return
		}
		a.refuse(call, "a call of a function value or an interface's method while %s.%s is held (a Lock in a callee the checker cannot see; step 3b of RFC 0002)", r.g.Var.Name(), r.g.Mutex.Name())
	})
}

// seenCall reports whether call's callee is known where it is written: a
// function or method of the program, a provided one, a builtin, or a
// conversion.
func (a *guardAnalysis) seenCall(call *ast.CallExpr) bool {
	fun := ast.Unparen(call.Fun)
	if tv := a.info.Types[fun]; tv.IsType() || tv.IsBuiltin() {
		return true
	}
	switch f := fun.(type) {
	case *ast.FuncLit:
		return true // its body is here, a function checked as its own
	case *ast.Ident:
		_, isFunc := a.info.Uses[f].(*types.Func)
		return isFunc
	case *ast.SelectorExpr:
		if s := a.info.Selections[f]; s != nil {
			return s.Kind() == types.MethodVal && !types.IsInterface(s.Recv())
		}
		_, isFunc := a.info.Uses[f.Sel].(*types.Func)
		return isFunc // a package's function
	}
	return false
}

// changes marks g changed when, between from and to in body, a guarded
// field of its variable is assigned, incremented, or passed to a call
// other than a print, len or cap.
func (a *guardAnalysis) changes(g *Guard, body ast.Node, from, to token.Pos) {
	root := func(e ast.Expr) {
		for {
			switch x := ast.Unparen(e).(type) {
			case *ast.IndexExpr:
				e = x.X
				continue
			case *ast.SelectorExpr:
				if v, ok := a.guardedSel(x); ok && v == g.Var {
					g.Mut = true
				}
			}
			return
		}
	}
	inspectFunc(body, func(n ast.Node) {
		if n.Pos() < from || n.End() > to {
			return
		}
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					root(l)
				}
			}
		case *ast.IncDecStmt:
			root(n.X)
		case *ast.CallExpr:
			if readOnlyCall(a.info, n) {
				return
			}
			for _, arg := range n.Args {
				root(arg)
			}
		}
	})
}

// readOnlyCall reports whether call only reads its arguments: a print,
// len, cap or append (whose result is assigned).
func readOnlyCall(info *types.Info, call *ast.CallExpr) bool {
	switch f := ast.Unparen(call.Fun).(type) {
	case *ast.Ident:
		b, ok := info.Uses[f].(*types.Builtin)
		return ok && (b.Name() == "len" || b.Name() == "cap" || b.Name() == "append")
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok {
			if pn, ok := info.Uses[id].(*types.PkgName); ok {
				return pn.Imported().Path() == "fmt"
			}
		}
	}
	return false
}

// afterWait finds, in main, the statements after a wg.Wait() that waits
// for every goroutine the program starts, with none started after it:
// there a guarded field is used without the lock (the amendment).
func (a *guardAnalysis) afterWait(pkg *load.Package) {
	main, _ := pkg.Types.Scope().Lookup("main").(*types.Func)
	for _, f := range pkg.Files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && main != nil && pkg.Info.Defs[fd.Name] == main {
				a.afterWaitIn(pkg, fd.Body)
			}
		}
	}
}

// afterWaitIn finds them in body, main's.
func (a *guardAnalysis) afterWaitIn(pkg *load.Package, body *ast.BlockStmt) {
	wait := -1
	var wg *types.Var
	for i, st := range body.List {
		if es, ok := st.(*ast.ExprStmt); ok {
			if call, ok := ast.Unparen(es.X).(*ast.CallExpr); ok && WaitGroupCall(pkg.Info, call) == "Wait" {
				if v := a.receiverVar(call); v != nil {
					wait, wg = i, v
				}
			}
		}
	}
	if wait < 0 || !a.allCounted(pkg, wg, body.List[wait]) {
		return
	}
	for _, st := range body.List[wait+1:] {
		var gs []*Guard
		byVar := map[*types.Var]*Guard{}
		inspectFunc(st, func(n ast.Node) {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return
			}
			v, ok := a.guardedSel(sel)
			if !ok || v == nil || a.plan.Access[sel] != nil {
				return
			}
			g := byVar[v]
			if g == nil {
				g = &Guard{Var: v, Mutex: MutexField(v.Type())}
				byVar[v] = g
				gs = append(gs, g)
			}
			a.plan.Access[sel] = g
		})
		if len(gs) == 0 {
			continue
		}
		a.plan.Around[st] = gs
		for _, g := range gs {
			a.changes(g, st, st.Pos(), st.End())
		}
		// The statement holds the lock while it runs: a call that could
		// Lock it, or a Lock of its own, would wait for itself.
		inspectFunc(st, func(n ast.Node) {
			switch n := n.(type) {
			case *ast.CallExpr:
				if !a.providedCall(n) {
					a.refuse(n, "a call of a function of the program in a statement that uses a field a sync.Mutex guards without its lock (step 3b of RFC 0002)")
				}
			case *ast.BlockStmt, *ast.IfStmt, *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.SelectStmt, *ast.TypeSwitchStmt:
				a.refuse(n, "a compound statement that uses a field a sync.Mutex guards without its lock (step 3b of RFC 0002 takes a simple statement)")
			}
		})
	}
}

// providedCall reports whether call is of a provided function, a builtin
// or a conversion: none can Lock a mutex of the program.
func (a *guardAnalysis) providedCall(call *ast.CallExpr) bool {
	fun := ast.Unparen(call.Fun)
	if tv := a.info.Types[fun]; tv.IsType() || tv.IsBuiltin() {
		return true
	}
	if sel, ok := fun.(*ast.SelectorExpr); ok {
		if id, ok := sel.X.(*ast.Ident); ok {
			_, isPkg := a.info.Uses[id].(*types.PkgName)
			return isPkg
		}
	}
	return false
}

// receiverVar returns the variable x of x.M(...).
func (a *guardAnalysis) receiverVar(call *ast.CallExpr) *types.Var {
	sel := ast.Unparen(call.Fun).(*ast.SelectorExpr)
	id, _ := ast.Unparen(sel.X).(*ast.Ident)
	v, _ := a.info.Uses[id].(*types.Var) // nil unless x is a variable
	return v
}

// allCounted reports whether wg counts every goroutine pkg starts, all
// before wait in main: each started by wg.Go, or by a go statement of a
// literal beginning with defer wg.Done(), right after wg.Add(1).
func (a *guardAnalysis) allCounted(pkg *load.Package, wg *types.Var, wait ast.Stmt) bool {
	ok := true
	for _, f := range pkg.Files {
		var lists [][]ast.Stmt
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.BlockStmt:
				lists = append(lists, n.List)
			case *ast.CaseClause:
				lists = append(lists, n.Body)
			case *ast.CommClause:
				lists = append(lists, n.Body)
			case *ast.CallExpr:
				if WaitGroupCall(pkg.Info, n) == "Go" && (a.receiverVar(n) != wg || n.Pos() > wait.Pos()) {
					ok = false
				}
			}
			return true
		})
		for _, list := range lists {
			for i, st := range list {
				g, isGo := st.(*ast.GoStmt)
				if isGo && (g.Pos() > wait.Pos() || i == 0 || !a.addOne(list[i-1], wg) || !a.donesFirst(g, wg)) {
					ok = false
				}
			}
		}
	}
	return ok
}

// addOne reports whether st is wg.Add(1).
func (a *guardAnalysis) addOne(st ast.Stmt, wg *types.Var) bool {
	es, ok := st.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := ast.Unparen(es.X).(*ast.CallExpr)
	if !ok || WaitGroupCall(a.info, call) != "Add" || a.receiverVar(call) != wg {
		return false
	}
	tv := a.info.Types[call.Args[0]]
	return tv.Value != nil && tv.Value.String() == "1"
}

// donesFirst reports whether go statement g starts a literal whose first
// statement is defer wg.Done().
func (a *guardAnalysis) donesFirst(g *ast.GoStmt, wg *types.Var) bool {
	lit, ok := ast.Unparen(g.Call.Fun).(*ast.FuncLit)
	if !ok || len(lit.Body.List) == 0 {
		return false
	}
	d, ok := lit.Body.List[0].(*ast.DeferStmt)
	return ok && WaitGroupCall(a.info, d.Call) == "Done" && a.receiverVar(d.Call) == wg
}

// uses checks that each guarded struct variable is used only through its
// fields and methods, and each guarded field only where it is guarded.
func (a *guardAnalysis) uses(pkg *load.Package) {
	fieldX := map[*ast.Ident]bool{}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok {
				if id, ok := ast.Unparen(sel.X).(*ast.Ident); ok {
					fieldX[id] = true
				}
			}
			return true
		})
	}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.Ident:
				if v, ok := pkg.Info.Uses[n].(*types.Var); ok && MutexField(v.Type()) != nil && !v.IsField() && !fieldX[n] {
					a.refuse(n, "using %s, a struct a sync.Mutex guards, other than through its fields and methods (a copy would copy the mutex; step 3b of RFC 0002)", n.Name)
				}
			case *ast.SelectorExpr:
				if s := pkg.Info.Selections[n]; s != nil && s.Kind() == types.MethodExpr || s != nil && s.Kind() == types.MethodVal && MutexField(s.Recv()) != nil && !a.called(f, n) {
					a.refuse(n, "a method value of a struct a sync.Mutex guards (step 3b of RFC 0002 calls its methods)")
				}
				if v, ok := a.guardedSel(n); ok && a.plan.Access[n] == nil {
					name := "a field"
					if v != nil {
						name = v.Name()
					}
					a.refuse(n, "using %s.%s, which a sync.Mutex guards, without holding it (between Lock and Unlock in one function: decision 5 of RFC 0002)", name, n.Sel.Name)
				}
				if s := pkg.Info.Selections[n]; s != nil && s.Kind() == types.FieldVal && IsMutex(s.Obj().Type()) && !a.mutexOperand(f, n) {
					a.refuse(n, "using the sync.Mutex %s other than by its Lock() and Unlock() (step 3b of RFC 0002)", types.ExprString(n))
				}
			case *ast.CompositeLit:
				if Guarded(pkg.Info.Types[n].Type) {
					for _, el := range n.Elts {
						kv, ok := el.(*ast.KeyValueExpr)
						if !ok {
							a.refuse(n, "a literal of a struct a sync.Mutex guards without field names (step 3b of RFC 0002)")
							break
						}
						if IsMutex(pkg.Info.Types[kv.Value].Type) {
							a.refuse(kv, "a value for a struct's sync.Mutex in its literal (step 3b of RFC 0002)")
						}
					}
				}
			}
			return true
		})
	}
}

// called reports whether method value sel, in file f, is called.
func (a *guardAnalysis) called(f *ast.File, sel *ast.SelectorExpr) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && ast.Unparen(call.Fun) == sel {
			found = true
		}
		return !found
	})
	return found
}

// mutexOperand reports whether c.mu, sel in file f, is the operand of a
// Lock or Unlock call.
func (a *guardAnalysis) mutexOperand(f *ast.File, sel *ast.SelectorExpr) bool {
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok {
			if m, ok := ast.Unparen(call.Fun).(*ast.SelectorExpr); ok && ast.Unparen(m.X) == sel && (m.Sel.Name == "Lock" || m.Sel.Name == "Unlock") {
				found = true
			}
		}
		return !found
	})
	return found
}

// checkGuards reports the guard plan's refusals.
func (c *checker) checkGuards() {
	for _, p := range Guards(c.pkg).problems {
		c.unsupported(p.n, p.what)
	}
}
