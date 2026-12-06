// Slice and array elements, and map keys and values, that may hold
// strings that are not valid UTF-8 (RFC 0024, the containers' second
// run): the elements are rt::GoStr, stored by literals, assignments and
// append, read, ranged over, looked up and printed as their bytes.
package main

import "fmt"

// shelf keeps names that may not be valid UTF-8 in a slice field.
type shelf struct {
	names []string
	n     int
}

// collect returns the cuts of a word of multibyte characters at each
// byte offset: most of them are not valid UTF-8.
func collect(w string) []string {
	var out []string
	for i := 0; i <= len(w); i++ {
		out = append(out, w[:i])
	}
	return out
}

// total measures every element.
func total(xs []string) int {
	n := 0
	for _, x := range xs {
		n += len(x)
	}
	return n
}

// longest returns the longest element, the first of equals.
func longest(xs []string) string {
	best := ""
	for i := range xs {
		if len(xs[i]) > len(best) {
			best = xs[i]
		}
	}
	return best
}

func main() {
	b := []byte{'a', 0xff, 0xc3, 'z'}
	cuts := collect("héé")
	fmt.Println(len(cuts), total(cuts))
	for i, c := range cuts {
		fmt.Printf("%d %q %x\n", i, c, c)
	}
	fmt.Printf("%q\n", longest(cuts))

	// A literal, an assignment, += and append.
	mid := []byte{0xff, 0xc3}
	tail := []byte{0xc3, 'z'}
	xs := []string{string(b), "plain", string(mid)}
	xs[1] = string(tail)
	xs[2] += "!"
	xs = append(xs, string([]byte{0xe2, 0x82}), "é")
	for _, x := range xs {
		fmt.Printf("%q %d\n", x, len(x))
	}
	fmt.Println(xs[0] == string(b), xs[1] < xs[0], xs[3][1:], xs[0][1])
	ys := make([]string, 2)
	n := copy(ys, xs)
	fmt.Printf("%d %q %q\n", n, ys[0], ys[1])

	// An array, and an array in a struct's slice.
	var arr [3]string
	arr[0] = string(mid)
	arr[2] = "end"
	for i := range arr {
		fmt.Printf("%q ", arr[i])
	}
	fmt.Println()
	s := shelf{names: []string{cuts[1], cuts[2]}, n: 2}
	s.names = append(s.names, xs[0])
	fmt.Println(len(s.names), s.n, total(s.names))

	// Map keys and values.
	counts := map[string]int{}
	for _, c := range cuts {
		counts[c]++
	}
	counts[string(b)] = 7
	fmt.Println(len(counts), counts["h"], counts[string(b)], counts["none"])
	if n, ok := counts[cuts[2]]; ok {
		fmt.Println("found", n)
	}
	delete(counts, string(b))
	_, ok := counts[string(b)]
	fmt.Println(ok, len(counts))
	keys := 0
	for k, v := range counts {
		keys += len(k) * v
	}
	fmt.Println(keys)

	byLen := map[int]string{}
	for _, c := range cuts {
		byLen[len(c)] = c
	}
	for i := 0; i < len(cuts); i++ {
		v, ok := byLen[i]
		fmt.Printf("%d %q %v\n", i, v, ok)
	}
	fmt.Printf("%q\n", byLen[99])
}
