// Command waitgroups waits for goroutines with sync.WaitGroup (RFC 0002,
// step 1b): Add, Done (deferred too), Wait, and Go (Go 1.25). Everything
// printed is the same in any schedule.
package main

import (
	"fmt"
	"sync"
	"time"
)

func main() {
	results := make(chan int, 5)
	var wg sync.WaitGroup
	for i := 1; i <= 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			time.Sleep(time.Millisecond)
			results <- i * i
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
	counts := make(chan int, 3)
	for _, w := range []string{"a", "bb", "ccc"} {
		group.Go(func() {
			counts <- len(w)
		})
	}
	group.Wait()
	close(counts)
	total := 0
	for c := range counts {
		total += c
	}
	fmt.Println(total)

	var none sync.WaitGroup
	none.Wait() // a zero count returns at once
	fmt.Println("done")
}
