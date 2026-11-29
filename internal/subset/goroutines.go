package subset

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"sync"

	"github.com/pigfox/gopatina/internal/load"
)

// Goroutines and channels (RFC 0002, step 1). A goroutine is an OS thread
// (decision 1); a channel is an rt::Chan, a handle of a channel the
// goroutines share, with Go's semantics (decision 2). What a goroutine uses
// moves into it (decision 3): numbers and strings are copied (a Go string
// never changes, so a copy is the same), channels share their handle, and
// nothing a goroutine uses may change afterwards in the function that
// started it, nor in the goroutine.

// isChan reports whether t is a channel type.
func isChan(t types.Type) bool {
	_, ok := t.Underlying().(*types.Chan)
	return ok
}

// chanTypeProblem names what of channel type t step 1 does not take.
func chanTypeProblem(t *types.Chan) string {
	if e := t.Elem(); !isCopyBasic(e) && !isString(e) {
		return fmt.Sprintf("a channel of %s (step 1 of RFC 0002 takes numbers, bools and strings)", e)
	}
	return ""
}

var (
	goMu    sync.Mutex
	goCache = map[*load.Package]map[*ast.FuncLit]*Closure{}
)

// Goroutines returns the function literals pkg starts as goroutines, go
// func() {...}(), each the closure it is.
func Goroutines(pkg *load.Package) map[*ast.FuncLit]*Closure {
	goMu.Lock()
	defer goMu.Unlock()
	if m, ok := goCache[pkg]; ok {
		return m
	}
	m := map[*ast.FuncLit]*Closure{}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			if g, ok := n.(*ast.GoStmt); ok {
				if lit, ok := ast.Unparen(g.Call.Fun).(*ast.FuncLit); ok {
					m[lit] = newClosure(pkg.Info, lit, nil)
				}
			}
			if call, ok := n.(*ast.CallExpr); ok && WaitGroupCall(pkg.Info, call) == "Go" {
				if lit, ok := ast.Unparen(call.Args[0]).(*ast.FuncLit); ok {
					m[lit] = newClosure(pkg.Info, lit, nil) // wg.Go (RFC 0002, step 1b)
				}
			}
			return true
		})
	}
	goCache[pkg] = m
	return m
}

// goStmt checks go f(args) and go func() {...}() at s, in the function
// whose body is body.
func (c *checker) goStmt(s *ast.GoStmt, body *ast.BlockStmt) {
	info := c.pkg.Info
	if lit, ok := ast.Unparen(s.Call.Fun).(*ast.FuncLit); ok {
		if len(s.Call.Args) > 0 {
			c.unsupported(s, "starting a function literal with arguments as a goroutine (step 1 of RFC 0002 takes go func() {...}())")
			return
		}
		c.goLiteral(lit, s, body)
		return
	}
	if sel, ok := ast.Unparen(s.Call.Fun).(*ast.SelectorExpr); ok && info.Selections[sel] != nil {
		c.goMethod(s, sel)
		return
	}
	id, ok := ast.Unparen(s.Call.Fun).(*ast.Ident)
	fn, isFunc := info.Uses[id].(*types.Func)
	if !ok || !isFunc || !c.pkg.Local[fn.Pkg()] || fn.Signature().Results().Len() > 0 {
		c.unsupported(s, "a go statement other than of a function of the program without results, or of a function literal (step 1 of RFC 0002)")
		return
	}
	if what := c.threadGlobalProblem(s.Call.Fun); what != "" {
		c.unsupported(s, what)
		return
	}
	// Go evaluates the arguments at the go statement, and the goroutine
	// gets copies: what changes afterwards does not reach it.
	for _, a := range s.Call.Args {
		if what := goArgProblem(info, a); what != "" {
			c.unsupported(a, what)
			return
		}
	}
	c.expr(s.Call)
}

// goMethod checks go x.M(args), a method of the program without results,
// of x, a local struct a sync.Mutex guards (RFC 0002, step 3b): a handle
// the goroutine gets a clone of, the same value, as Go's goroutine gets
// &x.
func (c *checker) goMethod(s *ast.GoStmt, sel *ast.SelectorExpr) {
	info := c.pkg.Info
	m, _ := info.Selections[sel].Obj().(*types.Func)
	_, isID := ast.Unparen(sel.X).(*ast.Ident)
	if info.Selections[sel].Kind() != types.MethodVal || !c.pkg.Local[m.Pkg()] || m.Signature().Results().Len() > 0 || !isID || !Guarded(info.Types[sel.X].Type) {
		c.unsupported(s, "a go statement of a method other than one of the program without results, of a local struct a sync.Mutex guards (step 3b of RFC 0002)")
		return
	}
	if what := c.threadGlobalProblem(sel.Sel); what != "" {
		c.unsupported(s, what)
		return
	}
	for _, a := range s.Call.Args {
		if what := goArgProblem(info, a); what != "" {
			c.unsupported(a, what)
			return
		}
	}
	c.expr(s.Call)
}

// goLiteral checks lit, a function literal started as a goroutine at
// (go func() {...}() or wg.Go(func() {...})), in the function whose body
// is body.
func (c *checker) goLiteral(lit *ast.FuncLit, at ast.Node, body *ast.BlockStmt) {
	info := c.pkg.Info
	cl := Goroutines(c.pkg)[lit]
	if sig := info.Types[lit].Type.(*types.Signature); sig.Params().Len() > 0 || sig.Results().Len() > 0 {
		c.unsupported(lit, "a goroutine's function literal with parameters or results (step 1 of RFC 0002)")
		return
	}
	if what := closureBodyProblem(c.pkg, cl); what != "" {
		c.unsupported(lit, what)
		return
	}
	if what := movedProblem(info, cl.Captures, cl.Writes, at, body); what != "" {
		c.unsupported(lit, what)
		return
	}
	if what := c.threadGlobalProblem(lit.Body); what != "" {
		c.unsupported(lit, what) // through a function it calls (RFC 0018, step 6)
		return
	}
	saved, savedLoops := c.inClosure, c.loops
	c.inClosure, c.loops = lit, nil
	c.block(lit.Body)
	c.inClosure, c.loops = saved, savedLoops
}

// goArgProblem checks an argument of go f(...): Go evaluates it at the go
// statement, which patina mode does for a constant, a variable, and len or
// cap of one; and its type is one a goroutine takes.
func goArgProblem(info *types.Info, a ast.Expr) string {
	t := info.Types[a].Type
	if !isCopyBasic(t) && !isString(t) && !isChan(t) {
		return fmt.Sprintf("passing a value of type %s to a goroutine (step 1 of RFC 0002 takes numbers, bools, strings and channels)", t)
	}
	if info.Types[a].Value != nil {
		return ""
	}
	switch a := ast.Unparen(a).(type) {
	case *ast.Ident:
		return ""
	case *ast.CallExpr:
		if id, ok := ast.Unparen(a.Fun).(*ast.Ident); ok && len(a.Args) == 1 {
			if b, ok := info.Uses[id].(*types.Builtin); ok && (b.Name() == "len" || b.Name() == "cap") {
				if _, isID := ast.Unparen(a.Args[0]).(*ast.Ident); isID {
					return ""
				}
			}
		}
	}
	return "an argument of a go statement other than a constant, a variable, or len or cap of one (step 1 of RFC 0002)"
}

// movedProblem checks the variables a goroutine's literal uses, vars
// (writes, those it changes): copied or shared into it at the go statement
// s, so neither the goroutine nor the function that started it may change
// one afterwards, except channels, which are shared.
func movedProblem(info *types.Info, vars []*types.Var, writes map[*types.Var]bool, s ast.Node, body *ast.BlockStmt) string {
	used := map[*types.Var]bool{}
	for _, v := range vars {
		if writes[v] && !isHandle(v.Type()) {
			return fmt.Sprintf("a goroutine that changes %s, of the function that starts it (it has its own copy; RFC 0002, decision 3)", v.Name())
		}
		used[v] = true
	}
	inLoop := false
	ast.Inspect(body, func(n ast.Node) bool {
		switch n.(type) {
		case *ast.ForStmt, *ast.RangeStmt:
			if n.Pos() <= s.Pos() && s.End() <= n.End() {
				inLoop = true
			}
		}
		return !inLoop
	})
	problem := ""
	changed := func(e ast.Expr) {
		id, ok := ast.Unparen(e).(*ast.Ident)
		if !ok || id.Pos() < s.End() && !inLoop {
			return
		}
		if v, _ := info.Uses[id].(*types.Var); used[v] && !isHandle(v.Type()) && !inLoopPost(body, s, id, v) {
			problem = fmt.Sprintf("changing %s after starting a goroutine that uses it (the goroutine has its own copy; RFC 0002, decision 3)", v.Name())
		}
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.AssignStmt:
			if n.Tok != token.DEFINE {
				for _, l := range n.Lhs {
					changed(l)
				}
			}
		case *ast.IncDecStmt:
			changed(n.X)
		case *ast.UnaryExpr:
			if n.Op == token.AND {
				changed(n.X)
			}
		case *ast.RangeStmt:
			if n.Tok == token.ASSIGN {
				changed(n.Key)
			}
		}
		return problem == ""
	})
	return problem
}

// inLoopPost reports whether id is in the post statement of a loop around
// s whose init defines id's variable v: in Go 1.22 and later each
// iteration has its own variable, and the post statement changes the next
// iteration's, so the goroutine started in one keeps its own, as Go's does.
func inLoopPost(body *ast.BlockStmt, s ast.Node, id *ast.Ident, v *types.Var) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		l, ok := n.(*ast.ForStmt)
		if !ok || l.Post == nil || l.Pos() > s.Pos() || s.End() > l.End() || id.Pos() < l.Post.Pos() || id.End() > l.Post.End() {
			return !found
		}
		if init, ok := l.Init.(*ast.AssignStmt); ok && init.Tok == token.DEFINE {
			for _, x := range init.Lhs {
				if x.(*ast.Ident).Pos() == v.Pos() {
					found = true
				}
			}
		}
		return !found
	})
	return found
}

// reachedGlobals returns the package-level variables that the code root
// reaches, through the functions and methods it calls, that patina mode
// would otherwise keep one of per thread: a changed number or string (a
// thread-local Cell, RFC 0010), or an interface value (RFC 0012), whose
// initializer would run again in each thread. Go has one of each, which
// every goroutine shares. A call of an interface method reaches every
// method of that name.
func reachedGlobals(pkg *load.Package, root ast.Node) []*types.Var {
	info := pkg.Info
	kinds := Globals(pkg)
	perThread := func(v *types.Var) bool {
		k := kinds[v]
		return k == GlobalCell || k == GlobalString || k == GlobalStatic && IsIface(v.Type())
	}
	decls := map[*types.Func]*ast.FuncDecl{}
	byName := map[string][]*ast.FuncDecl{}
	for _, f := range pkg.Files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				decls[info.Defs[fd.Name].(*types.Func)] = fd
				if fd.Recv != nil {
					byName[fd.Name.Name] = append(byName[fd.Name.Name], fd)
				}
			}
		}
	}
	seen := map[*ast.FuncDecl]bool{}
	found := map[*types.Var]bool{}
	var out []*types.Var
	var walk func(n ast.Node)
	visit := func(fd *ast.FuncDecl) {
		if !seen[fd] {
			seen[fd] = true
			walk(fd.Body)
		}
	}
	walk = func(n ast.Node) {
		ast.Inspect(n, func(m ast.Node) bool {
			id, ok := m.(*ast.Ident)
			if !ok {
				return true
			}
			if v := Global(info.Uses[id]); v != nil && perThread(v) && !found[v] {
				found[v] = true
				out = append(out, v)
			}
			fn, ok := info.Uses[id].(*types.Func)
			if !ok {
				return true
			}
			if fd := decls[fn]; fd != nil {
				visit(fd)
			} else if recv := fn.Signature().Recv(); recv != nil && IsIface(recv.Type()) {
				for _, fd := range byName[fn.Name()] {
					visit(fd)
				}
			}
			return true
		})
	}
	walk(root)
	return out
}

// threadGlobalProblem names the package-level variable a goroutine started
// at root reaches that patina mode keeps one of per thread, or is "". A
// changed number, bool or string is shared instead (step 3c,
// SharedGlobals); an interface value is still per thread.
func (c *checker) threadGlobalProblem(root ast.Node) string {
	for _, v := range reachedGlobals(c.pkg, root) {
		if Globals(c.pkg)[v] == GlobalStatic {
			return fmt.Sprintf("a goroutine that reaches the package-level variable %s, which patina mode keeps one of per thread (Go's goroutines share it; RFC 0002)", v.Name())
		}
	}
	return ""
}

var (
	sharedMu    sync.Mutex
	sharedCache = map[*load.Package]map[*types.Var]bool{}
)

// SharedGlobals returns the changed package-level numbers, bools and
// strings that a goroutine of pkg reaches (RFC 0002, step 3c): one value
// for every thread, an rt::Shared static, where the others stay
// thread-local.
func SharedGlobals(pkg *load.Package) map[*types.Var]bool {
	sharedMu.Lock()
	defer sharedMu.Unlock()
	if m, ok := sharedCache[pkg]; ok {
		return m
	}
	m := map[*types.Var]bool{}
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			var roots []ast.Node
			switch n := n.(type) {
			case *ast.GoStmt:
				roots = append(roots, n.Call.Fun) // a literal, a function or a method
			case *ast.CallExpr:
				if WaitGroupCall(pkg.Info, n) == "Go" {
					roots = append(roots, n.Args[0])
				}
			}
			for _, r := range roots {
				for _, v := range reachedGlobals(pkg, r) {
					if Globals(pkg)[v] != GlobalStatic {
						m[v] = true
					}
				}
			}
			return true
		})
	}
	sharedCache[pkg] = m
	return m
}
