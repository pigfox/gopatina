// More of fmt: a pointer to a struct prints as &{...} (or <nil>), %+v names
// fields, %T names a value's type, fmt.Println(f()) prints all of f's
// results, and runtime.GOOS is a constant.
package main

import (
	"fmt"
	"runtime"
)

type Point struct {
	X, Y int
}

type Line struct {
	From, To Point
	Name     string
	Weights  []float64
}

type Shape interface {
	Area() float64
}

type Square struct {
	Side float64
}

func (s *Square) Area() float64 {
	if s == nil {
		return 0
	}
	return s.Side * s.Side
}

type Celsius float64

func (c Celsius) Area() float64 { return float64(c) }

func move(p *Point, dx int) {
	p.X += dx
	fmt.Println("moved:", p)
}

func minmax(a, b int) (int, int) {
	if a < b {
		return a, b
	}
	return b, a
}

func named(n int) (half, rest int) {
	half = n / 2
	rest = n - half
	return
}

func describe(s Shape) {
	fmt.Printf("(%v, %T) area %v\n", s, s, s.Area())
}

func main() {
	p := Point{1, 2}
	move(&p, 3)
	q := &Point{X: 7, Y: 8}
	fmt.Println(p, q)
	fmt.Printf("%v %+v %+v\n", q, q, p)

	l := Line{From: Point{0, 0}, To: Point{3, 4}, Name: "diag", Weights: []float64{0.5, 1.5}}
	fmt.Printf("%+v\n", l)
	fmt.Println(l)

	var none *Square
	fmt.Println(none)

	var s Shape = &Square{Side: 2}
	describe(s)
	describe(none)
	describe(Celsius(21.5))
	fmt.Println(s)

	n, f, str, ok := 42, 2.5, "hi", true
	fmt.Printf("%T %T %T %T %T %T %T\n", n, f, str, ok, p, q, l.Weights)
	const big = 1 << 40
	fmt.Printf("%T %T %T\n", big, 'x', 3.0)

	fmt.Println(minmax(9, 4))
	fmt.Println(named(17))
	fmt.Print(minmax(1, 2))
	fmt.Print("\n")

	if runtime.GOOS != "" && runtime.GOARCH != "" {
		fmt.Println("runtime.GOOS and runtime.GOARCH are set")
	}
}
