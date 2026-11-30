// Shapes clippy refuses as Rust writes them first: a loop that runs once
// is a block (never_loop), and a range whose element is only printed
// matches it by reference (unnecessary_to_owned). The near misses keep
// their loops.
package main

import "fmt"

func show(x int) int { return x * 10 }

func main() {
	// Runs once: a block.
	for {
		fmt.Println("once")
		break
	}
	// Not once: a continue, a break inside, a label, a condition.
	n := 0
	for {
		n++
		if n < 3 {
			continue
		}
		break
	}
	for {
		if n > 7 {
			break
		}
		n++
	}
	for n < 5 {
		n++
	}
	fmt.Println(n)

	// Only printed: matched by reference.
	xs := []int{1, 2, 3}
	for _, x := range xs {
		fmt.Println(x)
	}
	flags := []bool{true, false}
	for _, f := range flags {
		fmt.Printf("%v ", f)
	}
	fmt.Println()
	// Not only printed, or with an index, or of another type: copied.
	total := 0
	for _, x := range xs {
		fmt.Print(x, " ")
		total += x
	}
	for i, x := range xs {
		fmt.Println(i, x)
	}
	for _, x := range xs {
		fmt.Println(fmt.Sprint(x), show(x))
	}
	bytes := []byte{65, 66}
	for _, b := range bytes {
		fmt.Println(b)
	}
	for _, b := range bytes {
		fmt.Printf("%x %X %c %5d\n", b, b, b, b)
	}
	floats := []float64{1.5, 2}
	for _, f := range floats {
		fmt.Println(f)
	}
	fmt.Println(total)
}
