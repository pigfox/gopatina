// s = s[:0] into a slice whose capacity nothing observes keeps it a Vec:
// the reslice reaches no further than the length, so it is s.clear()
// (RFC 0021). A word counter reuses one buffer for every word.
package main

import "fmt"

func isWord(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9')
}

func main() {
	data := []byte("The cat saw the DOG; the dog saw 2 cats, and 2 more.")
	counts := make(map[string]int)
	total := 0
	buf := make([]byte, 0, 8)
	for _, c := range data {
		if isWord(c) {
			if c >= 'A' && c <= 'Z' {
				c += 32
			}
			buf = append(buf, c)
		} else if len(buf) > 0 {
			counts[string(buf)]++
			total++
			buf = buf[:0]
		}
	}
	if len(buf) > 0 {
		counts[string(buf)]++
		total++
		buf = buf[0:0]
	}
	fmt.Println(counts["the"], counts["saw"], counts["2"], counts["cats"], counts["none"], len(counts), total, len(buf))

	xs := []int{3, 1, 4, 1, 5}
	sum := 0
	for round := 0; round < 3; round++ {
		for _, x := range xs {
			sum += x * round
		}
		xs = xs[:0]
		for i := 0; i <= round; i++ {
			xs = append(xs, i+round)
		}
		fmt.Println(xs, len(xs), sum)
	}
}
