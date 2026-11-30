package main

import "fmt"

// An append to a view, which Go writes into the owner's array.
func main() {
	s := make([]int, 2, 4)
	t := s[:1]
	t = append(t, 7)
	fmt.Println(s, t, cap(t))
}
