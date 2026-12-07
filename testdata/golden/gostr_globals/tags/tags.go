// Package tags keeps a tag that is not valid UTF-8 in a package-level
// variable that main reads.
package tags

// Fixed is cut inside a UTF-8 sequence, and nothing changes it.
var Fixed = "日本"[:4]

// Size measures Fixed.
func Size() int { return len(Fixed) }
