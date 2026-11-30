package main

import (
	"fmt"
	"slices"
)

// slices.Max of floats: Go's max takes a NaN and orders -0 below +0,
// which patina mode does not write yet.
func main() {
	fmt.Println(slices.Max([]float64{1.5, -2}))
}
