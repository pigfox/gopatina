// Slices whose capacity and nil-ness the program observes (RFC 0021, step
// 1): cap, append's growth by Go's rule, reslicing within the capacity,
// and nil.
package main

import "fmt"

func printInts(s []int) {
	fmt.Printf("len=%d cap=%d %v\n", len(s), cap(s), s)
}

func describe(name string, s []string) {
	if s == nil {
		fmt.Println(name, "is nil")
		return
	}
	fmt.Println(name, len(s), cap(s), s)
}

func sum(s []int) int {
	total := 0
	for _, x := range s {
		total += x
	}
	return total
}

func main() {
	var s []int
	printInts(s)
	fmt.Println(s == nil, s != nil)
	s = append(s, 0)
	printInts(s)
	s = append(s, 1)
	printInts(s)
	s = append(s, 2, 3, 4)
	printInts(s)
	for i := 5; i < 20; i++ {
		s = append(s, i)
		fmt.Print(cap(s), " ")
	}
	fmt.Println()

	primes := []int{2, 3, 5, 7, 11, 13}
	printInts(primes)
	primes = primes[:0]
	printInts(primes)
	primes = primes[:4]
	printInts(primes)
	primes = primes[2:]
	printInts(primes)
	primes = primes[1:3]
	printInts(primes)
	primes[0] = 70
	fmt.Println(sum(primes), primes == nil)

	b := make([]byte, 2, 5)
	b = b[:5]
	b[4] = 'x'
	fmt.Println(len(b), cap(b), b)
	b = append(b, 'y')
	fmt.Println(len(b), cap(b))

	var words []string
	describe("words", words)
	words = words[0:0]
	describe("words", words)
	fmt.Println(nil == words, nil != words)
	words = append(words, "go", "rust", "c")
	describe("words", words)
	words = words[1:]
	describe("words", words)

	f := make([]float64, 3)
	f = append(f, 1.5)
	fmt.Println(len(f), cap(f), f)
}
