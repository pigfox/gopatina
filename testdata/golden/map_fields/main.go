// Maps in struct fields (RFC 0019, step 4): made in every literal, so
// never nil; indexed, ranged over, passed to delete and len, and printed,
// with keys sorted as fmt sorts them.
package main

import "fmt"

type Inventory struct {
	owner  string
	counts map[string]int
	seen   map[int]bool
}

// Add records n more of item.
func (inv *Inventory) Add(item string, n int) {
	inv.counts[item] += n
	inv.seen[len(item)] = true
}

// Total sums the counts, in any order.
func (inv *Inventory) Total() int {
	total := 0
	for item, n := range inv.counts {
		if len(item) > 0 {
			total += n
		}
	}
	return total
}

func main() {
	inv := Inventory{owner: "ann", counts: map[string]int{"apple": 2}, seen: make(map[int]bool)}
	inv.Add("pear", 3)
	inv.Add("apple", 1)
	inv.counts["fig"] = 7
	inv.counts["fig"]++
	fmt.Println(inv.owner, inv.counts, len(inv.counts), inv.Total())
	delete(inv.counts, "pear")
	n, ok := inv.counts["pear"]
	fmt.Println(n, ok, inv.counts["fig"], inv.seen)

	moved := inv // a move: Go's copy would share the maps
	moved.Add("kiwi", 4)
	fmt.Println(moved.counts, moved.Total())

	p := &Inventory{owner: "bo", counts: map[string]int{}, seen: map[int]bool{}}
	p.Add("plum", 1)
	fmt.Println(p.owner, p.counts, p.seen)
}
