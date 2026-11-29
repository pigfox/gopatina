// Package borrow is GoPatina's borrow checker (stage 3). It runs on the
// type-checked Go program before any Rust is written, and decides, in Go
// terms, who owns each value: where a value is moved, where it is copied
// (cloned) because Go's meaning requires a copy, and whether each
// parameter, receiver and pointer is a shared or an exclusive borrow. Every
// decision it makes on its own is recorded for -explain. When the program
// shares memory in a way that no safe fix can express, it reports a
// Go-style error instead of guessing.
//
// The rules are in docs/patina-subset.md. rustc's own borrow checker then
// verifies the generated code as the final proof.
package borrow

import (
	"go/types"

	"github.com/pigfox/gopatina/internal/subset"
)

// A Kind says how values of a Go type behave under ownership.
type Kind int

const (
	// Copy values (numbers, booleans, structs made only of them) are
	// copied, as in Go and as with Rust's Copy.
	Copy Kind = iota
	// Value values (strings, and structs of strings and Copy values) have
	// one owner. Copying one is always safe, because nothing inside can be
	// changed through another copy: Go strings are immutable.
	Value
	// Shared values hold a slice, directly or in a field. Two Go copies
	// share the slice's backing array, so a change through one is seen
	// through the other. A Rust copy would not share it, so GoPatina never
	// copies these on its own.
	Shared
	// PointerKind values are borrows of another variable.
	PointerKind
	// Writer is io.Writer, always an exclusive borrow.
	Writer
	// Error is the error type, lowered to Result.
	Error
)

// heapType reports whether a pointer type is a heap type of the program
// being checked or written (RFC 0013); SetHeap sets it. Programs are
// checked one at a time.
var heapType func(types.Type) bool

// SetHeap makes KindOf use the pointer plan of the program being checked
// or written.
func SetHeap(heap func(types.Type) bool) { heapType = heap }

// KindOf returns the ownership kind of t, a type inside the subset.
func KindOf(t types.Type) Kind {
	switch t := types.Unalias(t).(type) {
	case *types.Slice:
		return Shared
	case *types.Array:
		// A value, copied whole as Go copies it: Copy for numbers and
		// bools, cloned for strings (arrays hold no slices).
		return KindOf(t.Elem())
	case *types.Chan:
		// A channel (RFC 0002): a handle a copy of which is the same
		// channel, as in Go, so a copy is always safe.
		return Value
	case *types.Pointer:
		if subset.IsTimer(t) {
			return Value // a handle (RFC 0002, step 2)
		}
		if heapType != nil && heapType(t) {
			// A heap pointer (RFC 0013): copying it copies a reference
			// count, which is Go's copy of a pointer.
			return Value
		}
		return PointerKind
	case *types.Named:
		if subset.IsWaitGroup(t) || subset.AtomicType(t) != "" || subset.Guarded(t) {
			return Value // a handle, as a channel is (RFC 0002, steps 1b, 3a and 3b)
		}
		if t.Obj().Pkg() == nil {
			return Value // error, an interface value (RFC 0012)
		}
		if t.Obj().Pkg().Path() == "io" {
			return Writer
		}
		st, ok := t.Underlying().(*types.Struct)
		if !ok {
			// A named non-struct type (RFC 0007) is held as its
			// underlying type.
			return KindOf(t.Underlying())
		}
		k := Copy
		for i := 0; i < st.NumFields(); i++ {
			k = max(k, KindOf(st.Field(i).Type()))
		}
		return k
	}
	if b, ok := t.(*types.Basic); ok && b.Info()&types.IsString != 0 {
		return Value
	}
	if _, ok := types.Unalias(t).(*types.Interface); ok {
		// An interface value (RFC 0012): its dynamic value cannot be
		// changed through it, so a copy is always the same value.
		return Value
	}
	return Copy
}
