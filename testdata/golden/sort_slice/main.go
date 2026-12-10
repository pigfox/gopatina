// sort.Slice with a function literal: Go's pdqsort, so the order of
// elements less does not tell apart is Go's too.
package main

import (
	"fmt"
	"sort"
)

type kv struct {
	w string
	n int
}

type item struct {
	key int
	tag string
}

func main() {
	// Few keys, many elements: pdqsort's ninther, partitionEqual and the
	// order of equal keys, which only Go's algorithm decides.
	var items []item
	x := 12345
	for i := 0; i < 300; i++ {
		x = (x*1103515245 + 12345) % 2147483648
		items = append(items, item{x % 7, fmt.Sprint("t", i)})
	}
	calls := 0
	sort.Slice(items, func(i, j int) bool {
		calls++
		return items[i].key < items[j].key
	})
	fmt.Println(calls)
	for i := 0; i < len(items); i += 23 {
		fmt.Println(i, items[i].key, items[i].tag)
	}

	// Already sorted, reversed, and short: the hints and insertion sort.
	asc := []int{}
	desc := []int{}
	for i := 0; i < 100; i++ {
		asc = append(asc, i/3)
		desc = append(desc, 100-i)
	}
	sort.Slice(asc, func(i, j int) bool { return asc[i] < asc[j] })
	sort.Slice(desc, func(i, j int) bool { return desc[i] < desc[j] })
	fmt.Println(asc[0], asc[1], asc[2], asc[3], asc[50], asc[99], desc[0], desc[1], desc[98], desc[99])
	short := []string{"pear", "fig", "apple", "kiwi", "date"}
	sort.Slice(short, func(i, j int) bool { return len(short[i]) < len(short[j]) })
	fmt.Println(short)

	// Two keys, as a word count sorts: count down, then word up.
	words := []kv{{"b", 2}, {"a", 2}, {"c", 5}, {"d", 1}, {"e", 2}}
	sort.Slice(words, func(i, j int) bool {
		if words[i].n != words[j].n {
			return words[i].n > words[j].n
		}
		return words[i].w < words[j].w
	})
	for _, w := range words {
		fmt.Println(w.w, w.n)
	}

	// Words made from bytes, which may not be valid UTF-8 (RFC 0024).
	b1, b2 := []byte("pear"), []byte("fig")
	gs := []kv{{string(b1), 2}, {string(b2), 2}, {"apple", 3}}
	sort.Slice(gs, func(i, j int) bool {
		if gs[i].n != gs[j].n {
			return gs[i].n > gs[j].n
		}
		return gs[i].w < gs[j].w
	})
	for _, w := range gs {
		fmt.Printf("%s %d\n", w.w, w.n)
	}

	// Many equal elements past 50, nearly sorted: partialInsertionSort and
	// breakPatterns.
	var near []item
	for i := 0; i < 200; i++ {
		near = append(near, item{i / 10, fmt.Sprint("n", i)})
	}
	near[5], near[150] = near[150], near[5]
	near[60], near[61] = near[61], near[60]
	sort.Slice(near, func(i, j int) bool { return near[i].key < near[j].key })
	fmt.Println(near[0], near[5], near[60], near[61], near[150], near[199])
	var none []int
	sort.Slice(none, func(i, j int) bool { return none[i] < none[j] })
	fmt.Println(len(none))
}
