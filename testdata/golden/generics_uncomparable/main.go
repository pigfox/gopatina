package main

import "fmt"

func Index[T comparable](s []T, x T) int {
	for i, v := range s {
		if v == x {
			return i
		}
	}
	return -1
}

// comparable with an interface type argument (RFC 0022): == of two
// interface values with different dynamic types is false, and of two with
// the same incomparable dynamic type, []int here, panics as in Go.
func main() {
	fmt.Println(Index([]any{1, []int{2}}, any(3)))
	fmt.Println(Index([]any{1, []int{2}}, any([]int{2})))
}
