package main

import "fmt"

// A view outliving the owner of its array.
func tail() []int {
	s := []int{1, 2, 3}
	t := s[1:]
	return t
}

func main() {
	u := tail()
	fmt.Println(len(u), cap(u))
}
