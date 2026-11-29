package subset

import (
	"fmt"
	"go/types"
)

// Arrays: [N]T of numbers, bools, strings, or such arrays, is a Rust array
// [T; N]. Go's array is a value, copied whole by an assignment, a call or
// a return, as a Rust array of Copy elements is copied and one of strings
// is cloned; its length is a constant.

// arrayProblem names what of array type t is not supported yet, or is "".
func arrayProblem(t *types.Array) string {
	e := t.Elem()
	if a, ok := e.Underlying().(*types.Array); ok {
		return arrayProblem(a)
	}
	if b, ok := e.Underlying().(*types.Basic); ok && b.Info()&(types.IsNumeric|types.IsString|types.IsBoolean) != 0 && b.Info()&types.IsComplex == 0 {
		if _, named := types.Unalias(e).(*types.Named); !named {
			return ""
		}
	}
	return fmt.Sprintf("an array of %s (arrays hold numbers, bools, strings and arrays of them)", e)
}
