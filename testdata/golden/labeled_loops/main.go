package main

import "fmt"

// Node is a list cell, walked by a loop whose post statement follows Next.
type Node struct {
	V    int
	Next *Node
}

// find returns where want is in grid, leaving both loops at once.
func find(grid [][]int, want int) (int, int) {
	ri, ci := -1, -1
search:
	for i, row := range grid {
		for j, v := range row {
			if v == want {
				ri, ci = i, j
				break search
			}
		}
	}
	return ri, ci
}

// primes continues the outer counted loop from the inner one.
func primes(n int) []int {
	var out []int
next:
	for k := 2; k < n; k++ {
		for d := 2; d*d <= k; d++ {
			if k%d == 0 {
				continue next
			}
		}
		out = append(out, k)
	}
	return out
}

// Index is generic: each instance has its own labeled loop.
func Index[T comparable](rows [][]T, x T) int {
	n := 0
rows:
	for _, row := range rows {
		for _, v := range row {
			if v == x {
				break rows
			}
			n++
		}
	}
	return n
}

// keep stores s: a string handed over inside the loop, used after it.
func keep(all []string, s string) []string {
	all = append(all, s)
	return all
}

// lastWord reads s after break L: s must be copied into keep, since
// break done leaves both loops and reaches the Println, while the inner
// loop's own end reaches only the s = "b" that replaces it.
func lastWord(stop bool) []string {
	s := "a"
	var all []string
done:
	for r := 0; r < 2; r++ {
		all = keep(all, s)
		for k := 0; k < 2; k++ {
			if stop && k == 1 {
				break done
			}
		}
		s = "b"
		all = keep(all, s)
	}
	fmt.Println(s)
	return all
}

func main() {
	fmt.Println(lastWord(true), lastWord(false))
	grid := [][]int{{1, 2, 3}, {4, 5, 6}, {7, 8, 9}}
	fmt.Println(find(grid, 5))
	fmt.Println(find(grid, 10))
	fmt.Println(primes(40))

	// continue L runs L's post statement (i += 3), not the inner loop's.
	sum := 0
stride:
	for i := 0; i < 30; i += 3 {
		for j := 0; j < 10; j += 2 {
			if j > i {
				continue stride
			}
			if i+j > 40 {
				break stride
			}
			sum += i*j + 1
		}
	}
	fmt.Println(sum)

	// From a switch inside the loop, before the end of its case.
	n := 0
outer:
	for i := 0; i < 6; i++ {
		switch {
		case i == 1:
			continue outer
		case i == 4:
			n += 100
			break outer
		}
		for j := 0; j < 3; j++ {
			if j == i {
				continue outer
			}
			n += 10*i + j
		}
	}
	fmt.Println(n)

	// A label that is a Rust keyword, and an infinite loop.
	i := 0
loop:
	for {
		i++
		for k := 0; ; k++ {
			if k > i {
				continue loop
			}
			if i > 4 {
				break loop
			}
		}
	}
	fmt.Println(i)

	// Two labels with one snake case name.
	hits := 0
outerLoop:
	for a := range 4 {
	outer_loop:
		for b := range 4 {
			switch {
			case b > a:
				continue outerLoop
			case a+b == 5:
				break outer_loop
			case a == 3 && b == 1:
				break outerLoop
			}
			hits += a*10 + b
		}
	}
	fmt.Println(hits)

	// Over strings and their runes.
	words := []string{"a", "bb", "", "ccc", "dd"}
	total := 0
each:
	for _, w := range words {
		for _, r := range w {
			if r == 'c' {
				break each
			}
		}
		total += len(w)
	}
	fmt.Println(total)

	// A value used after the loop it was handed on in.
	name := "ferris"
	var kept []string
scan:
	for _, w := range words {
		for range 2 {
			if w == "" {
				break scan
			}
			kept = keep(kept, w)
		}
		kept = keep(kept, name)
	}
	fmt.Println(kept, name)

	// A walk along a list: continue L follows Next.
	var head *Node
	for v := 6; v > 0; v-- {
		head = &Node{V: v, Next: head}
	}
	odd := 0
walk:
	for p := head; p != nil; p = p.Next {
		for t := 0; t < p.V; t++ {
			if p.V%2 == 0 {
				continue walk
			}
		}
		odd += p.V
	}
	fmt.Println(odd)

	fmt.Println(Index([][]int{{1, 2}, {3, 4}}, 3), Index([][]string{{"x"}, {"y", "z"}}, "z"))

	// Inside a closure, which has labels of its own.
	count := func(limit int) int {
		c := 0
	rows:
		for r := range limit {
			for col := range limit {
				if col > r {
					continue rows
				}
				c++
			}
		}
		return c
	}
	fmt.Println(count(4))

	// Leaving a loop from a select, the usual way to stop a receive loop.
	ch := make(chan int)
	done := make(chan bool)
	go func() {
		for k := 0; k < 4; k++ {
			ch <- k
		}
		done <- true
	}()
	got := 0
wait:
	for {
		select {
		case v := <-ch:
			got += v
		case <-done:
			break wait
		}
	}
	fmt.Println(got)

	// Over a channel.
	nums := make(chan int, 8)
	for k := range 8 {
		nums <- k
	}
	close(nums)
	seen := 0
recv:
	for v := range nums {
		for d := 2; d < v; d++ {
			if v%d == 0 {
				continue recv
			}
		}
		if v > 5 {
			break recv
		}
		seen += v
	}
	fmt.Println(seen)
}
