// Package-level variables goroutines share (RFC 0002, step 3c): one value
// for every thread, behind a lock each read and write takes. The program
// orders its accesses with channels and a WaitGroup, as a race-free Go
// program must, so it prints the same in any schedule.
package main

import (
	"fmt"
	"sync"
)

var count int
var name = "start"
var ready bool
var scale = 3 // never changed: a plain static

// inc changes count, reached from goroutines through calls.
func inc(by int) {
	count += by * scale
}

func rename(s string) {
	name = name + "/" + s
}

// finish marks the work done and clears the count.
func finish() {
	ready = true
	count = 0
}

func main() {
	// A buffered channel of one is a lock: at most one goroutine holds
	// the token while it changes count.
	token := make(chan bool, 1)
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 100 {
				token <- true
				inc(1)
				<-token
			}
		})
	}
	wg.Wait()
	fmt.Println(count)

	// One goroutine at a time, each started after the last one is done.
	done := make(chan bool)
	for _, s := range []string{"a", "b", "c"} {
		go func() {
			rename(s)
			done <- true
		}()
		<-done
	}
	fmt.Println(name)

	go func() {
		finish()
		done <- true
	}()
	<-done
	fmt.Println(ready, count, scale) // a function literal reaches globals through calls (RFC 0018)
}
