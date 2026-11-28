// Command closures_calls calls functions of the program from function
// literals (RFC 0018, step 6): in goroutines started with go func() and
// wg.Go, and in local, passed, returned and recursive closures. The
// borrow checker sees each call's effects through the callee's summary, as
// in any function. Everything printed is the same in any schedule.
package main

import (
	"fmt"
	"strings"
	"sync"
)

func square(n int) int {
	return n * n
}

func work(n int, out chan<- int) {
	out <- square(n) + 1
}

func label(name string, n int) string {
	return name + ":" + strings.Repeat("*", n)
}

func apply(f func(int) int, x int) int {
	return f(x)
}

func adder(base int) func(int) int {
	return func(x int) int {
		return square(x) + base
	}
}

func main() {
	results := make(chan int, 5)
	var wg sync.WaitGroup
	for i := 1; i <= 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			work(i, results)
		}()
	}
	wg.Wait()
	close(results)
	sum := 0
	for r := range results {
		sum += r
	}
	fmt.Println(sum)

	var group sync.WaitGroup
	more := make(chan int, 3)
	for i := 10; i < 13; i++ {
		group.Go(func() {
			work(i, more)
		})
	}
	group.Wait()
	close(more)
	total := 0
	for r := range more {
		total += r
	}
	fmt.Println(total)

	name := "row"
	show := func(n int) string {
		return label(name, n)
	}
	fmt.Println(show(2), show(4))

	less := apply(func(x int) int { return square(x) - 1 }, 6)
	fmt.Println(less)
	plus := adder(100)
	fmt.Println(plus(3), plus(4))

	var count func(int) int
	count = func(n int) int {
		if n == 0 {
			return 0
		}
		return square(1) + count(n-1)
	}
	fmt.Println(count(5))
}
