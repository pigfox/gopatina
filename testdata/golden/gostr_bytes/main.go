// Strings that may not be valid UTF-8 (RFC 0024, step 1): string(b) of
// bytes, and slices inside a UTF-8 sequence, are rt::GoStr, their bytes as
// Go has them.
package main

import "fmt"

func countByte(s string, c byte) int {
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] == c {
			n++
		}
	}
	return n
}

func longer(a, b string) bool { return len(a) > len(b) }

// rest changes its own copy of s, so it owns it.
func rest(s string, n int) int {
	for n > 0 && len(s) > 0 {
		s = s[1:]
		n--
	}
	return len(s)
}

func greeting() string { return "hi" }

func main() {
	b := []byte{'g', 'o', 0xff, 0xfe, 'x', 0x80}
	s := string(b)
	fmt.Println(len(s), s[2], s[5], countByte(s, 0xff))
	fmt.Println(s)

	// Slices inside a UTF-8 sequence: "é" is c3 a9, "世" is e4 b8 96.
	word := "café 世界"
	for cut := 0; cut <= len(word); cut++ {
		head, tail := word[:cut], word[cut:]
		fmt.Println(cut, len(head), len(tail), head, tail)
	}
	part := word[4:7]
	fmt.Println(part[0], part[1], len(part), part == word[4:7], part < "z", longer(part, "ab"))

	// Compared bytewise.
	lo, hi := word[3:4], word[4:5]
	fmt.Println(lo == hi, lo < hi, hi > lo, lo != "", lo <= word[3:4], s >= word)

	// A variable that may hold any bytes, from several values.
	var t string
	fmt.Println(len(t), t == "")
	t = "plain"
	fmt.Println(t, countByte(t, 'l'))
	t = string([]byte{})
	fmt.Println(len(t))
	t = word[5:]
	fmt.Println(t, len(t))

	// Values stored into and passed as one: copied, sliced, indexed.
	var u string = s
	u2 := u[2:4]
	fmt.Println(u2, u2[1], len(word[0:4]), word[0:4][3], rest(u, 2), rest(word[3:], 1), rest("abc", 1))
	ascii := "plain text"
	t = ascii[2:]
	fmt.Println(t, countByte("plain", 'l'), countByte(word[1:5], 0xc3), lo == ascii[0:1], lo < greeting())
	t = ascii
	k, m := "kk", 2
	k = string(b)
	fmt.Println(k, m, t)

	// Each kind of invalid sequence, printed as its bytes: a lone
	// continuation byte, 2-, 3- and 4-byte sequences cut short, an overlong
	// encoding of '/', a UTF-16 surrogate, and 0xFF.
	bad := [][]byte{
		{0x80}, {0xbf, 'a'},
		{0xc3}, {0xe4, 0xb8}, {0xf0, 0x9f, 0x98},
		{0xc0, 0xaf}, {0xe0, 0x80, 0xaf},
		{0xed, 0xa0, 0x80},
		{0xff}, {'o', 'k', 0xff},
	}
	for i := 0; i < len(bad); i++ {
		v := string(bad[i])
		fmt.Println(i, len(v), v, v[0], v == string(bad[i]), v < "\u00ff")
	}
}
