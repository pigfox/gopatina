package main

import "fmt"

func show(done chan bool, t []int) {
	fmt.Println(cap(t), t)
	done <- true
}

// A view passed to a goroutine.
func main() {
	s := []int{1, 2, 3}
	t := s[:2]
	done := make(chan bool)
	go show(done, t)
	<-done
}
