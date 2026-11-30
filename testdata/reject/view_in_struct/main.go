package main

import "fmt"

type window struct {
	part []int
}

// A view in a returned struct.
func open() window {
	s := []int{1, 2, 3}
	t := s[:2]
	fmt.Println(cap(t))
	return window{part: t}
}

func main() {
	fmt.Println(open().part)
}
