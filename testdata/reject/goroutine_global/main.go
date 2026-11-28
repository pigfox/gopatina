// A goroutine that changes a package-level variable: patina mode keeps
// one per thread, so the goroutine would change its own copy and main would
// print 0, where Go prints 1. It is refused, naming the variable, until
// step 3 of RFC 0002 gives shared globals one static behind a lock.
package main

import "fmt"

var count int

func inc(done chan bool) {
	count++
	done <- true
}

func main() {
	done := make(chan bool)
	go inc(done)
	<-done
	fmt.Println(count)
}
