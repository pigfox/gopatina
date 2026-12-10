package main

import "fmt"

// count keeps a slice of a struct type it declares itself, as a word
// counter's items do.
func count(words []string) {
	type kv struct {
		w string
		n int
	}
	type celsius float64
	items := make([]kv, 0, len(words))
	for i, w := range words {
		items = append(items, kv{w, i * 3 % 5})
	}
	for i := 0; i < len(items) && items[i].n != 4; i++ {
		fmt.Printf("%d %s\n", items[i].n, items[i].w)
	}
	first := items[0]
	c := celsius(2.5)
	fmt.Printf("%v %+v %T %T %v\n", first, items[1], first, c, c+1)
}

// id is generic: an instance of it takes a type main declares.
func id[T any](x T) T { return x }

func main() {
	type local struct{ n int }
	fmt.Println(id(local{7}).n)
	count([]string{"a", "b", "c", "d"})
	type (
		pair  struct{ a, b int }
		pairs []pair
	)
	ps := []pair{{1, 2}, {3, 4}}
	var more pairs
	fmt.Println(len(more))
	more = append(more, pair{5, 6})
	fmt.Println(ps[1], len(ps), len(more), more[0].b)
	for {
		type node struct {
			v    int
			next *node
		}
		n := &node{v: 1}
		fmt.Println(n.v, n.next == nil)
		break
	}
}
