package main

import "fmt"

// A change through a parameter that takes views (step 3b).
func zero(x []int) {
	x[0] = 0
	fmt.Println(cap(x))
}

func main() {
	s := []int{1, 2, 3}
	t := s[1:]
	zero(t)
	fmt.Println(s)
}
