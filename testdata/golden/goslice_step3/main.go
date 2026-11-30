// Three-index slices and views written through (RFC 0021, step 3).
package main

import "fmt"

func show(name string, x []int) {
	fmt.Println(name, len(x), cap(x), x)
}

func main() {
	s := make([]int, 4, 8)
	for i := range s {
		s[i] = i + 1
	}
	show("s", s)

	// A three-index view: its capacity ends at max.
	t := s[1:3:5]
	show("t", t)
	u := t[0:1:2]
	show("u", u)

	// Written through while s is not used: the writes are s's array's.
	w := s[1:3]
	w[0] = 20
	w[1]++
	for i := range w {
		w[i] *= 2
	}
	show("w", w)
	show("s", s)

	// A three-index reslice into itself: an append past the new capacity
	// reallocates, so the old array past max is not overwritten.
	s = s[0:2:3]
	show("s", s)
	s = append(s, 7)
	show("s", s)
	s = append(s, 8)
	show("s", s)

	// A view written through, with three indexes.
	v := s[1:2:2]
	v[0] = 99
	show("v", v)
	show("s", s)

	// A slice written only through a view: it is still borrowed mutably.
	q := []int{1, 2}
	m := q[:1]
	m[0] = 7
	fmt.Println(q, cap(q))

	var none []int
	z := none[0:0:0]
	fmt.Println(z == nil, len(z), cap(z))

	k := 9
	s = s[0:1:k] // panics: slice bounds out of range [::9] with capacity 6
}
