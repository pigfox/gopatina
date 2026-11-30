package main

import "fmt"

// keep keeps its argument in its result, which a slice expression would
// share with its slice.
func keep(xs []int) [][]int { return [][]int{xs} }

func main() {
	s := make([]int, 3, 5)
	kept := keep(s[1:2])
	fmt.Println(len(kept), cap(s))
}
