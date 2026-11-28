package main

import "testing"

func TestFib(t *testing.T) {
	if got := fib(20); got != 6765 {
		t.Errorf("fib(20) = %d", got)
	}
	if raceEnabled {
		// fib(42) takes minutes under the race detector; fib(27) runs
		// the same code in well under a second.
		n = 27
	}
	main()
}
