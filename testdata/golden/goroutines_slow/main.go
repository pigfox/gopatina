// Command goroutines_slow checks that deadlock detection never fires on a
// program that is merely slow or sleeping (RFC 0002, condition 2): main
// waits on a channel while one goroutine computes for a while, another
// sleeps, and a third waits for the second.
package main

import (
	"fmt"
	"time"
)

func compute(n int, out chan<- int) {
	s := 0
	for i := 0; i < n; i++ {
		s += i % 7
	}
	out <- s
}

func main() {
	slow := make(chan int)
	go compute(30000000, slow)

	woke := make(chan string)
	relay := make(chan string)
	go func() {
		time.Sleep(50 * time.Millisecond)
		woke <- "slept"
	}()
	go func() {
		s := <-woke
		relay <- s + " and relayed"
	}()

	fmt.Println(<-slow)
	fmt.Println(<-relay)
}
