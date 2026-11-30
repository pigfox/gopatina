package main

import (
	"fmt"

	"example.com/gi/a"
)

func double(x int) int { return 2 * x }

func main() {
	fmt.Println(a.Map([]int{1, 2}, double))
}
