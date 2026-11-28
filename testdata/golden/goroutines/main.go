// Command goroutines writes goroutines and channels (RFC 0002, step 1):
// unbuffered and buffered channels, directions, close, range, len and cap,
// and goroutines started with a function or a literal. Everything printed
// is the same in any schedule.
package main

import (
	"fmt"
	"time"
)

func ping(pings chan<- string, msg string) {
	pings <- msg
}

func pong(pings <-chan string, pongs chan<- string) {
	msg := <-pings
	pongs <- msg
}

func fibonacci(n int, c chan int) {
	x, y := 0, 1
	for i := 0; i < n; i++ {
		c <- x
		x, y = y, x+y
	}
	close(c)
}

func worker(id int, jobs <-chan int, results chan<- int) {
	for j := range jobs {
		results <- j * 2
	}
}

func numbers(n int) chan int {
	c := make(chan int)
	go func() {
		for i := 1; i <= n; i++ {
			c <- i * i
		}
		close(c)
	}()
	return c
}

func idle() {
	time.Sleep(-1) // a negative duration returns at once
	pause := 2 * time.Millisecond
	time.Sleep(pause)
}

func signal(done chan bool) {
	time.Sleep(5 * time.Millisecond)
	done <- true
}

func main() {
	messages := make(chan string)
	go func() { messages <- "ping" }()
	msg := <-messages
	fmt.Println(msg)

	buffered := make(chan string, 2)
	buffered <- "buffered"
	buffered <- "channel"
	fmt.Println(len(buffered), cap(buffered))
	fmt.Println(<-buffered)
	fmt.Println(<-buffered)

	pings := make(chan string, 1)
	pongs := make(chan string, 1)
	ping(pings, "passed message")
	pong(pings, pongs)
	fmt.Println(<-pongs)

	c := make(chan int, 10)
	go fibonacci(cap(c), c)
	for i := range c {
		fmt.Print(i, " ")
	}
	fmt.Println()
	v, ok := <-c
	fmt.Println(v, ok)

	jobs, results := make(chan int, 5), make(chan int, 5)
	for w := 1; w <= 3; w++ {
		go worker(w, jobs, results)
	}
	for j := 1; j <= 5; j++ {
		jobs <- j
	}
	close(jobs)
	sum := 0
	for a := 1; a <= 5; a++ {
		sum += <-results
	}
	fmt.Println(sum)

	done := make(chan bool, 1)
	go signal(done)
	fmt.Println(<-done)

	greeting := "hello"
	n := 3
	echo := make(chan string)
	go func() {
		for i := 0; i < n; i++ {
			echo <- greeting
		}
		close(echo)
	}()
	count := 0
	for s := range echo {
		count += len(s)
	}
	fmt.Println(count, greeting)

	letters := make(chan int, 3)
	for _, w := range []string{"a", "bb", "ccc"} {
		go func() {
			letters <- len(w) // each goroutine has its iteration's w
		}()
	}
	total := 0
	for range 3 {
		total += <-letters
	}
	fmt.Println(total)

	go idle()
	go func() {
		time.Sleep(time.Millisecond)
	}()
	squares := 0
	for sq := range numbers(4) {
		squares += sq
	}
	_, open := <-numbers(0)
	fmt.Println(squares, open)
}
