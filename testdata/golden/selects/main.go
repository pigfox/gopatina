// Command selects writes select and timers (RFC 0002, step 2): a case that
// can go is taken, one at random among several, default when none can, and
// a timer's channel, which a waiting goroutine is never asleep on (it
// fires). Everything printed is the same in any schedule: no output
// depends on which of two ready cases is taken.
package main

import (
	"fmt"
	"time"
)

func fibonacci(c, quit chan int) {
	x, y := 0, 1
	for {
		select {
		case c <- x:
			x, y = y, x+y
		case <-quit:
			fmt.Println("quit")
			return
		}
	}
}

func produce(n, base int, out chan<- int) {
	for i := 0; i < n; i++ {
		out <- base + i
	}
}

func main() {
	messages := make(chan string)
	select {
	case msg := <-messages:
		fmt.Println("received message", msg)
	default:
		fmt.Println("no message received")
	}
	msg := "hi"
	select {
	case messages <- msg:
		fmt.Println("sent message", msg)
	default:
		fmt.Println("no message sent")
	}

	ready := make(chan string, 1)
	idle := make(chan bool)
	ready <- "one"
	select {
	case s := <-ready:
		fmt.Println("received", s)
	case b := <-idle:
		fmt.Println("received", b)
	}

	c := make(chan int)
	quit := make(chan int)
	go func() {
		for i := 0; i < 10; i++ {
			fmt.Print(<-c, " ")
		}
		fmt.Println()
		quit <- 0
	}()
	fibonacci(c, quit)

	never := make(chan string)
	select {
	case s := <-never:
		fmt.Println(s)
	case <-time.After(5 * time.Millisecond):
		fmt.Println("timeout")
	}

	t := time.NewTimer(2 * time.Millisecond)
	<-t.C
	fmt.Println("timer fired", t.Stop())
	var long *time.Timer = time.NewTimer(time.Hour)
	fmt.Println("stopped", long.Stop(), long.Stop())

	tick := time.NewTimer(time.Millisecond)
	select {
	case <-tick.C:
		fmt.Println("tick")
	}
	closed := make(chan int)
	close(closed)
	select {
	case _, ok := <-closed:
		for i := 0; i < 3; i++ {
			if i == 1 {
				break // the loop's break, not the select's
			}
		}
		fmt.Println("closed", ok)
	}

	a, b := make(chan int), make(chan int)
	go produce(4, 10, a)
	go produce(3, 100, b)
	sum := 0
	for range 7 {
		select {
		case v := <-a:
			sum += v
		case v, ok := <-b:
			if ok {
				sum += v
			}
		}
	}
	fmt.Println(sum)
}
