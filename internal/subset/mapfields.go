package subset

import (
	"fmt"
	"go/ast"
	"go/types"
)

// Maps in struct fields (RFC 0019, step 4): a field of a named struct may
// be a map step 1 takes, made in every literal of the struct, by make or a
// map literal, so it is never nil: a struct with a map field has no zero
// value in patina mode. The field is used as a local map is: indexed,
// ranged over, passed to delete or len, or printed, never copied or
// reassigned. Copying the struct moves it, as RFC 0017 moves a struct
// holding a slice: Go's copy would share the map.

// mapFields returns the map fields of struct type t, or nil.
func mapFields(t types.Type) []*types.Var {
	if _, named := types.Unalias(t).(*types.Named); !named {
		return nil
	}
	st, ok := t.Underlying().(*types.Struct)
	if !ok {
		return nil
	}
	var out []*types.Var
	for i := 0; i < st.NumFields(); i++ {
		if isMap(st.Field(i).Type()) {
			out = append(out, st.Field(i))
		}
	}
	return out
}

// mapFieldSel reports whether sel is x.f of a map field.
func mapFieldSel(info *types.Info, sel *ast.SelectorExpr) bool {
	s := info.Selections[sel]
	return s != nil && s.Kind() == types.FieldVal && isMap(s.Obj().Type())
}

// checkMapFields checks every use of a struct with map fields: no zero
// value, every literal makes its maps, and each map field used as step 1
// uses a local map.
func (c *checker) checkMapFields() {
	info := c.pkg.Info
	for _, f := range c.pkg.Files {
		used := map[*ast.SelectorExpr]bool{}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.IndexExpr:
				if sel, ok := ast.Unparen(n.X).(*ast.SelectorExpr); ok {
					used[sel] = true
				}
			case *ast.RangeStmt:
				if sel, ok := ast.Unparen(n.X).(*ast.SelectorExpr); ok {
					used[sel] = true // range over the map (step 3)
				}
			case *ast.CallExpr:
				if mapCallArg(info, n) {
					for _, a := range n.Args {
						if sel, ok := ast.Unparen(a).(*ast.SelectorExpr); ok {
							used[sel] = true
						}
					}
				}
			}
			return true
		})
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				if mapFieldSel(info, n) && !used[n] {
					c.unsupported(n, fmt.Sprintf("using the map field %s other than by indexing it, ranging over it, passing it to delete or len, or printing it (it would be copied; step 4 of RFC 0019)", types.ExprString(n)))
				}
			case *ast.CompositeLit:
				c.mapFieldsLit(n)
			case *ast.ValueSpec:
				if len(n.Values) == 0 {
					for _, name := range n.Names {
						if v, ok := info.Defs[name].(*types.Var); ok {
							c.zeroOfMapStruct(name, v.Type())
						}
					}
				}
			case *ast.CallExpr:
				if b, ok := info.Uses[identOf(n.Fun)].(*types.Builtin); ok && (b.Name() == "new" || b.Name() == "make" && len(n.Args) > 1) {
					c.zeroOfMapStruct(n, info.Types[n].Type)
				}
			}
			return true
		})
	}
	// A field or named result of such a struct type starts as its zero
	// value too.
	for id, obj := range info.Defs {
		v, ok := obj.(*types.Var)
		if !ok || !v.IsField() && !c.namedResult(v) {
			continue
		}
		c.zeroOfMapStruct(id, v.Type())
	}
}

// identOf returns e as an identifier, or nil.
func identOf(e ast.Expr) *ast.Ident {
	id, _ := ast.Unparen(e).(*ast.Ident)
	return id
}

// namedResult reports whether v is a function's named result.
func (c *checker) namedResult(v *types.Var) bool {
	for _, obj := range c.pkg.Info.Defs {
		if fn, ok := obj.(*types.Func); ok {
			res := fn.Signature().Results()
			for i := 0; i < res.Len(); i++ {
				if res.At(i) == v && v.Name() != "" {
					return true
				}
			}
		}
	}
	return false
}

// zeroOfMapStruct refuses, at n, a zero value of type t when t holds a
// struct with a map field by value: the map would be nil.
func (c *checker) zeroOfMapStruct(n ast.Node, t types.Type) {
	for {
		switch u := types.Unalias(t).(type) {
		case *types.Pointer:
			if _, isNew := n.(*ast.CallExpr); !isNew {
				return // a nil pointer holds no struct
			}
			t = u.Elem() // new(T)
			continue
		case *types.Slice:
			if _, isMake := n.(*ast.CallExpr); !isMake {
				return // an empty slice holds none
			}
			t = u.Elem() // make([]T, n)
			continue
		case *types.Array:
			t = u.Elem()
			continue
		}
		break
	}
	if fs := mapFields(t); len(fs) > 0 {
		c.unsupported(n, fmt.Sprintf("a zero value of %s, whose map field %s would be nil (step 4 of RFC 0019 makes it in every literal)", t, fs[0].Name()))
	}
}

// mapFieldsLit checks a literal of a struct with map fields: each made, by
// make or a map literal, and marked as a map's initialization.
func (c *checker) mapFieldsLit(lit *ast.CompositeLit) {
	t := c.pkg.Info.Types[lit].Type
	if p, ok := types.Unalias(t).(*types.Pointer); ok {
		t = p.Elem()
	}
	fs := mapFields(t)
	if len(fs) == 0 {
		return
	}
	set := map[string]ast.Expr{}
	for _, el := range lit.Elts {
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			set[kv.Key.(*ast.Ident).Name] = kv.Value
		}
	}
	for _, f := range fs {
		v, ok := set[f.Name()]
		if !ok || !makesMap(c.pkg.Info, v) {
			c.unsupported(lit, fmt.Sprintf("a literal of %s that does not make its map field %s by make or a map literal (a nil map; step 4 of RFC 0019)", t, f.Name()))
			continue
		}
	}
}

// markFieldMaps marks, in inits, the maps made for map fields in the
// struct literals of body (mapMakes).
func markFieldMaps(info *types.Info, body *ast.BlockStmt, inits map[ast.Expr]bool) {
	ast.Inspect(body, func(n ast.Node) bool {
		lit, ok := n.(*ast.CompositeLit)
		if !ok {
			return true
		}
		t := info.Types[lit].Type
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		if len(mapFields(t)) == 0 {
			return true
		}
		for _, el := range lit.Elts {
			if kv, ok := el.(*ast.KeyValueExpr); ok && isMap(info.Types[kv.Value].Type) && makesMap(info, kv.Value) {
				inits[ast.Unparen(kv.Value)] = true
			}
		}
		return true
	})
}
