package subset

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"

	"github.com/pigfox/gopatina/internal/load"
)

// os.Args and os.ReadFile. os.Args is read with len(os.Args) and
// os.Args[i]; each element is a string that may not be valid UTF-8, a seed
// of RFC 0024 (decision 2), since the arguments are whatever bytes the
// program was started with. os.ReadFile(name) is assigned to its two
// results, data, err := os.ReadFile(name); data is a []byte and err an
// *fs.PathError, "open name: no such file or directory" as Go prints it.
//
// Its error wraps a syscall.Errno, which patina mode does not model: a
// program that calls os.ReadFile may not call errors.Is, errors.As or
// errors.Unwrap, nor assert an error to an interface type, where Go would
// reach the Errno. A name that may not be valid UTF-8 makes an error whose
// text may not be either; such an error is compared with nil or printed by
// fmt.Printf or fmt.Fprintf with %v or %s, which write its bytes as they
// are, and nothing else.

// IsOSArgs reports whether e is os.Args.
func IsOSArgs(info *types.Info, e ast.Expr) bool {
	return isStdVar(info, e, "os", "Args")
}

// isStdVar reports whether e is the variable name of package path.
func isStdVar(info *types.Info, e ast.Expr, path, name string) bool {
	sel, ok := ast.Unparen(e).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	v, ok := info.Uses[sel.Sel].(*types.Var)
	return ok && v.Pkg() != nil && v.Pkg().Path() == path && v.Name() == name
}

// IsReadFile reports whether c calls os.ReadFile.
func IsReadFile(info *types.Info, c *ast.CallExpr) bool {
	sel, ok := ast.Unparen(c.Fun).(*ast.SelectorExpr)
	if !ok {
		return false
	}
	f, ok := info.Uses[sel.Sel].(*types.Func)
	return ok && f.Pkg() != nil && f.Pkg().Path() == "os" && f.Name() == "ReadFile"
}

// BytesErrs returns the error variables os.ReadFile assigns with a name
// that may not be valid UTF-8: their text may not be either.
func BytesErrs(pkg *load.Package) map[*types.Var]bool {
	errs := map[*types.Var]bool{}
	strs := GoStrs(pkg)
	for _, f := range pkg.Files {
		ast.Inspect(f, func(n ast.Node) bool {
			as, ok := n.(*ast.AssignStmt)
			if !ok || len(as.Lhs) != 2 || len(as.Rhs) != 1 {
				return true
			}
			c, ok := ast.Unparen(as.Rhs[0]).(*ast.CallExpr)
			if !ok || !IsReadFile(pkg.Info, c) || !strs.Exprs[ast.Unparen(c.Args[0])] {
				return true
			}
			if v := identVar(pkg.Info, as.Lhs[1]); v != nil {
				errs[v] = true
			}
			return true
		})
	}
	return errs
}

// identVar returns the variable identifier e defines or uses, or nil.
func identVar(info *types.Info, e ast.Expr) *types.Var {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return nil
	}
	if v, ok := info.Defs[id].(*types.Var); ok {
		return v
	}
	v, _ := info.Uses[id].(*types.Var)
	return v
}

// checkOS checks the uses of os.Args and os.ReadFile.
func (c *checker) checkOS() {
	info := c.pkg.Info
	readFile := false
	var unwraps []ast.Node
	for _, f := range c.pkg.Files {
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			switch x := n.(type) {
			case *ast.SelectorExpr:
				if IsOSArgs(info, x) {
					c.osArgsUse(x, stack)
				}
			case *ast.CallExpr:
				if IsReadFile(info, x) {
					readFile = true
					c.readFileUse(x, stack)
				}
				if name := errorsFunc(info, x); name != "" {
					unwraps = append(unwraps, x)
				}
			case *ast.TypeAssertExpr:
				if x.Type != nil && IsIface(info.Types[x.Type].Type) && !isErrorIface(info.Types[x.Type].Type) {
					unwraps = append(unwraps, x)
				}
			case *ast.TypeSwitchStmt:
				for _, cl := range x.Body.List {
					for _, e := range cl.(*ast.CaseClause).List {
						if t := info.Types[e].Type; !info.Types[e].IsNil() && IsIface(t) && !isErrorIface(t) {
							unwraps = append(unwraps, e)
						}
					}
				}
			}
			return true
		})
	}
	if readFile {
		for _, n := range unwraps {
			c.unsupported(n, "errors.Is, errors.As, errors.Unwrap or an assertion to an interface in a program that calls os.ReadFile (its *fs.PathError wraps a syscall.Errno, which patina mode does not model)")
		}
	}
	c.bytesErrUses()
	if c.pkg.Target.GOOS == "windows" && readFile {
		c.unsupported(c.pkg.Files[0].Name, "os.ReadFile on windows")
	}
}

// errorsFunc returns the name of the errors function e calls among Is, As
// and Unwrap, or "".
func errorsFunc(info *types.Info, e *ast.CallExpr) string {
	sel, ok := ast.Unparen(e.Fun).(*ast.SelectorExpr)
	if !ok {
		return ""
	}
	f, ok := info.Uses[sel.Sel].(*types.Func)
	if !ok || f.Pkg() == nil || f.Pkg().Path() != "errors" || f.Name() == "New" {
		return ""
	}
	return f.Name()
}

// isErrorIface reports whether t is the error interface.
func isErrorIface(t types.Type) bool {
	return types.Identical(t, types.Universe.Lookup("error").Type())
}

// osArgsUse checks a use of os.Args, on top of stack: len(os.Args), or
// os.Args[i] read.
func (c *checker) osArgsUse(sel *ast.SelectorExpr, stack []ast.Node) {
	if c.pkg.Target.GOOS == "windows" {
		c.unsupported(sel, "os.Args on windows")
		return
	}
	parent, i := parentOf(stack)
	switch p := parent.(type) {
	case *ast.CallExpr:
		if id, ok := ast.Unparen(p.Fun).(*ast.Ident); ok {
			if b, ok := c.pkg.Info.Uses[id].(*types.Builtin); ok && b.Name() == "len" {
				return
			}
		}
	case *ast.IndexExpr:
		if ast.Unparen(p.X) == sel && !written(p, stack[:i]) {
			return
		}
	}
	c.unsupported(sel, "os.Args other than len(os.Args) and reading os.Args[i]")
}

// parentOf returns the node above the expression on top of stack, past
// parentheses, and its index in stack.
func parentOf(stack []ast.Node) (ast.Node, int) {
	i := len(stack) - 2
	for i > 0 {
		if _, ok := stack[i].(*ast.ParenExpr); !ok {
			break
		}
		i--
	}
	return stack[i], i
}

// written reports whether e, its parent the top of outer, is assigned or
// has its address taken.
func written(e ast.Expr, outer []ast.Node) bool {
	parent, _ := parentOf(append(outer, e))
	switch p := parent.(type) {
	case *ast.AssignStmt:
		for _, l := range p.Lhs {
			if ast.Unparen(l) == e {
				return true
			}
		}
	case *ast.UnaryExpr:
		return p.Op == token.AND
	}
	return false
}

// readFileUse checks a call of os.ReadFile, on top of stack: assigned to its
// two results, of which data is not a slice whose capacity or nil-ness
// the program observes.
func (c *checker) readFileUse(call *ast.CallExpr, stack []ast.Node) {
	parent, _ := parentOf(stack)
	as, ok := parent.(*ast.AssignStmt)
	if !ok || len(as.Lhs) != 2 || len(as.Rhs) != 1 {
		c.unsupported(call, "os.ReadFile other than data, err := os.ReadFile(name) or data, err = os.ReadFile(name)")
		return
	}
	if v := identVar(c.pkg.Info, as.Lhs[0]); v != nil && GoSlices(c.pkg).Vars[v] {
		c.unsupported(as.Lhs[0], "the data of os.ReadFile in a slice whose capacity or nil-ness the program observes (RFC 0021)")
	}
}

// bytesErrUses checks each use of an error os.ReadFile made of a name that
// may not be valid UTF-8: compared with nil, or printed by fmt.Printf or
// fmt.Fprintf with %v or %s and no flag, width or precision.
func (c *checker) bytesErrUses() {
	errs := BytesErrs(c.pkg)
	if len(errs) == 0 {
		return
	}
	info := c.pkg.Info
	for _, f := range c.pkg.Files {
		var stack []ast.Node
		ast.Inspect(f, func(n ast.Node) bool {
			if n == nil {
				stack = stack[:len(stack)-1]
				return true
			}
			stack = append(stack, n)
			id, ok := n.(*ast.Ident)
			if !ok || info.Uses[id] == nil || !errs[identVar(info, id)] {
				return true
			}
			if !c.bytesErrUseOK(id, stack) {
				c.unsupported(id, "an error of os.ReadFile of a name that may not be valid UTF-8 (RFC 0024), used other than compared with nil, assigned by os.ReadFile or printed by fmt.Printf or fmt.Fprintf with %v or %s,")
			}
			return true
		})
	}
}

// bytesErrUseOK reports whether the use of a bytes error on top of stack
// is one bytesErrUses allows.
func (c *checker) bytesErrUseOK(id *ast.Ident, stack []ast.Node) bool {
	parent, _ := parentOf(stack)
	switch p := parent.(type) {
	case *ast.BinaryExpr:
		return (p.Op == token.EQL || p.Op == token.NEQ) && (c.pkg.Info.Types[p.X].IsNil() || c.pkg.Info.Types[p.Y].IsNil())
	case *ast.AssignStmt:
		if len(p.Rhs) == 1 {
			if call, ok := ast.Unparen(p.Rhs[0]).(*ast.CallExpr); ok && IsReadFile(c.pkg.Info, call) && len(p.Lhs) == 2 && ast.Unparen(p.Lhs[1]) == id {
				return true
			}
		}
	case *ast.CallExpr:
		name := fmtFunc(c.pkg.Info, p)
		if name != "Printf" && name != "Fprintf" {
			return false
		}
		args := p.Args
		if name == "Fprintf" {
			args = args[1:]
		}
		v := printfVerb(c.pkg.Info, args, id)
		return v != nil && (v.Verb == 'v' || v.Verb == 's') && v.Width < 0 && v.Prec < 0 && !v.Minus && !v.Plus && !v.Zero && !v.Space && !v.Sharp
	}
	return false
}

// printfVerb returns the verb of a Printf-style call that prints operand
// e, args being the format and its operands, or nil.
func printfVerb(info *types.Info, args []ast.Expr, e ast.Expr) *Verb {
	verbs, _ := ParseFormat(constant.StringVal(info.Types[args[0]].Value))
	k := 1
	for i := range verbs {
		if verbs[i].Verb == 0 || verbs[i].Verb == '%' {
			continue
		}
		if k < len(args) && args[k] == e {
			return &verbs[i]
		}
		k++
	}
	return nil
}
