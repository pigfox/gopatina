package main

import "fmt"

func Id[T any](x T) T { return x }

// A type argument declared inside a function cannot be written at package
// level, where the instance goes, when it stays inside the function: here
// its array length is a constant of the function.
func main() {
	const n = 2
	type local [n]int
	fmt.Println(len(Id(local{})))
}
