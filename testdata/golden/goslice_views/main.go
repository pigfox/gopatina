// Views of a slice's array (RFC 0021, step 2): a slice expression kept in
// a second variable while the first is still used reads the same array,
// with a window of its own whose capacity reaches the array's end.
package main

import "fmt"

func printSlice(name string, x []int) {
	fmt.Printf("%s len=%d cap=%d %v\n", name, len(x), cap(x), x)
}

// sum reads a view through a parameter that takes views.
func sum(x []int) int {
	total := 0
	for _, v := range x {
		total += v
	}
	return total
}

// middle takes a view, or a GoSlice lent as one.
func middle(x []int) []int {
	fmt.Println("middle of", x, "cap", cap(x))
	return nil
}

func describe(label string, w []string) {
	if w == nil {
		fmt.Println(label, "nil")
		return
	}
	fmt.Println(label, len(w), cap(w), w)
}

func main() {
	// The Go Tour's making-slices.
	a := make([]int, 5)
	printSlice("a", a)
	b := make([]int, 0, 5)
	printSlice("b", b)
	c := b[:2]
	printSlice("c", c)
	d := c[2:5]
	printSlice("d", d)

	// Views of a literal, with each bound left out, and read element by
	// element.
	primes := []int{2, 3, 5, 7, 11, 13}
	head := primes[:3]
	tail := primes[3:]
	all := primes[:]
	mid := primes[1:4]
	printSlice("head", head)
	printSlice("tail", tail)
	printSlice("all", all)
	printSlice("mid", mid)
	fmt.Println(head[0], tail[len(tail)-1], sum(mid), sum(primes))

	// A view of a view reaches past its length, up to the array's end.
	wide := mid[:cap(mid)]
	printSlice("wide", wide)

	// The owner changes once its views are no longer used.
	primes[0] = 1
	primes = append(primes, 17)
	printSlice("primes", primes)

	// A view declared in a loop is a new view each iteration, so the
	// owner may change after its last use there.
	counts := make([]int, 4, 6)
	for i := 0; i < 3; i++ {
		v := counts[i:]
		fmt.Println(i, len(v), cap(v), v)
		counts[i] = i + 10
	}
	printSlice("counts", counts)

	// A view of a nil slice is nil.
	var none []string
	empty := none[:0]
	describe("none", none)
	describe("empty", empty)
	fmt.Println(empty == nil, nil != empty)
	words := []string{"go", "rust", "zig"}
	some := words[1:]
	describe("some", some)

	// Views passed down a call.
	x := []int{4, 5, 6, 7}
	y := x[1:3]
	middle(y)
	middle(x)
	for i, v := range y {
		fmt.Println("y", i, v)
	}
}
