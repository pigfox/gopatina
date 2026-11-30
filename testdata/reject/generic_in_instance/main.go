package main

import "fmt"

// Find returns the first index of x in s through a labeled loop, which
// patina mode refuses: the refusal names each instance.
func Find[T comparable](s []T, x T) int {
	found := -1
outer:
	for i, v := range s {
		if v == x {
			found = i
			break outer
		}
	}
	return found
}

func main() {
	fmt.Println(Find([]int{1, 2}, 2), Find([]string{"a"}, "a"))
}
