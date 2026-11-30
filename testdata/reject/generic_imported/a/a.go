package a

// Map applies f to each element, a generic function another package
// instantiates (RFC 0022 step 1 writes out a package's own instances only).
func Map[T, U any](s []T, f func(T) U) []U {
	var out []U
	for _, x := range s {
		out = append(out, f(x))
	}
	return out
}
