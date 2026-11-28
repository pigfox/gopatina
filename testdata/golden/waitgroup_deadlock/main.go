// Command waitgroup_deadlock waits for a goroutine nobody started (RFC
// 0002, decision 6): Wait is asleep with nothing to wake it, so the program
// prints "fatal error: all goroutines are asleep - deadlock!" and exits
// with status 2, as Go does.
package main

import (
	"fmt"
	"sync"
)

func main() {
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		fmt.Println("one of two")
	}()
	wg.Wait()
	fmt.Println("never")
}
