// Generic functions (RFC 0022, step 1): each instantiation is written out
// as an ordinary function, so every rule patina mode has applies to each.
package main

import (
	"cmp"
	"fmt"
	"math"
)

// Index returns the index of x in s, or -1.
func Index[T comparable](s []T, x T) int {
	for i, v := range s {
		if v == x {
			return i
		}
	}
	return -1
}

// Max returns the larger of a and b, as a > b decides: b when a is NaN.
func Max[T cmp.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

// Integer is every integer type, by its underlying type.
type Integer interface {
	~int | ~int8 | ~int16 | ~int32 | ~int64 | ~uint | ~uint8 | ~uint16 | ~uint32 | ~uint64
}

// Twice adds T(100) to itself. In Go T(100) is not a constant, so the sum
// wraps at run time in a narrow type instead of failing to compile.
func Twice[T Integer]() T {
	return T(100) + T(100)
}

// Scale multiplies by T(100) and adds one, wrapping in T.
func Scale[T Integer](x T) T {
	return x*T(100) + T(1)
}

// Pow is b to the power e, by recursion on its own instance.
func Pow[T Integer](b T, e int) T {
	if e == 0 {
		return T(1)
	}
	return b * Pow(b, e-1)
}

// Count counts x in s through Index, an instance inside an instance.
func Count[T comparable](s []T, x T) int {
	n := 0
	for _, v := range s {
		if Index([]T{v}, x) == 0 {
			n++
		}
	}
	return n
}

// Kind tells the dynamic type of v, converted to any.
func Kind[T any](v T) string {
	switch x := any(v).(type) {
	case int:
		return fmt.Sprint("int ", x+1)
	case string:
		return "string " + x
	case Celsius:
		return "Celsius " + x.String()
	default:
		return fmt.Sprintf("other %T", x)
	}
}

// AsInt asserts v, converted to any, is an int.
func AsInt[T any](v T) (int, bool) {
	n, ok := any(v).(int)
	return n, ok
}

// Zero is T's zero value.
func Zero[T any]() T {
	var z T
	return z
}

// Stringer is a constraint with a method.
type Stringer interface {
	String() string
}

// Join calls String on each element.
func Join[T Stringer](xs []T) string {
	out := ""
	for _, x := range xs {
		out += x.String() + ";"
	}
	return out
}

// Celsius is a named type with a String method.
type Celsius float64

func (c Celsius) String() string { return fmt.Sprintf("%.1fC", float64(c)) }

// Point is a struct type argument.
type Point struct{ X, Y int }

// Unused is never instantiated, so it gives no Rust, as gc gives no code.
func Unused[T any](x T) T { return x }

// Box is a generic type nothing instantiates.
type Box[T any] struct{ v T }

func main() {
	// Inferred and explicit type arguments.
	fmt.Println(Index([]int{10, 20, 15, -10}, 15))
	fmt.Println(Index([]string{"foo", "bar", "baz"}, "hello"))
	fmt.Println(Index[float64]([]float64{1, math.NaN(), 2}, math.NaN()))
	fmt.Println(Index([]Point{{1, 2}, {3, 4}}, Point{3, 4}))
	fmt.Println(Index([]any{1, "a", 2.5}, any("a")), Index([]any{1, "a"}, any(2)))

	fmt.Println(Max(3, 7), Max("go", "rust"), Max(2.5, -1.0))
	fmt.Println(Max(math.NaN(), 1.0), Max(1.0, math.NaN()))
	fmt.Println(Max[Celsius](20.5, 19))

	// T(c) per integer width, wrapping as Go does at run time.
	fmt.Println(Twice[int8](), Twice[int16](), Twice[int32](), Twice[int64](), Twice[int]())
	fmt.Println(Twice[uint8](), Twice[uint16](), Twice[uint32](), Twice[uint64](), Twice[uint]())
	fmt.Println(Scale[int8](3), Scale[uint8](3), Scale(int16(400)), Scale(uint16(700)))
	fmt.Println(Scale(int32(30000000)), Scale(uint32(50000000)), Scale(int64(math.MaxInt64)), Scale(uint64(math.MaxUint64)))
	fmt.Println(Pow[int8](3, 5), Pow(uint8(3), 6), Pow(int64(10), 18), Pow(10, 19))

	fmt.Println(Count([]string{"a", "b", "a"}, "a"), Count([]int{1, 1, 1}, 2))

	// Type switches and conversions through any.
	fmt.Println(Kind(41), Kind("x"), Kind(Celsius(3)), Kind(2.5), Kind(Point{1, 2}))
	n, ok := AsInt(5)
	m, ok2 := AsInt("five")
	fmt.Println(n, ok, m, ok2)

	// The zero value of each kind.
	var pz *Point = Zero[*Point]()
	fmt.Println(Zero[int](), Zero[float64](), Zero[bool](), Zero[string]() == "", pz == nil)
	fmt.Println(Zero[Point](), len(Zero[[]int]()), Zero[[]string]())

	fmt.Println(Join([]Celsius{1.5, -3}))
}
