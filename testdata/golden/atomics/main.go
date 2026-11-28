// Typed atomic values shared by goroutines (RFC 0002, step 3a): every
// operation sequentially consistent, as Go's memory model has them, so the
// totals are the same in any schedule.
package main

import (
	"fmt"
	"sync"
	"sync/atomic"
)

func main() {
	var ops atomic.Uint64
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			for range 1000 {
				ops.Add(1)
			}
		})
	}
	wg.Wait()
	fmt.Println("ops:", ops.Load())

	var balance atomic.Int64
	var hits atomic.Int32
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			balance.Add(int64(i) - 3)
			hits.Add(1)
		}()
	}
	wg.Wait()
	fmt.Println("balance:", balance.Load(), "hits:", hits.Load())

	// One winner: CompareAndSwap from false succeeds once.
	var claimed atomic.Bool
	var winners atomic.Uint32
	for range 16 {
		wg.Go(func() {
			if claimed.CompareAndSwap(false, true) {
				winners.Add(1)
			}
		})
	}
	wg.Wait()
	fmt.Println("claimed:", claimed.Load(), "winners:", winners.Load())

	var x atomic.Int64
	x.Store(40)
	fmt.Println(x.Swap(41), x.Add(1), x.CompareAndSwap(41, 0), x.CompareAndSwap(42, 7), x.Load())

	// Wrapping, as Go's integers do.
	var u atomic.Uint32
	fmt.Println(u.Add(^uint32(0)), u.Add(2))
}
