package main

import "fmt"

// The owner changes in a loop that uses the view on the next iteration.
func main() {
	s := make([]int, 3, 8)
	t := s[:2]
	for i := 0; i < 3; i++ {
		fmt.Println(cap(t), t)
		s[0] = i
	}
}
