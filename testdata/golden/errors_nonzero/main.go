// A function may return a value other than the zero value with a non-nil
// error when no caller reads it there: every call checks the error at once
// and reads the value only where the error is nil. And a String method that
// reads a map cannot panic, so fmt prints through it.
package main

import (
	"errors"
	"fmt"
)

// half returns -1 with its error, as Go programs often do.
func half(n int) (int, error) {
	if n < 0 {
		return -1, errNeg
	}
	if n%2 != 0 {
		return n / 2, fmt.Errorf("%d is odd", n)
	}
	return n / 2, nil
}

// quarter propagates half's error: the value never reaches its caller.
func quarter(n int) (int, error) {
	h, err := half(n)
	if err != nil {
		return 0, err
	}
	q, err := half(h)
	if err != nil {
		return 0, err
	}
	return q, nil
}

type Level int

const (
	Low Level = iota
	Mid
	High
)

var levelName = map[Level]string{Low: "low", Mid: "mid", High: "high"}

func (l Level) String() string { return levelName[l] }

// errNeg is declared after the functions that return it, as Go allows.
var errNeg = errors.New("negative")

func main() {
	for _, n := range []int{8, -2, 7} {
		if h, err := half(n); err != nil {
			fmt.Println("half failed:", err)
		} else {
			fmt.Println("half:", h)
		}
	}
	total := 0
	for _, n := range []int{4, 6, 3, 10} {
		h, err := half(n)
		if err != nil {
			fmt.Println("stop:", err)
			break
		}
		total += h
	}
	fmt.Println("total", total)
	h, err := half(10)
	if err != nil {
		panic("unreachable") // a check that ends the block: h is read only after it
	}
	fmt.Println("half of 10:", h)
	if q, err := quarter(8); err == nil {
		fmt.Println("quarter:", q)
	}
	if _, err := quarter(-1); err != nil {
		fmt.Println("quarter failed:", errors.Is(err, errNeg))
	}
	_, _ = half(3)
	fmt.Println(Low, Mid, High, Level(7))
	fmt.Printf("%v and %s\n", High, Mid)
}
