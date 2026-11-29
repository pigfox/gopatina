// Goroutines sharing a closure (RFC 0002 with RFC 0018): a closure bound
// once, changing nothing it uses, which are numbers, bools, strings and
// handles. Each goroutine gets a clone that uses the same handles, as Go's
// goroutines share the one closure.
package main

import (
	"fmt"
	"sync"
)

type Tally struct {
	mu     sync.Mutex
	counts map[string]int
}

func (t *Tally) Add(name string, n int) {
	t.mu.Lock()
	t.counts[name] += n
	t.mu.Unlock()
}

func main() {
	t := Tally{counts: map[string]int{}}
	prefix := "item-"
	step := 2
	results := make(chan int, 10)
	var wg sync.WaitGroup

	record := func(name string, times int) {
		for range times {
			t.Add(prefix+name, step)
		}
		results <- times
	}
	square := func(n int) int { return n * n * step }

	for i := range 4 {
		wg.Go(func() {
			record("a", 100+i)
		})
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		record("b", square(3))
	}()
	wg.Wait()
	close(results)
	total := 0
	for n := range results {
		total += n
	}
	fmt.Println(t.counts, total)
}
