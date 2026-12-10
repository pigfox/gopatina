// A closure bound by := and only called may use slices and maps of its
// function, and a variable the function also uses between two calls is
// taken in and handed back at each call (RFC 0018): v = f(v).
package main

import "fmt"

func main() {
	// A word counter: buf is reset by flush and filled between its calls;
	// counts and total are only borrowed.
	data := []byte("the cat saw the dog; the dog saw 2 cats")
	counts := make(map[string]int)
	total := 0
	buf := make([]byte, 0, 16)
	flush := func() {
		if len(buf) > 0 {
			counts[string(buf)]++
			total++
			buf = buf[:0]
		}
	}
	for _, c := range data {
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			buf = append(buf, c)
		} else {
			flush()
		}
	}
	flush()
	fmt.Println(counts["the"], counts["dog"], counts["2"], len(counts), total)

	// A number taken in, with a parameter.
	n := 1
	bump := func(k int) { n += k }
	for i := 0; i < 5; i++ {
		n *= 2
		bump(i)
	}
	fmt.Println(n)

	// Two taken in; the last call hands back only the one read after it.
	lo, hi := 0, 0
	widen := func() {
		lo--
		hi++
	}
	for i := 0; i < 3; i++ {
		widen()
		lo *= 2
		hi += lo
	}
	widen()
	fmt.Println(lo)

	// One taken in, one borrowed, the last call hands back nothing.
	a, b := 1, 1
	step := func() { a, b = b, a+b }
	for i := 0; i < 8; i++ {
		step()
		fmt.Print(a, " ")
	}
	step()
	fmt.Println(b)

	// Called alone in a loop: each round takes z in again.
	z := 0
	inc := func() { z += 3 }
	inc()
	z *= 2
	for i := 0; i < 2; i++ {
		inc()
	}
	fmt.Println(z)

	// Slices and maps only borrowed: read, written through, deleted from.
	xs := []int{4, 5, 6}
	sum := func() int {
		t := 0
		for _, x := range xs {
			t += x
		}
		return t
	}
	marks := make([]bool, 4)
	mark := func(i int) { marks[i] = true }
	mark(1)
	mark(3)
	ages := map[string]int{"ann": 3, "bob": 4}
	forget := func(k string) { delete(ages, k) }
	forget("ann")
	fmt.Println(sum(), marks, len(ages), ages["bob"])
}
