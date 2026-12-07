// Package-level variables that may hold strings that are not valid
// UTF-8 (RFC 0024, the containers' third run): string globals of this
// package and of another, and the elements, keys and fields of the
// slices, arrays, maps and structs package-level initializers make.
// Nothing changes most of them after initialization: each is a static.
// One a goroutine changes is one value behind a lock. (A changed one no
// goroutine reaches is a thread-local cell, as a changed String is: the
// package_vars golden covers it.)
package main

import (
	"fmt"

	"example.com/gostrglobals/tags"
)

// word is valid; its cuts at each byte offset mostly are not.
var word = "héé"

// fixed holds bytes from string(b).
var fixed = string([]byte{'a', 0xff, 0xc3, 'z'})

// cut is a slice of word that may cut a UTF-8 sequence.
var cut = word[:2]

// both concatenates two globals; made is a call's result.
var both = fixed + cut

var made = mend(word[3:], "!")

// blank is never given a value: the empty string, a String.
var blank string

// cuts, pair, seen, names and box hold GoStrs their initializers store.
var cuts = []string{word[:1], word[:2], word[:4], "ok"}

var pair = [2]string{word[1:], string([]byte{0xe2, 0x82})}

var seen = map[string]int{word[:2]: 1, word[:4]: 2, "plain": 3}

var names = map[int]string{1: word[2:], 2: "two"}

// shared is changed by a goroutine and by main.
var shared string

type tag struct {
	label string
	n     int
}

var box = tag{label: string([]byte{0xf0, 0x9f, 0x98}), n: 7}

// mend returns s with suffix after it.
func mend(s, suffix string) string {
	return s + suffix
}

// fill sets shared, then says so.
func fill(done chan bool) {
	shared = cut + string([]byte{0x80})
	done <- true
}

// total measures every element.
func total(xs []string) int {
	n := 0
	for _, x := range xs {
		n += len(x)
	}
	return n
}

func main() {
	fmt.Printf("%q %q %q %q %q\n", word, fixed, cut, both, made)
	tail := fixed[1:] + cut
	fmt.Printf("%q %v %v %d\n", tail, tail == both[1:], cut < fixed, len(both))
	fmt.Printf("%q %v\n", blank, blank == "")
	for i, r := range fixed {
		fmt.Println(i, r)
	}
	fmt.Printf("%q %x %d %d\n", tags.Fixed, tags.Fixed, tags.Size(), len(tags.Fixed))
	fmt.Println(tags.Fixed == "日本"[:4], tags.Fixed[3])
	done := make(chan bool)
	go fill(done)
	<-done
	fmt.Printf("%q %d\n", shared, len(shared))
	shared += fixed
	fmt.Printf("%q %v\n", shared, shared > cut)

	fmt.Println(len(cuts), total(cuts), cuts[1] < cuts[2])
	for _, c := range cuts {
		fmt.Printf("%q ", c)
	}
	fmt.Println()
	for i := range cuts {
		fmt.Printf("%d:%x ", i, cuts[i])
	}
	fmt.Println()
	for i, p := range pair {
		fmt.Printf("%d %q %d\n", i, p, len(p))
	}
	fmt.Println(seen[word[:2]], seen[word[:4]], seen["plain"], seen["missing"], len(seen))
	if v, ok := seen[cut]; ok {
		fmt.Println("cut is seen", v)
	}
	sum := 0
	for k, v := range seen {
		sum += len(k) * v
	}
	fmt.Println(sum)
	fmt.Printf("%q %q %q\n", names[1], names[2], names[3])
	end := box.label[1:]
	fmt.Printf("%q %d %x\n", box.label, box.n, end)
}
