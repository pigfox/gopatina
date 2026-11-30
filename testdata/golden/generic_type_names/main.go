// Go's names for instances of generic types (RFC 0022, step 2): %T and a
// failed type assertion print main.Pair[string,int], as Go does, not the
// name patina mode gives the instance.
package main

import "fmt"

type Pair[K comparable, V any] struct {
	Key K
	Val V
}

type Box[T any] struct{ V T }

func main() {
	var p any = Pair[string, int]{"a", 1}
	var b any = Box[Pair[string, int]]{}
	var bp any = &Box[[]int]{}
	fmt.Printf("%T %T %T\n", p, b, bp)
	bb := Box[bool]{}
	fmt.Println(fmt.Sprintf("%T", bb))
	_, ok := p.(Box[int])
	fmt.Println(ok)
	_ = b.(Pair[int, int]) // panics: interface conversion: interface {} is main.Box[main.Pair[string,int]], not main.Pair[int,int]
}
