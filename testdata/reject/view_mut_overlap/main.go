package main

import "fmt"

// A view written through while another view of the same array is still
// used.
func main() {
	s := []int{1, 2, 3}
	t := s[:2]
	w := s[1:3]
	w[0] = 5
	fmt.Println(t, cap(w))
}
