package mono

import (
	"strings"
	"testing"
)

// TestShims checks the standard library's generic functions (step 3):
// each instance written out as its standard-library source, from
// ordinary code and from generic code, inferred and explicit.
func TestShims(t *testing.T) {
	src := `package main

import (
	"cmp"
	"errors"
	"slices"
)

type E struct{}

func (E) Error() string { return "e" }

// In generic code: inferred, explicit, and a method of error, which is no
// package's.
func Has[T comparable](s []T, x T, err error) bool {
	_ = err.Error()
	return slices.Contains(s, x) || slices.Index[[]T, T](s, x) > 0
}

func main() {
	s := []int{3, 1}
	_ = slices.Index(s, 1)
	slices.Reverse(s)
	_ = slices.Max(s) + slices.Min(s)
	_ = cmp.Compare(1.5, 2)
	_, _ = errors.AsType[E](nil)
	_ = Has([]string{"a"}, "a", nil)
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	got := names(exp)
	for _, s := range []string{"slices.Index[[]int, int]=slices_Index_slice_int_int", "slices.Reverse[[]int, int]=slices_Reverse_slice_int_int", "slices.Max[[]int, int]=slices_Max_slice_int_int", "slices.Min[[]int, int]=slices_Min_slice_int_int", "cmp.Compare[float64]=cmp_Compare_float64", "errors.AsType[E]=errors_AsType_E", "slices.Contains[[]string, string]=slices_Contains_slice_string_string", "slices.Index[[]string, string]=slices_Index_slice_string_string"} {
		if !strings.Contains(got, s) {
			t.Errorf("names do not contain %s:\n%s", s, got)
		}
	}
	inst := string(exp.Srcs[exp.File])
	for _, s := range []string{"import \"errors\"", "ok := errors.As(err, &target)", "panic(\"slices.Max: empty list\")", "return slices_Contains_slice_string_string/*line", "slices_Index_slice_string_string/*line"} {
		if !strings.Contains(inst, s) {
			t.Errorf("the instances file does not contain %q:\n%s", s, inst)
		}
	}
}

// TestShimsRefused checks the instances of standard-library functions
// that are refused: floats for slices.Max, and a type argument declared
// inside a function, from generic code.
func TestShimsRefused(t *testing.T) {
	for _, tt := range []struct{ src, want string }{
		{"package main\nimport \"slices\"\nfunc main() { _ = slices.Max([]float64{1}) }\n", "slices.Max of floats (Go's NaN and signed zeros; RFC 0022, step 3)"},
		{"package main\nimport \"slices\"\nfunc W[T any](x T) {\n\ttype l struct{ v int }\n\t_ = slices.Index([]l{}, l{})\n}\nfunc main() { W(1) }\n", "a type argument declared inside a function, l (RFC 0022)"},
	} {
		fset, fs, info, pkg, srcs := checked(t, map[string]string{"main.go": tt.src})
		_, refusals := Expand(fset, fs, info, pkg, srcs, false)
		if len(refusals) == 0 || refusals[0].What != tt.want {
			t.Errorf("refusals = %v, want %q", refusals, tt.want)
		}
	}
}
