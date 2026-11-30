package main

import "fmt"

// room observes its parameter's capacity, so it takes a GoSlice, not a
// view lent for the call.
func room(xs []int) int { return cap(xs) - len(xs) }

func main() {
	s := make([]int, 3, 5)
	fmt.Println(room(s), room(s[1:2]))
}
