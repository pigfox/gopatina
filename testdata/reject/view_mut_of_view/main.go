package main

import "fmt"

// A view of a view written through: step 3 writes through a view of the
// slice itself.
func main() {
	s := []int{1, 2, 3}
	t := s[:3]
	u := t[1:]
	u[0] = 9
	fmt.Println(cap(u), cap(s))
}
