// Command select_deadlock waits in a select whose channels nobody uses
// (RFC 0002, decision 6): it is asleep, as every goroutine is, so the
// program prints Go's "fatal error: all goroutines are asleep - deadlock!"
// and exits with status 2.
package main

import "fmt"

func main() {
	a, b := make(chan int), make(chan string)
	fmt.Println("waiting")
	select {
	case n := <-a:
		fmt.Println(n)
	case s := <-b:
		fmt.Println(s)
	}
}
