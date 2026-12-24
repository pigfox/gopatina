# Go feature support in patina mode

This matrix lists Go language features and their status in patina mode
(`-patina`, `-emit-rust` and `-patina=check`). Default mode supports
everything the installed Go toolchain supports, because it is the Go
toolchain.

Phase 1 supports a defined subset, specified in
[patina-subset.md](patina-subset.md). A feature that is not supported is
rejected with a message naming it, and the Go version that introduced it
where that helps ([RFC 0003](rfcs/0003-toolchain-compatibility.md#the-go-side)).
The "Planned phase" column refers to the roadmap in
[RFC 0001](rfcs/0001-gopatina.md#roadmap).
Where Go and Rust semantics differ, and the plan for each difference, is in
[go-rust-disconnects.md](go-rust-disconnects.md).

Status values: **supported** (implemented and tested), **partial**
(supported within the limits in the notes), **planned** (on the roadmap),
**open** (needs an RFC), **excluded** (not planned).

| Feature | Introduced | Status | Planned phase | Notes |
| --- | --- | --- | --- | --- |
| Functions, multiple return values, named results | Go 1.0 | supported | 1 | Not variadic functions |
| Integers, booleans, strings | Go 1.0 | supported | 1 | Every integer type (RFC 0008), wrapping on overflow as in Go; shifts by a constant or a run-time count, with Go's results and panic; strings sliced, `s[i:j]`, with Go's bounds panics (RFC 0023, step 2a); a string that may not be valid UTF-8 (`string(b)` of a `[]byte`, a slice that may cut a UTF-8 sequence) is an `rt::GoStr` of Go's bytes, stored, passed and returned, measured, indexed, sliced, concatenated, compared, ranged over (U+FFFD for an invalid byte, as Go), converted to `[]byte`, and printed by fmt with `%v %s %q %x %X` (RFC 0024, steps 1 and 2); in struct fields and closure captures (the containers, first run); in slice and array elements and map keys and values (second run), where a container type's strings are all `rt::GoStr` or none are, so such a type may not also come from or go to another package; in package-level variables and what their initializers fill (third run) |
| Floating point | Go 1.0 | partial | 1 | `float64` and `float32`, printed as Go prints them; float-to-integer conversions as gc does them (measured on amd64; arm64 untested); `complex64`/`complex128` are planned |
| Structs, methods | Go 1.0 | supported | 1 | Value and pointer receivers; not embedded fields |
| `if`, `for`, `switch` | Go 1.0 | supported | 1 | Labeled `break` and `continue` of a `for` or `range` loop (RFC 0023, step 2); not `fallthrough`, `goto`, a label on another statement, or an unlabeled `break` before the end of a case |
| Constants, `iota` | Go 1.0 | supported | 1 | Typed by named types too |
| Named types, type aliases | Go 1.0, Go 1.9 | partial | 1 | Of the basic and slice types and of structs, with methods, conversions and `fmt`'s `String` and `Error` (RFC 0007); not of maps, functions, channels, interfaces, pointers or arrays; declared inside a function too, when nothing else in the package has its name, outside a generic function |
| Pointers | Go 1.0 | partial | 1, 2 | Borrows (`&x`, `&T{}`, parameters, receivers), and pointers that escape (RFC 0013: returned, stored in fields, reassigned, compared, `nil`) as boxes with one owner (RFC 0017), a second owner an error; slices of pointers; `*T` as an interface's dynamic type; printing through `String`/`Error` (Go's `<nil>` for a nil pointer); not yet escaping `&x.f`/`&s[i]`, or printing a pointer without such a method (Go prints its address) |
| Slices | Go 1.0 | partial | 1, 2 | `make`, `append` (assigned back, `s = append(s, ...)`, or returned, `return append(s, ...)`, RFC 0023 step 2), `len`, indexing, range, and [read-only `s[i:]` arguments](patina-subset.md#read-only-slice-suffix-arguments); `s = s[:0]` of a local slice, a `Vec`'s `clear` when nothing else observes its capacity; `cap`, `s == nil` and `s = s[i:j]` of local slices and parameters of numbers, booleans and strings, with Go's capacities (RFC 0021, step 1; an append whose slice gc keeps on the stack is refused); views `t := s[i:j]` read while `s` is unchanged, passed to functions that take views (step 2); three-index slices `s = s[i:j:k]` and `t := s[i:j:k]`, and views written through while nothing else uses the array (step 3a); views of local arrays, `var t []T = s[i:j]`, `s = make(...)` and a view viewed again, `copy`, `slices.Equal` and printing slices of slices (step 3b); a slice expression passed to a function that reads or writes its elements, a view of its array lent for the call (RFC 0023, step 2a); not yet one passed to a function that keeps it, writing through a parameter that takes views, or appending to a view |
| Arrays | Go 1.0 | partial | 2 | `[N]T` of numbers, booleans, strings, or arrays of them, as Rust arrays: values copied whole, indexed, ranged over and printed as Go does ([patina-subset.md](patina-subset.md#language)); not arrays of other types, named array types, a range over a pointer to an array, or verbs other than `%v` |
| Maps | Go 1.0 | partial | 2 | RFC 0019: local maps with string, integer or bool keys and number, bool or string values, made by `make` or a literal; reads, `v, ok`, assignments, `delete`, `len`, range, printing in Go's sorted order; package-level maps and maps in struct fields; not nil maps, copying or passing a map, maps in parameters, results or returned closures, or float keys |
| Closures | Go 1.0 | partial | 2 | RFC 0018: function literals that borrow what they use, function-typed parameters, returned closures and function values, recursive and deferred closures, closures over strings, calls of the program's functions from closures; a closure called only as a statement takes in and hands back a number, bool or `Vec` slice the function uses between its calls (step 7); captures follow ownership rules, and what the borrow checker cannot prove is refused by name |
| `defer` | Go 1.0 | partial | 2 | Prints, function literals (RFC 0018, step 5), `mu.Unlock()` and `wg.Done()` (RFC 0002), run last first, also while a panic unwinds; not a deferred call of another function |
| `error` values | Go 1.0 | partial | 1, 2 | Interface values (RFC 0012): stored, compared, printed, custom error types; functions return `Result`; `%w`, `errors.Is`, `As` and `Unwrap`, sentinel errors (package-level error variables nothing changes) ([patina-subset.md](patina-subset.md#errors)) |
| `panic`, `recover` | Go 1.0 | partial | 2 | `panic` exits with status 2 and Go's message; `recover()` called directly by a deferred function literal stops the panic and returns its value (RFC 0020), for panics with strings and errors |
| Interfaces, type switches | Go 1.0 | partial | 2 | RFC 0012: interface types, conversions, method calls, `==`, assertions, type switches, `%v` and `%T`; `error` included; not pointers as dynamic types, or the other cases in [patina-subset.md](patina-subset.md#interfaces); `io.Writer` parameters are supported |
| Goroutines, channels, `select` | Go 1.0 | partial | 3 | RFC 0002: `go f(x)`, `go func() {...}()` and `go` of a method as threads; channels of numbers, booleans and strings with Go's semantics, including its deadlock message; `select` and timers; goroutines sharing a closure or package-level variables; not channels in struct fields |
| `sync` package | Go 1.0 | partial | 3 | RFC 0002: `sync.WaitGroup`, a `sync.Mutex` field guarding its struct's fields, and `sync/atomic`'s `Int64`, `Uint32`, `Uint64` and `Bool` |
| Generics (type parameters) | Go 1.18 | partial | | RFC 0022, steps 1 and 2: generic functions and types of the program's own packages, each instance written out as an ordinary function or type (a type's with all its methods, so it satisfies the interfaces Go says it does, and %T prints Go's name for it), with constraints `any`, `comparable`, `cmp.Ordered`, unions and methods, and type arguments inferred or explicit; a generic declaration nothing instantiates gives no Rust. Step 3: `slices.Index`, `Contains`, `Reverse`, `Max` and `Min` (not of floats), `cmp.Compare` and `errors.AsType`, each written out as its standard-library source. Not yet the standard library's other generic functions, generic code another package instantiates, or a library's exported generic API (decision 6) |
| `min`, `max` built-ins | Go 1.21 | partial | 1 | Integers only; float calls are rejected, as Rust's NaN rules differ |
| `clear` built-in | Go 1.21 | planned | 2 | |
| Per-iteration loop variables | Go 1.22 | supported | 1 | Without closures the difference cannot be observed |
| Range over integers | Go 1.22 | supported | 1 | |
| Range over functions (iterators) | Go 1.23 | open | | |
| Generic type aliases | Go 1.24 | partial | | RFC 0022, step 2: each instance an alias of the type it stands for, `type Vec[T any] = []T` |
| Package-level variables | Go 1.0 | partial | 1 | Read-only ones of every supported type, changed numbers, booleans, strings and structs of them, in Go's initialization order (RFC 0010); not changed slices, not their address, not slices or structs holding pointers |
| Programs of several packages | Go 1.0 | supported | 1 | Every package translated from source, only what `main` reaches (RFC 0009) |
| Library packages | Go 1.0 | partial | 1 | A package other than `main` as a Rust library crate whose `pub` API is the exported items, with `api.txt` (RFC 0014); not `init` functions, changed package variables, or interfaces and escaping pointers in the API |
| Standard library | Go 1.0 | partial | 1, 4 | `fmt` printing, a few `strings` functions, `errors.New`, `os.Exit`, `os.Stdout`, `os.Stderr`, `len(os.Args)` and `os.Args[i]`, `os.ReadFile` (not on windows, and not beside `errors.Is`, `As` or `Unwrap`), `slices.Clone`, `slices.Equal`, `slices.Index`, `slices.Contains`, `slices.Reverse`, `slices.Max` and `slices.Min` (integers and strings), `cmp.Compare`, `errors.AsType`, `bytes.Clone`, sorting (`slices.Sort`, `sort.Ints`, `sort.Strings` and their checks, and `sort.Slice` of a local slice with a function literal, in Go's order), `math` functions such as `Sqrt` and `Pow` bit for bit, `time.Duration`, `time.Sleep`, `time.After` and timers, `sync`, `sync/atomic`, `runtime.GOOS`; not yet `io/fs`, `iter`, `path`, `unicode/utf8` and most others |
| `unsafe` | Go 1.0 | excluded | | RFC 0001 open question 7 |
| `reflect` | Go 1.0 | excluded | | |
| cgo | Go 1.0 | excluded | | Rust crate interop instead (phase 4) |
| `runtime.SetFinalizer`, `runtime.GC` | Go 1.0 | excluded | | No garbage collector |

This list grows with each Go release; adding a row for every new language
feature is part of supporting that release.
