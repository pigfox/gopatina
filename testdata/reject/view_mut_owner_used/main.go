package main

import "fmt"

// The slice is read while a view written through is still used: the view
// is a mutable borrow of its array.
func main() {
	s := []int{1, 2, 3}
	w := s[1:3]
	w[0] = 5
	fmt.Println(len(s), cap(w))
	w[1] = 6
}
