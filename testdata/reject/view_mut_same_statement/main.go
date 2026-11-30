package main

import "fmt"

// The slice used in the statement of its view's last use: the view, a
// mutable borrow, lasts to the end of that statement.
func main() {
	s := []int{1, 2, 3}
	w := s[1:]
	w[0] = 9
	fmt.Println(w, s, cap(s))
}
