package main

import "fmt"

// A write through the owner while a view of its array is still used.
func main() {
	s := []int{1, 2, 3, 4}
	t := s[1:3]
	s[1] = 9
	fmt.Println(len(t), cap(t), t)
}
