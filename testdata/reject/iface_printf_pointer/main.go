// %v of an interface value that can hold a pointer without a String or
// Error method to other than a struct: Go's fmt prints its address, which
// patina mode cannot reproduce, so it is refused as Println's operand is.
// (A pointer to a struct prints as &{...}, which patina mode prints.)
package main

import "fmt"

type Shower interface{ Show() }

type N int

func (n *N) Show() { fmt.Println(int(*n)) }

func describe(s Shower) {
	fmt.Printf("(%v, %T)\n", s, s)
}

func main() {
	n := N(3)
	describe(&n)
}
