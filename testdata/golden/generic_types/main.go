// Generic types and their methods (RFC 0022, step 2): each instance of a
// generic type is a type of its own with every method written out for it,
// so it satisfies the interfaces Go says it does.
package main

import "fmt"

// Stack is a generic type with pointer-receiver methods: items[:n] are
// its elements.
type Stack[T any] struct {
	items []T
	n     int
}

func (s *Stack[T]) Push(x T) {
	if s.n < len(s.items) {
		s.items[s.n] = x
	} else {
		s.items = append(s.items, x)
	}
	s.n++
}

func (s *Stack[T]) Pop() (T, bool) {
	var zero T
	if s.n == 0 {
		return zero, false
	}
	s.n--
	return s.items[s.n], true
}

func (s *Stack[T]) Len() int { return s.n }

// Pair has two type parameters and a String method, so fmt prints it
// through it, and it satisfies Shower.
type Pair[K comparable, V any] struct {
	Key K
	Val V
}

func (p Pair[K, V]) String() string { return fmt.Sprintf("%v=%v", p.Key, p.Val) }

// Same reports whether two pairs have equal keys.
func (p Pair[K, V]) Same(q Pair[K, V]) bool { return p.Key == q.Key }

// Box holds one value of any type, also a generic type's instance.
type Box[T any] struct{ V T }

func (b Box[T]) Get() T { return b.V }

// Sizer is satisfied by every Stack instance, through Len.
type Sizer interface {
	Len() int
}

// Shower is satisfied by every Pair instance, through String.
type Shower interface {
	String() string
}

// Number is a constraint.
type Number interface {
	~int | ~int64 | ~float64
}

// Sum adds the elements of a stack: a generic function over a generic
// type.
func Sum[T Number](s *Stack[T]) T {
	var total T
	for i := range s.n {
		total += s.items[i]
	}
	return total
}

// Vec is a generic type alias (Go 1.24).
type Vec[T any] = []T

// First returns a Vec's first element.
func First[T any](v Vec[T]) T { return v[0] }

func main() {
	ints := &Stack[int]{}
	ints.Push(1)
	ints.Push(2)
	ints.Push(3)
	top, ok := ints.Pop()
	fmt.Println(top, ok, ints.Len(), Sum(ints))

	words := &Stack[string]{}
	words.Push("go")
	w, ok := words.Pop()
	_, empty := words.Pop()
	fmt.Println(w, ok, empty, words.Len())

	floats := &Stack[float64]{}
	floats.Push(1.5)
	floats.Push(2.25)
	fmt.Println(Sum(floats))

	// Interface dispatch to methods of generic types' instances.
	sizers := []Sizer{ints, words, floats}
	for _, s := range sizers {
		fmt.Println(s.Len())
	}
	p := Pair[string, int]{"a", 1}
	q := Pair[int, bool]{7, true}
	var st Shower = p
	fmt.Println(p, q, st.String(), p.Same(Pair[string, int]{"a", 2}))
	showers := []Shower{p, q, Pair[string, string]{"k", "v"}}
	for _, s := range showers {
		fmt.Println(s, s.String())
	}

	// Nested instances, and an instance's zero value.
	nested := Box[Pair[string, int]]{Pair[string, int]{"n", 9}}
	var zero Box[int]
	bs := Box[string]{"s"}
	fmt.Println(nested.Get(), nested.Get().Val, zero.Get(), bs.Get())

	// A generic alias.
	v := Vec[int]{4, 5}
	fmt.Println(First(v), len(v), First(Vec[string]{"x"}))
}
