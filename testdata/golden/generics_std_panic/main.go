// slices.Max of an empty slice panics as Go's does (RFC 0022, step 3).
package main

import (
	"fmt"
	"slices"
)

func main() {
	fmt.Println(slices.Max([]int{2, 8, 4}))
	var none []int
	fmt.Println(slices.Max(none))
}
