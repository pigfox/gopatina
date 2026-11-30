package main

import "fmt"

func Zero[T any]() T {
	var z T
	return z
}

// The zero value of a map, a nil map, which RFC 0019 refuses so far.
func main() {
	fmt.Println(len(Zero[map[string]int]()))
}
