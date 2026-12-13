// m[string(b)] op= c of a map with GoStr keys updates the value by b's
// bytes: Go makes no string for a key it finds, and neither does the
// Rust, which makes a GoStr only for a new key. An update by any other
// key, or by a value that is not a constant, goes through the map's
// entry, as before.
package main

import "fmt"

type count int

const step = 3

func main() {
	words := [][]byte{[]byte("go"), []byte("rust"), []byte("go"), {0xff, 'a'}, []byte("go")}
	counts := make(map[string]int)
	scores := make(map[string]float64)
	named := make(map[string]count)
	for i, w := range words {
		counts[string(w)]++
		scores[string(w)] += 1.5
		named[string(w)] += step
		named[string(w)] *= 2
		counts[string(w)] -= 2
		counts[(string(w))] += i
	}
	counts[string(words[1])]--
	counts["go"] += 10
	fmt.Println(len(counts), counts["go"], counts["rust"], counts[string(words[3])])
	fmt.Println(len(scores), scores["go"], scores["rust"], named["go"], named["rust"])

	plain := make(map[string]int)
	plain["a"]++
	plain["a"] += 2
	fmt.Println(plain["a"], len(plain))
}
