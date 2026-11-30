// Struct fields that may hold strings that are not valid UTF-8 (RFC 0024,
// the containers): an rt::GoStr field, set by a literal or an assignment,
// read, compared and printed as its bytes.
package main

import "fmt"

type record struct {
	key   string
	value string
	n     int
}

// node is a list whose names may not be valid UTF-8.
type node struct {
	next *node
	name string
}

type pair struct {
	name string
	rec  record
}

// tag returns the record's key and value, run together.
func tag(r record) string { return r.key + "=" + r.value }

func newRecord(b []byte, n int) record {
	return record{key: "k", value: string(b), n: n}
}

func main() {
	r := newRecord([]byte{'v', 0xff, 0xc3}, 2)
	fmt.Println(r.key, r.value, r.n, len(r.value))
	fmt.Printf("%q %x\n", r.value, r.value)
	r.value += string([]byte{0xa9})
	fmt.Println(r.value, tag(r))
	r.key = r.value[1:]
	fmt.Printf("%q\n", r.key)

	p := pair{name: "first", rec: r}
	p.rec.value = "plain"
	fmt.Println(p.name, p.rec.value, p.rec.key == r.key, r.value)
	q := pair{"second", record{string([]byte{0xfe}), "", 1}}
	for i, c := range q.rec.key {
		fmt.Println(i, c)
	}
	fmt.Println(q == p, q.rec == record{key: q.rec.key, n: 1})
	recs := []record{r, q.rec}
	for _, x := range recs {
		fmt.Printf("%q %q %d\n", x.key, x.value, x.n)
	}

	// A list built with literals that leave the name zero.
	var head *node
	for i := 0; i < 3; i++ {
		head = &node{next: head}
		head.name = string([]byte{byte('a' + i), 0xff})
	}
	for n := head; n != nil; n = n.next {
		fmt.Printf("%q ", n.name)
	}
	fmt.Println()

	// A closure that reads and changes a string that may not be valid.
	s := string([]byte{'a', 0x80})
	add := func(t string) int {
		s += t
		return len(s)
	}
	fmt.Println(add("b"), add("c"))
	fmt.Printf("%q\n", s)
}
