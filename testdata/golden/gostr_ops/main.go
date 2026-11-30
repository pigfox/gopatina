// Operations on strings that may not be valid UTF-8 (RFC 0024, step 2):
// concatenation, range, []byte(s), returning one, and fmt's verbs, each
// byte for byte as gc does.
package main

import (
	"errors"
	"fmt"
	"os"
)

// join returns its parts' bytes run together.
func join(a, b string) string { return a + "|" + b }

// cut returns s before and after byte i.
func cut(s string, i int) (string, string) { return s[:i], s[i:] }

// first returns the first n bytes of b as a string, or an error.
func first(b []byte, n int) (string, error) {
	if n > len(b) {
		return "", errors.New("too short")
	}
	return string(b)[:n], nil
}

// runes lists the runes of s as Go's range decodes them.
func runes(s string) {
	for i, r := range s {
		fmt.Print(i, ":", r, " ")
	}
	fmt.Println()
}

func main() {
	samples := [][]byte{
		[]byte("plain"),
		{0x80}, {0xbf, 'a'},
		{0xc3}, {0xe4, 0xb8}, {0xf0, 0x9f, 0x98},
		{0xc0, 0xaf}, {0xe0, 0x80, 0xaf},
		{0xed, 0xa0, 0x80},
		{0xff}, {'o', 'k', 0xff, 'z'},
		{0xf4, 0x90, 0x80, 0x80},
		[]byte("é世😀"), {0xef, 0xbf, 0xbd},
		{'"', '\\', '\n', 0x7f, 0xe2, 0x80, 0xa8},
	}
	for i := 0; i < len(samples); i++ {
		s := string(samples[i])
		runes(s)
		count := 0
		for range s {
			count++
		}
		fmt.Printf("%d %q %x %X %s|%v\n", count, s, s, s, s, s)
		b := []byte(s)
		fmt.Println(len(b), b, string(b) == s, []byte(s))
	}

	// Concatenation, and +=.
	word := "café 世界"
	head, tail := cut(word, 4)
	both := join(tail, head)
	both += "!" + head
	fmt.Println(both, len(both))
	fmt.Printf("%q\n", both)
	msg := fmt.Sprint("[", head, "]", 7, tail)
	fmt.Println(msg, len(msg))
	line := fmt.Sprintf("%s=%q (%x)", "k", head, tail)
	fmt.Print(line, "\n")
	fmt.Fprintln(os.Stderr, "to stderr:", head)
	fmt.Fprintf(os.Stdout, "%v and %s\n", tail, head)
	sl := fmt.Sprintln(head, tail)
	fmt.Print(sl)

	// A result with an error.
	if p, err := first([]byte{'a', 0xff, 'b'}, 2); err == nil {
		fmt.Printf("%q %d\n", p, len(p))
	}
	if _, err := first([]byte{'a'}, 2); err != nil {
		fmt.Println(err)
	}
	for j, r := range word[:5] {
		fmt.Println(j, r)
	}

	// Range evaluates its string once: changing it in the loop changes
	// neither the bytes ranged over nor the count.
	grow := string([]byte{'a', 0xff, 0xc3, 0xa9})
	for i, r := range grow {
		grow += "."
		fmt.Println(i, r, len(grow))
	}
}
