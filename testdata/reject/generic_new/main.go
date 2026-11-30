package main

import "fmt"

func Zero[T any]() T {
	return *new(T)
}

// *new(T): the built-in new is refused so far.
func main() {
	fmt.Println(Zero[int](), Zero[string]())
}
