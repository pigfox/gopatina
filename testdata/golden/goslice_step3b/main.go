// Views of arrays, slices assigned again, copy, slices.Equal and slices
// of slices printed (RFC 0021, step 3b).
package main

import (
	"fmt"
	"slices"
)

func show(name string, x []int) {
	fmt.Println(name, len(x), cap(x), x)
}

func main() {
	// Views of an array: its elements are the backing array.
	primes := [6]int{2, 3, 5, 7, 11, 13}
	var s []int = primes[1:4]
	show("s", s)
	t := primes[2:3:5]
	show("t", t)
	fmt.Println(primes)

	// Written through: the array sees the writes.
	w := primes[:2]
	w[0] = 1
	w[1] *= 10
	fmt.Println(primes)
	w3 := primes[4:5:6]
	w3[0] = 0
	fmt.Println(cap(w3))
	fmt.Println(primes)

	// The array changes once its views are no longer used.
	primes[5] = 17
	fmt.Println(primes)

	// A slice assigned make and a literal, and a view viewed again.
	var names []string
	fmt.Println(names == nil, len(names), cap(names))
	names = make([]string, 3)
	names[0], names[1], names[2] = "a", "b", "c"
	fmt.Println(names, cap(names), names == nil)
	names = append(names, "d", "e")
	l := names[1:3]
	fmt.Println(l, cap(l))
	l = names[:4]
	fmt.Println(l, cap(l))
	l = names[2:]
	fmt.Println(l, cap(l))
	names = []string{"x", "y"}
	fmt.Println(names, cap(names))

	// copy: as many elements as both have, the count returned.
	src := []int{1, 2, 3, 4}
	dst := make([]int, 2)
	n := copy(dst, src)
	fmt.Println(n, dst)
	big := make([]int, 6)
	fmt.Println(copy(big, src), big)
	into := make([]int, 3, 8)
	part := into[1:]
	copy(part, src)
	fmt.Println(part)
	fmt.Println(into, cap(into))

	// slices.Equal.
	a := []string{"g", "h", "i"}
	b := []string{"g", "h", "i"}
	c := []string{"g", "h"}
	fmt.Println(slices.Equal(a, b), slices.Equal(a, c), slices.Equal(c, c))

	// A slice of slices, printed.
	twoD := make([][]int, 3)
	for i := range 3 {
		inner := i + 1
		twoD[i] = make([]int, inner)
		for j := range inner {
			twoD[i][j] = i + j
		}
	}
	fmt.Println("2d:", twoD)
}
