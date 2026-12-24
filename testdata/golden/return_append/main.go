package main

import "fmt"

// appendInt appends n's decimal digits to dst, as strconv.AppendInt does:
// the append is returned, and the caller assigns it back.
func appendInt(dst []byte, n int) []byte {
	if n < 0 {
		dst = append(dst, '-')
		n = -n
	}
	if n >= 10 {
		dst = appendInt(dst, n/10)
	}
	return append(dst, byte('0'+n%10))
}

// appendQuoted appends s in quotes, the bytes of a string spread with ....
func appendQuoted(dst []byte, s string) []byte {
	dst = append(dst, '"')
	dst = append(dst, s...)
	return append(dst, '"')
}

// appendAll returns the append and a count beside it.
func appendAll(dst, xs []int) ([]int, int) {
	return append(dst, xs...), len(xs)
}

// words appends to a named result.
func words(n int) (out []string) {
	for i := range n {
		out = append(out, fmt.Sprint("w", i))
	}
	return append(out, "end")
}

// pick returns an append from each case of a switch.
func pick(s []int, k int) []int {
	switch {
	case k < 0:
		return append(s, -1)
	case k == 0:
		return s
	default:
		return append(s, k, k*k)
	}
}

// Push is generic: each instance returns its own append.
func Push[T any](s []T, v T) []T {
	return append(s, v)
}

// fresh appends to a slice it makes.
func fresh(n int) []int {
	s := make([]int, 0, n)
	for i := range n {
		s = append(s, i*i)
	}
	return append(s, -1)
}

func main() {
	var b []byte
	b = appendInt(b, 4096)
	b = append(b, ' ')
	b = appendInt(b, -73)
	b = append(b, ' ')
	b = appendQuoted(b, "ferris")
	fmt.Println(string(b), len(b))

	xs, n := appendAll([]int{1}, []int{2, 3, 4})
	fmt.Println(xs, n, len(xs))

	fmt.Println(words(3))

	var s []int
	for k := -1; k <= 2; k++ {
		s = pick(s, k)
	}
	fmt.Println(s)

	fmt.Println(Push([]int{7}, 8), Push([]string{"a"}, "b"))
	f := fresh(4)
	fmt.Println(f, len(f))
}
