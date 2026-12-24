package load

import (
	"go/ast"
	"go/token"
	"go/types"
)

// splitReturnAppends writes each return append(v, ...) of pkg as
// v = append(v, ...) and then return v, which the subset takes (s =
// append(s, ...)): RFC 0023, step 2's "an append assigned elsewhere", the
// shape strconv's Append functions return.
//
// The two mean the same in Go only where nothing can see v between the
// append and the return, so a return is split only when v is a variable of
// the function (a local, a parameter or a named result), no function
// literal of the function uses v, v's address is never taken, and no other
// result of the return mentions v. Go evaluates the results before it
// returns, left to right; with those conditions, only the results that
// follow could see the change, and they do not mention v.
//
// The new nodes keep the return's positions: the assignment is at the
// return keyword, the call is unchanged, and the v that is returned is at
// the call's closing parenthesis, so it comes after every use the call
// makes.
func splitReturnAppends(pkg *Package) {
	for _, f := range pkg.Files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				splitInFunc(pkg.Info, fd, fd.Body)
			}
		}
	}
}

// splitInFunc splits the return appends of fn, a function declaration or
// literal, whose body is body.
func splitInFunc(info *types.Info, fn ast.Node, body *ast.BlockStmt) {
	seen := map[*types.Var]bool{} // used by a function literal, or its address taken
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			ast.Inspect(n.Body, func(m ast.Node) bool {
				if id, ok := m.(*ast.Ident); ok {
					if v, ok := info.Uses[id].(*types.Var); ok {
						seen[v] = true
					}
				}
				return true
			})
		case *ast.UnaryExpr:
			if id, ok := ast.Unparen(n.X).(*ast.Ident); ok && n.Op == token.AND {
				if v, ok := info.Uses[id].(*types.Var); ok {
					seen[v] = true
				}
			}
		}
		return true
	})
	split := func(list []ast.Stmt) []ast.Stmt {
		var out []ast.Stmt
		for _, s := range list {
			if a, r := splitReturn(info, fn, seen, s); a != nil {
				out = append(out, a, r)
				continue
			}
			out = append(out, s)
		}
		return out
	}
	ast.Inspect(body, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BlockStmt:
			n.List = split(n.List)
		case *ast.CaseClause:
			n.Body = split(n.Body)
		case *ast.CommClause:
			n.Body = split(n.Body)
		case *ast.FuncLit:
			splitInFunc(info, n, n.Body) // a function of its own
			return false
		}
		return true
	})
}

// splitReturn returns v = append(v, ...) and return v for s, a return
// append(v, ...) that may be split (splitReturnAppends), or nils.
func splitReturn(info *types.Info, fn ast.Node, seen map[*types.Var]bool, s ast.Stmt) (ast.Stmt, ast.Stmt) {
	ret, ok := s.(*ast.ReturnStmt)
	if !ok {
		return nil, nil
	}
	for i, r := range ret.Results {
		call, ok := ast.Unparen(r).(*ast.CallExpr)
		if !ok || len(call.Args) == 0 {
			continue
		}
		if fn, ok := ast.Unparen(call.Fun).(*ast.Ident); !ok || info.Uses[fn] != types.Universe.Lookup("append") {
			continue
		}
		id, ok := ast.Unparen(call.Args[0]).(*ast.Ident)
		if !ok {
			continue
		}
		v, ok := info.Uses[id].(*types.Var)
		// v is the function's own when it is declared inside it: its
		// parameters and results are declared in its signature.
		if !ok || seen[v] || v.Pos() < fn.Pos() || v.Pos() >= fn.End() || mentionsElsewhere(info, ret, i, v) {
			continue
		}
		lhs := &ast.Ident{NamePos: ret.Return, Name: id.Name}
		res := &ast.Ident{NamePos: call.Rparen, Name: id.Name}
		for _, n := range []*ast.Ident{lhs, res} {
			info.Uses[n] = v
			info.Types[n] = info.Types[id]
		}
		assign := &ast.AssignStmt{Lhs: []ast.Expr{lhs}, TokPos: ret.Return, Tok: token.ASSIGN, Rhs: []ast.Expr{call}}
		results := append([]ast.Expr(nil), ret.Results...)
		results[i] = res
		return assign, &ast.ReturnStmt{Return: ret.Return, Results: results}
	}
	return nil, nil
}

// mentionsElsewhere reports whether a result of ret other than the i-th
// uses v.
func mentionsElsewhere(info *types.Info, ret *ast.ReturnStmt, i int, v *types.Var) bool {
	found := false
	for j, r := range ret.Results {
		if j == i {
			continue
		}
		ast.Inspect(r, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && info.Uses[id] == v {
				found = true
			}
			return !found
		})
	}
	return found
}
