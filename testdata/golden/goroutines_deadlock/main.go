// Command goroutines_deadlock deadlocks, as Go reports it (RFC 0002,
// decision 6): every goroutine waits on a channel nobody will use, so the
// program prints "fatal error: all goroutines are asleep - deadlock!" and
// exits with status 2, after what it printed before.
package main

import "fmt"

func main() {
	ready := make(chan int)
	never := make(chan int)
	go func() {
		ready <- 1
		<-never
	}()
	fmt.Println(<-ready)
	fmt.Println(<-never)
}
