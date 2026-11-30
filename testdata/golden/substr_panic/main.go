// A string sliced past its length panics with Go's message (RFC 0023,
// step 2).
package main

import "fmt"

func main() {
	s := "abc"
	n := 5
	fmt.Println(s[1:])
	fmt.Println(s[:n])
}
