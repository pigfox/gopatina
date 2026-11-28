// Command fib computes a Fibonacci number by plain recursion: function
// calls and integer arithmetic. It is a benchmark case (bench/README.md).
package main

import "fmt"

// n is the Fibonacci number main computes. The race test lowers it
// (race_test.go): under -race each call is many times slower.
var n = 42

func fib(n int) int {
	if n < 2 {
		return n
	}
	return fib(n-1) + fib(n-2)
}

func main() {
	fmt.Println(fib(n))
}
