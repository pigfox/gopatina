package main

import "fmt"

func Id[T any](x T) T { return x }

// A type argument declared inside a function cannot be written at package
// level, where the instance goes.
func main() {
	type local struct{ n int }
	fmt.Println(Id(local{1}).n)
}
