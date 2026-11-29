package emit

import (
	"go/ast"
	"go/constant"
	"go/types"
	"strconv"

	"github.com/pigfox/gopatina/internal/borrow"
)

// Arrays: [N]T is a Rust [T; N], a value, copied whole by an assignment
// as Go's is (Copy for numbers and bools, cloned for strings). Its length
// is a constant; indexing and range are a slice's.

// arrayZero renders the zero value of array type a: [zero; N], or one
// made per element for strings (String is not Copy).
func (g *gen) arrayZero(a *types.Array) node {
	z := g.zero(a.Elem())
	if borrow.KindOf(a.Elem()) == borrow.Copy {
		return text("[" + z.flat() + "; " + strconv.FormatInt(a.Len(), 10) + "]")
	}
	return text("std::array::from_fn(|_| " + z.flat() + ")")
}

// arrayLit renders array literal e of type a: every element in its place,
// [...] and keyed elements (3: x) laid out, the others zero.
func (g *gen) arrayLit(e *ast.CompositeLit, a *types.Array) node {
	elems := make([]node, a.Len())
	at := int64(0)
	for _, el := range e.Elts {
		val := el
		if kv, ok := el.(*ast.KeyValueExpr); ok {
			k, _ := constant.Int64Val(g.info.Types[kv.Key].Value)
			at, val = k, kv.Value
		}
		if inner, ok := ast.Unparen(val).(*ast.CompositeLit); ok && inner.Type == nil {
			elems[at] = g.compositeOf(inner, a.Elem()) // {1, 2} inside [2][2]int{...}
		} else {
			elems[at] = g.owned(val)
		}
		at++
	}
	for i := range elems {
		if elems[i] == nil {
			elems[i] = g.zero(a.Elem())
		}
	}
	return &call{open: "[", close: "]", args: elems, array: true}
}

// seqElem returns the element type of slice or array type t.
func seqElem(t types.Type) types.Type {
	if a, ok := t.Underlying().(*types.Array); ok {
		return a.Elem()
	}
	return t.Underlying().(*types.Slice).Elem()
}
