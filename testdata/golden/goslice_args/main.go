// Slice expressions passed to functions and strings sliced (RFC 0023,
// step 2): a view of the array is lent for the call, read or written
// through, and a substring is a &str of its string.
package main

import "fmt"

func sum(xs []int) int {
	t := 0
	for _, x := range xs {
		t += x
	}
	return t
}

func fill(dst []byte, c byte) int {
	for i := range dst {
		dst[i] = c
	}
	return len(dst)
}

func count(s string, c byte) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			n++
		}
	}
	return n
}

func length(s string) int { return len(s) }

func digits(dst []byte, n int) int {
	i := len(dst)
	for n > 0 && i > 0 {
		i--
		dst[i] = byte('0' + n%10)
		n /= 10
	}
	return i
}

func main() {
	// An array, written through a view lent for the call.
	var buf [8]byte
	fmt.Println(fill(buf[2:5], 'x'), buf)
	at := digits(buf[:], 4096)
	fmt.Println(at, buf)

	// A slice whose capacity bounds j, read and written.
	s := make([]int, 4, 10)
	for i := range s {
		s[i] = i + 1
	}
	fmt.Println(sum(s[1:3]), sum(s[:6]), sum(s[2:]), sum(s[1:3:4]))
	b := make([]byte, 3, 6)
	fmt.Println(fill(b[1:5], 'y'), b, cap(b))
	v := s[1:]
	fmt.Println(sum(v[0:2]), sum(v[1:]))

	// Strings sliced: borrowed where read, owned where kept.
	text := "hello, world"
	i := 5
	fmt.Println(text[1:], text[:i], text[i:i+2], len(text[7:]))
	fmt.Println(count(text[3:], 'o'), count(text[:4], 'l'), text[2:4] == "ll", text[:1] < text[7:8], "w" >= text[7:8])
	fmt.Println(length(text[2:]))
	word := text[7:]
	text = text[2:]
	fmt.Println(word, text, len(word)+len(text))
	for _, part := range []string{"a=1", "bb=22"} {
		eq := 0
		for part[eq] != '=' {
			eq++
		}
		key, value := part[:eq], part[eq+1:]
		fmt.Println(key, value)
	}
}
