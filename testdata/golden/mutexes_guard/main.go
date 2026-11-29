// A sync.Mutex owning the fields it guards (RFC 0002, step 3b, decision 5):
// every use of a guarded field is between Lock and Unlock in one function,
// or after Lock with defer Unlock, so the totals are the same in any
// schedule.
package main

import (
	"fmt"
	"sync"
)

type Counter struct {
	mu    sync.Mutex
	n     int
	name  string
	log   []int
	ready bool
}

// Inc locks and unlocks around the change.
func (c *Counter) Inc(by int) {
	c.mu.Lock()
	c.n += by
	switch {
	case by > 1:
		c.log = append(c.log, 0)
		c.log[len(c.log)-1] = by
	case by < 0:
		c.n = 0
	}
	c.mu.Unlock()
}

// Value holds the lock to its end.
func (c *Counter) Value() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.n
}

// Label reads two fields under one lock.
func (c *Counter) Label() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.ready {
		return c.name + " (not ready)"
	}
	return fmt.Sprintf("%s=%d", c.name, c.n)
}

// Big counts the logged steps over a limit, reading under the lock.
func (c *Counter) Big(limit int) int {
	c.mu.Lock()
	count := 0
	for _, v := range c.log {
		switch {
		case v > limit:
			count++
		}
	}
	c.mu.Unlock()
	return count
}

func main() {
	tick := make(chan int, 1)
	tick <- 1
	select {
	case v := <-tick:
		fmt.Println("tick", v)
	}
	tick <- 2
	<-tick

	c := Counter{name: "hits"}
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			for range 100 {
				c.Inc(1)
			}
			c.Inc(i % 3)
		})
	}
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c.mu.Lock()
			c.n += 1000
			c.mu.Unlock()
		}()
	}
	fmt.Println(c.Label() != "")
	wg.Wait()

	// Every goroutine has ended (the amendment to decision 5): main uses
	// the fields without the lock.
	c.ready = true
	fmt.Println(c.n, len(c.log))
	fmt.Println(c.Value(), c.Label(), c.Big(1))

	var d Counter
	d.mu.Lock()
	d.name = "solo"
	d.mu.Unlock()
	d.Inc(2)
	fmt.Println(d.Label(), d.Value())
}
