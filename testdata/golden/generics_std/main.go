// The standard library's generic functions (RFC 0022, step 3): each
// instance is written out as its standard-library source.
package main

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
)

type notFound struct{ name string }

func (e notFound) Error() string { return "not found: " + e.name }

type badInput struct{ code int }

func (e *badInput) Error() string { return fmt.Sprint("bad input ", e.code) }

func find(name string) (int, error) {
	if name == "" {
		return 0, &badInput{7}
	}
	if name != "go" {
		return 0, notFound{name}
	}
	return 1, nil
}

// code returns a value other than zero with its error, which every
// caller binds to _, so none can read it.
func code(n int) (int, error) {
	if n < 0 {
		return -1, errors.New("negative")
	}
	return n, nil
}

// Has calls a standard-library generic function from generic code.
func Has[T comparable](s []T, x T) bool { return slices.Contains(s, x) }

func main() {
	ints := []int{5, 3, 9, 3}
	words := []string{"b", "a", "c"}
	fmt.Println(slices.Index(ints, 3), slices.Index(ints, 4), slices.Index[[]string, string](words, "c"))
	fmt.Println(slices.Contains(ints, 9), slices.Contains(words, "z"), Has(words, "a"), Has(ints, 1))
	fmt.Println(slices.Max(ints), slices.Min(ints), slices.Max(words), slices.Min(words))
	slices.Reverse(ints)
	slices.Reverse(words)
	fmt.Println(ints, words)

	fmt.Println(cmp.Compare(1, 2), cmp.Compare(2, 2), cmp.Compare("b", "a"))
	nan := math.NaN()
	fmt.Println(cmp.Compare(nan, 1.0), cmp.Compare(1.0, nan), cmp.Compare(nan, nan), cmp.Compare(-1.5, 2.5))

	for _, name := range []string{"go", "rust", ""} {
		_, err := find(name)
		nf, ok := errors.AsType[notFound](err)
		bi, ok2 := errors.AsType[*badInput](err)
		if ok2 {
			fmt.Println(name, ok, nf.name == "", ok2, bi.code)
			continue
		}
		fmt.Println(name, ok, nf.name, ok2)
	}
	_, cerr := code(-5)
	fmt.Println(cerr)
	var zig error = notFound{"zig"}
	wrapped := fmt.Errorf("lookup: %w", zig)
	if nf, ok := errors.AsType[notFound](wrapped); ok {
		fmt.Println("wrapped:", nf.name)
	}
}
