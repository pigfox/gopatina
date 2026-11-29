// A Lock in a callee while the same mutex is held: Go reports that every
// goroutine is asleep, and so does the translation (RFC 0002, step 3b).
package main

import (
	"fmt"
	"sync"
)

type Box struct {
	mu sync.Mutex
	v  int
}

func (b *Box) Get() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.v
}

func main() {
	var b Box
	b.mu.Lock()
	b.v = 1
	fmt.Println("locked")
	fmt.Println(b.Get())
	b.mu.Unlock()
}
