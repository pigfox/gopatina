// Arrays: [N]T is a value, copied whole by an assignment, a call and a
// return, as Go copies it; its length is a constant.
package main

import "fmt"

// bump changes its own copy and returns it; the caller's is unchanged.
func bump(a [3]int, by int) [3]int {
	for i := range a {
		a[i] += by
	}
	return a
}

// sum reads every element.
func sum(a [3]int) int {
	total := 0
	for _, v := range a {
		total += v
	}
	return total
}

func first(words [2]string) string {
	return words[0]
}

func main() {
	var zeros [4]int
	var names [3]string
	var flags [2]bool
	var reals [2]float64
	fmt.Println(zeros, names, flags, reals, len(zeros))

	a := [3]int{1, 2, 3}
	b := a // a copy
	b[0] = 100
	fmt.Println(a, b, a == b, a == [3]int{1, 2, 3})

	c := bump(a, 10)
	fmt.Println(a, c, sum(c))

	keyed := [...]int{5, 3: 40, 50}
	fmt.Println(keyed, len(keyed))

	var grid [2][3]int
	for i := range 2 {
		for j := range 3 {
			grid[i][j] = i*3 + j
		}
	}
	row := grid[1]
	row[0] = -1
	fmt.Println(grid, row)
	grid = [2][3]int{{9, 8, 7}, {6, 5, 4}}
	fmt.Println(grid[0][2], grid)

	words := [2]string{"go", "rust"}
	other := words
	other[1] = "patina"
	fmt.Println(first(words), words, other)
	fmt.Printf("%v %v\n", words, a)
	for i, w := range words {
		fmt.Println(i, w)
	}

	// The values are a copy taken when the loop starts: the change to
	// later elements does not reach them, as in Go.
	nums := [4]int{1, 2, 3, 4}
	for i, v := range nums {
		if i+1 < len(nums) {
			nums[i+1] = v * 10
		}
		fmt.Print(v, " ")
	}
	fmt.Println(nums)
	labels := [3]string{"a", "b", "c"}
	for i, l := range labels {
		labels[2-i] = l + "!"
	}
	fmt.Println(labels)
}
