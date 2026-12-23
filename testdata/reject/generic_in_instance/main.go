package main

import "fmt"

// Find returns the first index of x in s through a goto, which patina mode
// refuses: the refusal names each instance.
func Find[T comparable](s []T, x T) int {
	found := -1
	for i, v := range s {
		if v == x {
			found = i
			goto done
		}
	}
done:
	return found
}

func main() {
	fmt.Println(Find([]int{1, 2}, 2), Find([]string{"a"}, "a"))
}
