package mono

import (
	"strings"
	"testing"
)

// TestLocalAlias checks that a type argument that is an alias declared
// inside a function is written as the type it stands for (RFC 0023, step
// 1): internal/strconv's ftoa32 instantiates shortFloat[F] with
// type F = float32.
func TestLocalAlias(t *testing.T) {
	src := `package main

func Id[T any](x T) T { return x }

func main() {
	type F = float32
	type S = []F
	_ = Id[F](1)
	_ = Id[S](nil)
	_ = Id[*F](nil)
	_ = Id[[2]F]([2]F{})
	_ = Id[map[F]F](nil)
	_ = Id[chan F](nil)
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	for _, s := range []string{"Id[float32]=Id_float32", "Id[[]float32]=Id_slice_float32", "Id[*float32]=Id_ptr_float32", "Id[[2]float32]=Id_array2_float32", "Id[map[float32]float32]=Id_map_float32_float32", "Id[chan float32]=Id_chan_float32"} {
		if !strings.Contains(names(exp), s) {
			t.Errorf("names do not contain %s:\n%s", s, names(exp))
		}
	}
}

// TestUnreached checks the reachability pass of a package other than
// main (RFC 0023, decision 2): an instantiation in a declaration nothing
// reaches from the package's exported functions and types, its init and
// its variables is not refused, and every declaration nothing reaches is
// blanked out with it, while one reached is refused as before. The pass
// gives the same expansion on every run.
func TestUnreached(t *testing.T) {
	src := `package lib

import "strings"

func id[T any](x T) T { return x }

type Exported struct{ n int }

func (e Exported) method() int { return helper(e.n) }

func helper(n int) int { return n }

var Table = []int{helper(1)}

func init() { _ = helper(2) }

// dead and its callers are reached from nothing.
func dead() {
	type local struct{}
	_ = id(local{})
}

func callsDead() { dead() }

const (
	kept    = 1
	notKept = 2
)

var (
	A = kept
	b = 3
	c = id(4)
)

const Max = 9

type hidden struct{}

func Public() int { return helper(kept) + A + len(strings.Repeat("x", Max)) }
`
	first := expand(t, map[string]string{"lib.go": src}, true)
	got := string(first.Srcs["/p/lib.go"])
	for _, gone := range []string{"func dead()", "func callsDead()", "notKept = 2", "func id[", "type hidden"} {
		if strings.Contains(got, gone) {
			t.Errorf("lib.go still has %s:\n%s", gone, got)
		}
	}
	for _, kept := range []string{"func helper(", "func (e Exported) method()", "var Table", "func init()", "kept    = 1", "A = kept", "b = 3", "c = id_int", "const Max = 9", "func Public()", "\"strings\""} {
		if !strings.Contains(got, kept) {
			t.Errorf("lib.go lost %s:\n%s", kept, got)
		}
	}
	again := expand(t, map[string]string{"lib.go": src}, true)
	if string(again.Srcs["/p/lib.go"]) != got {
		t.Error("the expansion differs from one run to the next")
	}

	// Reached, the same instantiation is refused.
	reached := strings.Replace(src, "func Public() int {", "func Public() int { callsDead();", 1)
	fset, fs, info, pkg, srcs := checked(t, map[string]string{"lib.go": reached})
	if _, refusals := Expand(fset, fs, info, pkg, srcs, true); len(refusals) != 1 || !strings.Contains(refusals[0].What, "declared inside a function, local") {
		t.Errorf("refusals = %v", refusals)
	}
}
