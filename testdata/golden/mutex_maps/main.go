// A sync.Mutex guarding a map field (RFC 0002, step 3b, with RFC 0019,
// step 4), changed by goroutines started on its methods: go c.Inc(key)
// shares c, as Go's goroutine shares &c.
package main

import (
	"fmt"
	"sync"
)

type SafeCounter struct {
	mu sync.Mutex
	v  map[string]int
}

func (c *SafeCounter) Inc(key string, by int) {
	c.mu.Lock()
	c.v[key] += by
	c.mu.Unlock()
}

func (c *SafeCounter) Value(key string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.v[key]
}

// Bump counts one more "d".
func (c *SafeCounter) Bump() {
	c.Inc("d", 1)
}

func (c *SafeCounter) Forget(key string) {
	c.mu.Lock()
	delete(c.v, key)
	c.mu.Unlock()
}

func main() {
	c := SafeCounter{v: map[string]int{"seed": 1}}
	var wg sync.WaitGroup
	for i := range 200 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.Inc("a", 1)
			c.Inc("b", i%2)
		}()
	}
	wg.Wait()
	fmt.Println(c.Value("a"), c.Value("b"), c.Value("seed"))

	done := make(chan bool)
	for range 50 {
		go c.Inc("c", 2)
		go c.Bump()
	}
	go func() {
		for c.Value("c") < 100 || c.Value("d") < 50 {
		}
		done <- true
	}()
	<-done
	c.Forget("seed")
	fmt.Println(c.Value("a"), c.Value("b"), c.Value("c"), c.Value("d"), c.Value("seed"))
}
