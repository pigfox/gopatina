// A struct literal as a method call's receiver, too wide for one line:
// rustfmt breaks the literal and puts the call on its own line, also as
// an argument of a broken call (issue #254).
package main

import "fmt"

type B struct {
	V string
	W int
}

func (b B) Get() int { return b.W }

func (b B) Put(x int) int { return x + b.W }

func main() {
	a := B{V: "s", W: 1}.Get()
	fmt.Println(B{"s", 1}.Get(), 2, B{V: "a long string value", W: 1}.Put(3))
	y := B{V: "s", W: 1}.Put(B{V: "s", W: 2}.Get())
	fmt.Println(a, y, B{"x", 1}.Get())
}
