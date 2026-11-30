// Uses of a string that may not be valid UTF-8 that RFC 0024's step 1
// does not translate yet, each refused by name.
package main

import "fmt"

type box struct{ s string }

func (b box) has(s string) bool { return len(s) > 0 }

func cut(s string) string {
	return s[1:]
}

func conv(b []byte) string { return string(b) }

func named() (r string) {
	r = string([]byte{0xff})
	return
}

func main() {
	b := []byte{'a', 0xff}
	s := string(b)
	fmt.Println(s + "!")
	s += "?"
	fmt.Printf("%s\n", s)
	x := box{s: s}
	fmt.Println(x.has(s), cut("ab"), named(), conv(b))
	f := func() int { return len(s) }
	fmt.Println(f())
	for _, w := range []string{"a"} {
		w = string(b)
		fmt.Println(len(w))
	}
	done := make(chan bool)
	go show(s, done)
	<-done
}

func show(s string, done chan bool) {
	fmt.Println(len(s))
	done <- true
}
