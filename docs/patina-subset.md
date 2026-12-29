# The patina subset

This page is the specification of the Go that `gopatina build -patina`,
`-emit-rust` and `-patina=check` accept today, and of the ownership rules the
borrow checker applies to it. Anything not listed here is rejected with a
Go-style error that names the construct, never translated approximately.
The feature matrix is in [compat.md](compat.md); the design and the later
phases are in [RFC 0001](rfcs/0001-gopatina.md).

Every program under [`testdata/golden`](../testdata/golden) is built both
ways in CI, with `go build` and with `gopatina build -patina`, and both
binaries must print the same output and exit with the same status. Every
program under [`testdata/reject`](../testdata/reject) must be rejected with
the exact error committed beside it.

## The pipeline

1. **Front end.** `go/build` selects the package's files with the `patina`
   build tag set, `go/parser` parses them, and `go/types` type-checks them at
   the language version of the module's `go.mod`.
2. **Subset checker** (`internal/subset`). Rejects every construct outside
   this page, and plans how errors become `Result`.
3. **Borrow checker** (`internal/borrow`). Decides who owns each value,
   which parameters are borrowed, and which values are moved or copied;
   rejects what it cannot express without changing what the program does.
   `-explain` prints every decision it made on its own.
4. **Code generator** (`internal/emit`). Writes a cargo crate: readable,
   rustfmt-clean Rust 2024, byte-for-byte deterministic, with
   `gopatina-manifest.sha256`.
5. **Build.** `-patina` runs exactly `cargo build --release --locked` on the
   crate. rustc's borrow checker verifies the result; a rustc error is a
   GoPatina bug.

## Language

| Area | Supported in phase 1 |
| --- | --- |
| Packages | `package main` with `func main()`, or another package as a library crate ([Libraries](#libraries)), any number of files, and the packages it imports: of its own module, of other modules and of the standard library, translated from their Go source; only what `main` and the `init` functions reach is translated ([RFC 0009](rfcs/0009-packages.md)); `math/bits` intrinsics give gc's results |
| Imports | `fmt`, `strings`, `errors`, `os`, `io`, `slices`, `bytes`, `time` (only the functions and types below) |
| Types | every integer type (`int`, `int8` to `int64`, `uint`, `uint8` (`byte`) to `uint64`, `uintptr`, `rune`), `float32`, `float64` ([RFC 0008](rfcs/0008-integer-and-float-types.md)), `bool`, `string`, slices of supported types, named struct types, named types of the basic and slice types (`type Op int`, `type Path []int`, [RFC 0007](rfcs/0007-named-types-and-aliases.md)) and type aliases, `error` (an interface value, see [Errors](#errors)), `io.Writer` (as a parameter), interface types: named and literal, embedded, `any` ([RFC 0012](rfcs/0012-interfaces.md); see [Interfaces](#interfaces)), `time.Duration` with its constants and its methods `String`, `Nanoseconds`, `Microseconds`, `Milliseconds`, `Seconds`, `Minutes`, `Hours`, `Truncate`, `Round` and `Abs` (RFC 0011: a provided type, its methods in Rust with Go's behaviour) |
| Declarations | functions and methods, `init` functions (run in source order before `main`), package-level variables in Go's initialization order ([RFC 0010](rfcs/0010-package-variables.md)) (on structs and on named non-struct types), struct types, named types, type aliases, constants (typed, untyped, `iota`), local variables, and types and aliases declared inside a function (see below the table) |
| Statements | assignment (`=`, `:=`, `op=`, tuple assignment), `++`/`--`, `if`/`else` with an init statement, `for` (3-clause, condition, infinite), `for range` over slices, strings and integers, `switch` (with and without a tag, several values per case, `default` anywhere), type switches (`switch v := x.(type)`, with `nil`, concrete and interface cases and several types per case), `break`, `continue`, `return` |
| Expressions | arithmetic, comparison, logical and bitwise operators, shifts (by a constant or a run-time count: Go's 0 or −1 at and past the width, and Go's panic for a negative count), string concatenation, indexing of slices and strings, struct and slice literals, numeric conversions, `[]byte(s)`, conversions to interfaces (`any(x)`, implicit ones), method calls (also through an interface), type assertions (`x.(T)` and `v, ok := x.(T)`), `&x` and `*p`; Phase 2 adds [read-only slice suffix arguments](#read-only-slice-suffix-arguments) |
| Built-ins | `len`, `append` (as `s = append(s, ...)`, including `s = append(s, t...)` and `b = append(b, "text"...)`, and as `return append(s, ...)`, the shape of strconv's Append functions, which is `s = append(s, ...)` then `return s` when `s` is the function's own variable (a local, a parameter or a named result), no function literal uses it, its address is not taken, and no other result of the `return` mentions it; RFC 0023, step 2), `make` for slices, `panic` with a string, an error (its `Error()`; for a nil error Go's `panic called with nil argument`), a value with a `String` or `Error` method, or a named string type (printed `main.T("s")`, as Go's runtime does), with each line after the first indented by a tab, as Go prints it, `min` and `max` (Go 1.21, integers only) |
| Pointers | borrows (`p := &x`, `p := &T{...}`, pointer parameters and receivers) and, [RFC 0013](rfcs/0013-pointers.md), pointers that escape: returned, stored in fields and variables, reassigned, compared, `nil`; see [Pointers](#pointers) |
| `fmt` | `Print`, `Println`, `Printf`, `Sprint`, `Sprintln`, `Sprintf`, `Fprint`, `Fprintln`, `Fprintf` (to an `io.Writer` parameter, `os.Stdout` or `os.Stderr`), `Errorf`; verbs `%v %d %s %t %f %g %x %X %c %q %%` (`%q` of a string, or of a value printed through its `String` or `Error` method, with a width and the `-` flag: Go's `strconv.Quote`, by the Unicode tables of the Go release the crate was made with) (`%g` of a float, without a precision or the `+` or `0` flag) with the `-`, `+` and `0` flags, a width and a precision; `%x` and `%X` also of strings and `[]byte` and with the `#` flag; values and slices of a named type printed through its `String` or `Error` method (where the method cannot panic); a width on a slice pads each element, as in Go; struct values with plain `%v` (and `Print`, `Println`, `Sprint`), as `{f1 f2 ...}`, when every field is of a printable basic type, a slice of one, or such a struct (not a field `fmt` prints through a method, nor a pointer or interface field; nor `%#v` or a width, which Go applies to each field), and with `%+v`, as `{Name1:f1 Name2:f2 ...}`; a pointer to such a struct with no `String` or `Error` method, at the top level of what is printed, as `&{...}`, or `<nil>` for nil (inside a slice or a struct `fmt` prints an address, which is refused); `%T` of a variable, a field of one, or a constant, as Go names its type; `fmt.Print(f())` and `fmt.Println(f())` of a call with several results, as a statement; interface values with `Println`, `Sprintln`, `Fprintln` and plain `%v` and `%T`. `runtime.GOOS` and `runtime.GOARCH` are constants of the target Go builds for; the rest of `runtime` is refused |
| Other functions | `strings.Contains`, `HasPrefix`, `HasSuffix`, `Index`, `Join`, `Repeat`, `TrimSpace`, and (RFC 0011) `ToLower`, `ToUpper`, `EqualFold`, `Split`, `Cut`, `TrimPrefix`, `TrimSuffix`, `ReplaceAll`, `IndexByte`; `errors.New`, `Is`, `As`, `Unwrap`; `os.Exit`; `len(os.Args)` and `os.Args[i]`, each argument a string that may not be valid UTF-8 (RFC 0024); `data, err := os.ReadFile(name)`, its error an `*fs.PathError` with Go's text (`open name: no such file or directory`), on linux and darwin, in a program that does not call `errors.Is`, `As` or `Unwrap` or assert an error to another interface (Go's error wraps a `syscall.Errno`, which is not modelled), and, when `name` may not be valid UTF-8, an error only compared with nil or printed by `Printf` or `Fprintf` with `%v` or `%s`; `slices.Clone`, `bytes.Clone`; (RFC 0011) `math.Sqrt`, `Abs`, `Floor`, `Ceil`, `Trunc`, `Copysign`, `Signbit`, `IsNaN`, `IsInf`, `Inf`, `NaN`, `Float64bits`, `Float64frombits`, `Exp` (Go's own algorithm for each target: amd64's with or without FMA, as the processor has it, and arm64's), `Log` (amd64's assembly; on arm64 Go's own code as gc compiles it there), `Sin` and `Cos` (Go's own code, fused where gc fuses it for the target: all of it on arm64, the polynomials' outer adds from GOAMD64=v3), `Pow` (Go's own code, with the target's `Exp` and `Log`) and the math constants, each giving Go's result bit for bit, NaNs included, on amd64 and arm64 |

**Types declared inside a function.** A type or alias declared inside a function body is moved out to the
package before anything else sees the program: Go names it as it names a
package-level type (`%T` and `%#v` print `main.kv` for both), and it has no
methods, so the program means the same. It keeps its own position for every
message. It is moved only when its name means the same everywhere, and is
refused otherwise, with the reason:
- when anything else in the package has its name (another type, a variable,
  a constant, a function, an import, a name a dot import brings in, in any
  scope, a local type of the same name in another function included) or a
  predeclared identifier has it;
- inside a generic function, where it is one type per instantiation;
- when its type uses something else declared inside a function, such as a
  constant array length, or a local type that is refused.

**Labeled `break` and `continue` (RFC 0023, step 2).** A label on a `for`
or `range` loop is a Rust loop label (`'outer: for ...`), and `break L` and
`continue L` are `break 'outer` and `continue 'outer`, from any depth:
inner loops, a `switch` or type switch case before its end, a `select`
case. `continue L` runs L's post statement, as Go does, and not those of
the loops it leaves. The label is the Go name in snake case, with an
underscore after a Rust keyword (`'loop_`) and a number when another label
of the function already has that name. The borrow checker follows each
`break L` and `continue L` to its own loop. A label on any other statement
and `goto` are refused.

**Closures (RFC 0018, step 1).** `f := func(...) {...}` in a function body,
called only (never passed, returned, stored or compared), later in the same
function. It is a Rust closure that borrows the variables it uses from the
enclosing function. Its parameters are numbers or bools, its result a number,
bool or string, or none, and the variables it uses from the enclosing
function are local numbers or bools. Its body has no function literal, no
`defer`, no package-level variable and no call of the program's own
functions. While it is still to be called, the function may not change a
variable the closure reads, nor use one it changes; a call inside a loop
keeps it live to the end of that loop.

**Captures passed in (RFC 0018, step 7).** When the function does use, between
two calls, a variable the closure changes, the closure may instead take that
variable in and hand it back: `let flush = |mut buf: Vec<u8>| -> Vec<u8> {
...; buf };` and `buf = flush(buf);` at each call, or a bare `flush(buf);`
when the variable is not read again. This is done when every use of the
closure is a call standing as a statement of its own, the closure has no
result and its body no `return`, and each such variable is a number, a bool,
or a slice of them that stays a `Vec` (RFC 0021). Such a closure may also
borrow a slice that stays a `Vec` and a local map of a supported type, and
index or `delete` from a map it captures.

**Function-typed parameters (RFC 0018, step 2).** A parameter of type
`func(...) R`, with the types step 1 takes, is a generic `impl Fn(...) -> R`,
or `impl FnMut` when a closure passed to it changes what it captures. The
function only calls it. Its argument is a function of the program, a closure,
or a function literal written in the call. The crate binds that literal just
before the statement, so the call must be the statement, an assignment's
value or a returned value, and the statement may not otherwise use a variable
the literal changes, nor change one it reads. With `impl FnMut`, `f(f(x))`
is refused, since Rust would borrow `f` twice at once.

**Returned closures and function values (RFC 0018, step 3).** A function
whose only result is of function type (with the types step 2 takes) returns
`Box<dyn FnMut(...) -> R>`. Each of its returns is a function literal,
written `Box::new(move |...| ...)`: the closure owns the numbers and bools it
captures, moved in, so each call of the function makes a state of its own
(Go's closure over a variable of a function that has returned). A local
variable defined by a call of such a function holds that box. It is only
called, or passed to a parameter of function type (lent `&mut`). Copying it,
reassigning it and comparing it with nil are refused: one owner.

**Goroutines and channels (RFC 0002, step 1).** `go f(x)` and
`go func() {...}()` start a thread (`rt::go`); channels of numbers, bools and
strings are `rt::Chan`, with Go's semantics: an unbuffered send waits for its
receiver, a buffered one for room, `close`, `v, ok := <-ch`, `range`, `len`
and `cap`, many senders and receivers, and directions in parameter types.
A goroutine gets its own copy of what it uses, and a channel's handle, so
neither it nor the function that started it may change a variable it uses
afterwards; the arguments of `go f(...)` are constants, variables, or `len`
or `cap` of one. When every goroutine waits on a channel, the program prints
Go's "fatal error: all goroutines are asleep - deadlock!" and exits with
status 2; a goroutine that sleeps (`time.Sleep`) or computes is never
counted as waiting. A panic in a goroutine ends the program as Go's does.
Channels in struct fields come in a later step.

**Atomic values (RFC 0002, step 3a).** A local `var x atomic.Int32`
(`Int64`, `Uint32`, `Uint64`, `Bool`) of `sync/atomic`, used only through
`Add`, `Load`, `Store`, `Swap` and `CompareAndSwap`, is shared with the
goroutines that use it, as a WaitGroup is: an `rt::Atomic*` over
`std::sync::atomic`, every operation `SeqCst`, as Go's memory model orders
them. Atomics elsewhere (fields, globals, `atomic.Value`, `atomic.Pointer`,
the `atomic.AddInt64` functions) are refused for now.

**A Mutex owning the fields it guards (RFC 0002, step 3b).** A struct with
one `sync.Mutex` field, `type C struct { mu sync.Mutex; n int }`, is
guarded: its other fields (numbers, bools, strings and slices of them, for
now) belong to the mutex, and in Rust the type is `rt::Mutex<CFields>`, a
handle a clone of which is the same value, as goroutines share a Go struct
through a pointer. Every use of a guarded field is between `c.mu.Lock()`
and `c.mu.Unlock()` in one block, or after `c.mu.Lock()` with
`defer c.mu.Unlock()` in a function's own body: in Rust a guard, taken and
dropped exactly where Go locks and unlocks. A `Lock` waits as Go's does, and
counts as asleep for the deadlock check, so a program Go reports as
deadlocked is reported the same way. While the lock is held, a call of a
function value or an interface's method, whose body the checker cannot see,
is refused, as are a `return` or `break` that would leave the mutex locked
in Go, and a call deferred after the `Unlock`.

The one use without the lock: in `main`, after a `wg.Wait()` whose
WaitGroup counted every goroutine the program starts (each by `wg.Go`, or
by `go func() { defer wg.Done(); ... }()` right after `wg.Add(1)`), with no
goroutine started after it. No other goroutine can be live then, and the
simple statement that uses the field takes the lock for itself. A guarded
struct is a local variable or a method's (pointer) receiver, used through
its fields and methods.

**select and timers (RFC 0002, step 2).** `select` takes a case that can go,
one at random among several, as Go does, or `default` when none can; its
cases receive (`<-ch`, `v := <-ch`, `v, ok := <-ch`) or send, and a select
without `default` is asleep until one can. `time.After(d)` and
`t := time.NewTimer(d)` (with `t.C` and `t.Stop()`) give a timer's channel,
received from to drop the time: a goroutine waiting for a timer is never
asleep. A `break` that leaves a select, a case assigning to existing
variables, and the time a timer gives are refused for now.

**sync.WaitGroup (RFC 0002, step 1b).** A local `var wg sync.WaitGroup`, used
through its methods `Add`, `Done`, `Wait` and `Go` (Go 1.25), and by the
goroutines that use it, is an `rt::WaitGroup`, shared as a channel is;
`defer wg.Done()` works in a function and in a goroutine's literal. A
`Wait` with nothing left to wake it is Go's deadlock. Passing `&wg` to a
function, and a WaitGroup in a field, a parameter or a package-level
variable, are refused for now.

**Sorting.** `slices.Sort`, `slices.IsSorted`, `sort.Ints`, `sort.Strings`,
`sort.IntsAreSorted` and `sort.StringsAreSorted` work on slices of integers
and strings (named types of them too): Rust's `sort` and `is_sorted` give
Go's order, since equal integers or strings are the same. Slices of floats
are refused (Go orders a NaN first; Rust's sort needs a total order), as is
`slices.SortFunc` for now.

`sort.Slice(s, func(i, j int) bool {...})` sorts a local slice variable of
any element type with a function literal, in Go's order even where `less`
does not tell elements apart: the runtime runs Go's own `pdqsort_func`
(`sort/zsortfunc.go`) over the positions, calling `less` with the indexes
Go calls it with, in the same order and as many times, then moves the
elements into place. The literal may read the slice and change other
variables as any closure passed to a parameter may (RFC 0018, step 2); it
may not change the slice. A slice of a package-level variable or a field,
a `less` that is not a literal, and a slice whose capacity the program
observes (RFC 0021) are refused, by name.

**Calls from closures (RFC 0018, step 6).** A function literal may call the
program's functions and methods, as any function does: the borrow checker
sees each call's effects through the callee's summary. A call of an
interface method of the program inside a literal is refused, since its
callee is not known; a deferred literal still calls only prints and math
(its no-panic rule), and a goroutine's literal may not reach, through what
it calls, a package-level interface value, which patina mode keeps per
thread.

**Arrays.** `[N]T` of numbers, bools, strings, or arrays of them, is a
Rust array `[T; N]`: a value, copied whole by an assignment, a call and a
return as Go copies it (cloned for strings). Its zero value, literals with
`[...]` and keyed elements (`{1, 3: 4}`), indexing (Go's index panics),
`len` (a constant), `==`, printing (`[1 2 3]`, nested `[[1 2] [3 4]]`) and
`range` work as in Go; a `range` with a value variable over an array the
body changes reads a copy taken when the loop starts, as Go does. Arrays of
other types, of named types, a range over a pointer to an array, and verbs
other than `%v` on an array are refused for now.

**Package-level variables goroutines share (RFC 0002, step 3c).** A
changed package-level number, bool or string that a goroutine reaches,
through any function or method it calls, is one value for every thread, an
`rt::Shared` static behind a lock that each read and write takes and
releases within the call. The program orders its accesses with channels or
a WaitGroup, as a race-free Go program must. Others stay thread-local.

**Closures over strings (RFC 0018).** A function literal may take strings,
use and change strings of its enclosing function, and return them. A string
parameter is a `&str` (a literal, `impl Fn(&str)` and `Box<dyn FnMut(&str)>`
all borrow it), copied where the body keeps it; a string the closure uses
from its enclosing function is borrowed, and copied where the body hands it
on, since the closure may run again; a string a returned closure uses is
moved in, so a parameter it uses is owned. A deferred literal still takes
only numbers and bools.

**Math functions as values (RFC 0018).** `math.Pow`, `Log`, `Exp`, `Sin`,
`Cos`, `Sqrt`, `Floor`, `Ceil` and `Trunc` may be passed to a parameter of
function type, as in `compute(math.Pow)`: each is the runtime function a
call of it uses (`rt::pow`), which gives Go's result bit for bit. Other
functions of the standard library are refused as values for now.

**Recursive closures (RFC 0018, step 4).** `var f func(...) R`, then one
`f = func(...) R {...}` whose literal uses nothing of its enclosing function
but `f` itself, is a nested Rust `fn`, which can call itself. A call of `f`
before the assignment (a nil function in Go) and a second assignment are
refused.

**Deferred closures (RFC 0018, step 5).** `defer func() {...}()` runs the
literal when its function returns, or as a panic unwinds through it, in
Go's order among the function's other deferred calls. It owns copies of the
numbers and bools it uses, so it may not change them, nothing may change them
after the `defer`, and it may not be deferred inside a loop. Its body may not
do anything that can panic (a second panic while one unwinds aborts a Rust
program): no index or slice, no division, remainder or shift by a variable,
and no calls but `fmt.Print`, `Println`, `Printf`, the `Sprint` family,
`math` and conversions between numbers. Deferring a literal with parameters
or arguments is refused.

**recover (RFC 0020).** `recover()` called directly by a deferred function
literal stops the panic being recovered and returns its value, as `%v`
prints it, or nil; it may be compared with nil, printed, or held in
`r := recover()` for those. The function that defers it runs its body under
`rt::recovering` (`catch_unwind`); after a recovered panic it returns as Go's
does, its named results as they are and the zero value of an unnamed one,
and prints nothing. Its results are numbers, bools, structs of them or
unnamed strings; a program that recovers panics only with strings and
errors, whose recovered values print as their panics do. `recover` anywhere
else (where Go's returns nil) is refused.

**Maps (RFC 0019, step 1).** A local variable of type `map[K]V`, with `K` a
string, an integer or a bool and `V` a number, a bool or a string, made where
it is declared by `make` (with a constant size, or none) or a map literal, is
an `rt::Map`: a `HashMap` with a fixed hasher. Reading `m[k]` gives the zero
value for a missing key, `v, ok := m[k]` says whether it is there, and
`m[k] = v`, `+=`, `-=`, `*=`, `++`, `--`, `delete` and `len` work as in Go.
Printing a map sorts its keys, as `fmt` does, so the output never depends on
the order of the hash table. The variable has one owner: it is only indexed,
passed to `delete` or `len`, or printed. Copying it, passing it to a
function, a nil map (`var m map[K]V`), maps in parameters, results and
closures, and float keys are refused for now (maps in fields come with step
4, below).

**Package-level maps and struct values (RFC 0019, step 2).** A package-level
map variable made by a map literal where it is declared, which nothing
changes (no assignment to an element, no `delete`), is a `LazyLock` static
built once, and read as a local map is. Map values may also be named
structs of numbers and bools (`map[string]Vertex`); a read hands out a
copy, as Go does. A changed package-level map, one made by `make`, and a
nil one are refused.

**Range over a map (RFC 0019, step 3).** `for k, v := range m` visits the
entries in the hash table's order (`m.iter()`, or `m.keys()` or `m.values()`
for one of them). Go leaves the order unspecified and randomizes it on every
range, so a program cannot depend on it; patina mode's order is fixed for a
build, but may change with the Rust release, so its tests, like Go programs,
only print what does not depend on it. A body that changes the map it
ranges over (an element, or `delete`) is refused (RFC 0019, decision 5), as
is a range over another package's map, for now.

**Maps in struct fields (RFC 0019, step 4).** A named struct's field may be
a map step 1 takes. Every literal of the struct makes it, by `make` or a map
literal, so it is never nil: a struct with a map field has no zero value in
patina mode (`var s S`, `new(S)`, `make([]S, n)`, an array of them, a field
or a named result of that type are refused). The field is used as a local
map is: indexed, written, ranged over (without changing it, through the
field or a method of the struct), passed to `delete` or `len`, or printed;
it is never copied or reassigned. Copying the struct moves it, as with a
slice field, since Go's copy would share the map. A map field may be one a
`sync.Mutex` guards (RFC 0002, step 3b).

**go of a method (RFC 0002, step 3b).** `go c.M(args)` starts a goroutine
on a method of the program without results, of a local struct a
`sync.Mutex` guards: the goroutine gets a clone of its handle, the same
value, as Go's gets `&c`, and the arguments are evaluated at the `go`
statement.

**Goroutines sharing a closure (RFC 0002 with RFC 0018).** A goroutine's
literal may use a closure `f := func(...) {...}` of its function that
changes nothing it uses, and uses only numbers, bools, strings and handles
(channels, WaitGroups, atomic values, structs a `sync.Mutex` guards). The
closure is a `move` closure owning clones of those handles, and each
goroutine takes a clone of it, which uses the same handles, as Go's
goroutines share the one closure. A closure that changes what it uses is
refused, by name.

**Generic functions and types (RFC 0022, steps 1 and 2).** Before the
checks run, each instantiation of a generic function or type of the
program's own package is written out as an ordinary function or type,
named after it and its type arguments (`Index[int]` is `Index_int`, in
Rust `index_int`; `Pair[string, int]` is `Pair_string_int`, in Rust
`PairStringInt`). A type's instance has each of the type's methods
written out for it, so it has Go's method set and satisfies the
interfaces Go says it does. `%T` and panics print Go's own name for it,
`main.Pair[string,int]`. An instance of a generic type alias is an alias. The package
is then type-checked again, so every rule here applies to each instance as
to the program's own code. A refusal in an instance points at the generic
source and names the instance (`in Index[[]byte]`). A constant converted to
a type parameter, `T(100)`, stays a run-time value as in Go: an identity
function of the type argument, `#[inline(always)]` in Rust. A generic
declaration nothing instantiates gives no Rust, and nor does a constraint
only generic code uses. These are refused, by name:
- a type argument declared inside a function;
- more than 512 instances in a program;
- generic code another package instantiates;
- a library's exported generic API.

The standard library's `slices.Index`, `slices.Contains`, `slices.Reverse`,
`slices.Max`, `slices.Min`, `cmp.Compare` and `errors.AsType` are written
out the same way, as the Go of their standard-library source
(`errors.AsType` as `errors.As` with a target of its own), so each instance
is translated like the program's own code (RFC 0022, step 3). `slices.Max`
and `slices.Min` of floats are refused, by name: Go's `max` and `min` take a
NaN and order -0 below +0.

**Capacity and nil slices (RFC 0021, step 1).** A local slice or
parameter of numbers, bools or strings whose capacity or nil-ness the
program observes (`cap(s)`, `s == nil`, `s != nil`, `s = s[i:j]`) is an
`rt::GoSlice`. That choice follows the slice through the calls of the
program's functions it is passed to. The slice keeps Go's backing array
and capacities, growing as Go's `growslice` does. Every other slice stays
a `Vec`. An append into such a slice is translated only where gc's escape
analysis (Go 1.27.4, or the package's `gc-escapes.txt` record of it)
grows it on the heap. A three-index slice (step 3) and the other uses
are refused, by name. `s = s[:0]` (or `s[0:0]`) into a local slice
observes nothing, since it reaches no further than the length: on its own
it leaves the slice a `Vec`, and is `s.clear()`, which keeps the buffer
for the next append as Go keeps the array.

**Views of a slice's array (RFC 0021, step 2).** `t := s[i:j]` of such a
slice is an `rt::View`, a shared borrow of the whole array with a window
of its own. Its capacity reaches the end of the array, as in Go, and
`u := t[i:j]` views the same array. A view is read with `len` and `cap`,
indexed, ranged over, printed, compared with nil, and passed to a
function. A function that takes a view takes views, and a slice passed to
it is lent as one. The slice may not change while a view of its array is
still used: between the view's declaration and its last use, or in a loop
that uses the view without declaring it. Such a change is refused, by name.
So are appending to a view or reslicing it, returning one, passing one to
a goroutine, and keeping one in a struct.

**Three indexes and views written through (RFC 0021, step 3a).**
`s = s[i:j:k]` ends the slice's capacity at `k`, so the next append that
needs room reallocates, as in Go, and `t := s[i:j:k]` is a view whose
capacity ends there. Go's panics for bounds out of range are kept,
in Go's order. A view written through, `t[i] = x` or `t[i]++`, is an
`rt::ViewMut`, a mutable borrow of the array: its writes are the array's.
Nothing else may use the array while it is still used: neither the slice
nor another view of its array. It may be read and passed to a function
that takes views, lent as one. A view of a view, or a parameter, written
through is refused, as is a view of a view written through. A view, read
or written through, lasts to the end of the statement of its last use.

**Strings sliced, and slice expressions passed to functions (RFC 0023,
step 2a).** `s[i:j]` of a string checks its bounds as Go does, the high
bound first, and panics with Go's messages. Where it is read (an
argument, a print, a comparison) it is a `&str` of `s`, and where it is
kept it is an owned copy, which Go's sharing of the bytes cannot tell
apart. A slice of a string not proven ASCII may cut a UTF-8 sequence, as
Go allows: it is an `rt::GoStr` (RFC 0024, below). `f(s[i:j])` of a
slice, a view or a local array lends `f` a view of the array for the call.
A parameter that only reads takes it as `&[T]`, one that writes its
elements as `&mut [T]`, and `j` may reach the capacity, as in Go. A
function that keeps or replaces its argument, or observes its capacity,
cannot be given one, and is refused by name.

**Strings that may not be valid UTF-8 (RFC 0024, step 1).** A Go string
holds any bytes, a Rust `String` only valid UTF-8. `string(b)` of a
`[]byte`, a slice of a string not proven ASCII, and the local variables
and parameters they are stored in or passed to, are `rt::GoStr`: the
bytes as Go has them, compared and ordered by bytes. Every other string
stays a `String` or a `&str`. A GoStr may be stored in a local variable,
passed to or returned from a function of the program, measured, indexed,
sliced, concatenated, compared with any string, ranged over (an invalid
byte is U+FFFD, of width 1, as in Go), and converted to `[]byte`. It may
be printed by fmt's `Print`, `Sprint` and `Fprint` families with `%v`,
`%s`, `%q`, `%x` and `%X`, the bytes as gc writes them (step 2). Storing
one in a field, an element, a map or a global, capturing one in a
closure, and a method or function value that takes or returns one, are
refused by name for now, as are `strings` functions and flags or widths
on its verbs. A string field of the program's own struct types may hold
one too, an `rt::GoStr` field, and a closure may capture one. A value
holding such a field may not become an interface value, which is how fmt
prints it. The elements of a slice or array, and the keys and values of
a map, may hold one too: a container type whose strings may hold such
bytes has `rt::GoStr` strings everywhere in the package, so a value of
that type may not come from or go to another package (`strings.Split`,
`strings.Join`, `os.Args`) or become an interface value. A package-level
string variable may hold one too, stored by its initializer or by any
assignment: a static when nothing changes it, a thread-local cell when
the program does, one value behind a lock when a goroutine reaches it;
and the slices, arrays, maps and structs a package-level initializer
fills hold `rt::GoStr` strings where they need to. `-explain` lists each
GoStr and the value that made it one.

**Arrays, copy and more (RFC 0021, step 3b).** A view may be of a local
array of numbers, bools or strings, `t := primes[1:4]`: the array's
elements are its backing array, under the same rules. A view may be
declared with `var t []T = s[i:j]`, and viewed again from the slice it
views, `t = s[i:j]`. A slice may be assigned `make(...)` or a literal.
`copy(dst, src)` of two slice variables of numbers, bools or strings
copies as many elements as both have and returns the count. Into a view,
it makes the view one written through. `slices.Equal` compares slices of
those elements, and a slice of slices of them prints as Go does,
`[[0] [1 2]]`.

Not supported yet, each with its own error: goroutines, channels and
`select` beyond the steps of RFC 0002 below, maps beyond step 1 of RFC 0019 (below), closures and function values beyond step 1 of
RFC 0018 (below), the interface
cases listed under [Interfaces](#interfaces), generics other than RFC 0022's step 1 (below), `defer` other than of a print or a function literal (below), labels other than a loop's
(below) and `goto`, `fallthrough`, a `break` that leaves a `switch` before the end of its case,
slicing (`s[i:j]`) other than the self-reslices and the views of RFC 0021, steps 1 to 3a (below), arrays other than those below, package-level variables of slice type
that the program changes (and the other cases RFC 0010 lists), embedded fields,
variadic functions, the other built-ins
(`copy`, `new`, `clear`, ..., and `cap` other than of a channel or of a slice RFC 0021, step 1 takes), `min`/`max` with float arguments, functions without
a body (assembly), and complex numbers.

`defer fmt.Print(...)`, `Println` and `Printf` of numbers, strings and
booleans run as in Go: their arguments are evaluated at the `defer`
statement, and the prints run last first when the function returns, also
when a panic unwinds through it, before Go's panic message; `os.Exit` skips
them. Deferring a call other than a print or a function literal (Deferred
closures, below) is not supported yet; `recover` is (below).

Float arithmetic gives the bits of the default `go build` for the same
target, also where gc fuses a multiply and an add into one rounding (arm64,
and amd64 from `GOAMD64=v3`; go-rust-disconnects.md, entry 35): GoPatina
asks gc where it fuses and fuses there. Not supported yet on those targets,
each with its own error: a multiply-add gc fuses inside a function body it
inlines, and one whose multiply is neither an operand of the `+` or `-` nor
held in a local set once to it (`p := a * b`, then `p + c`; another
assignment, `&p` or a closure using `p` is refused) but, say, `x/4` or a
call; and every float `+` and `-` when gc's report is not available.
From go1.28 on amd64 at `GOAMD64=v3`, a float converted to `uint64`,
`uint` or `uintptr` (or a type of one) is refused where gc reports that it
fuses the conversion's hidden `x - 2^63` with a multiply (issue #285): the
multiply may be the operand, a local holding it, or a value gc's SSA
forwards from elsewhere, such as a slice literal's element, which the
source does not show; so GoPatina refuses the conversion rather than guess
where the product came from. When gc's report is not available there, or
the target is not known, every such conversion of a float that is not a
constant is refused. Conversions to `uint32` and smaller, of a sum, of an
integer, or of a constant compile as before, and under go1.27 none of
these is refused, since gc fuses no amd64 subtraction there.

A NaN whose bits `math.Float64bits` reads has gc's bits on the target, also
where rustc would fold it (go-rust-disconnects.md, entry 36). Not supported
yet: a float `+` or `*` (or `+=`, `*=`) of two values that may both be NaN
whose bits are read, since gc may swap such operands.

## How Go values become Rust values

| Go | Rust |
| --- | --- |
| `int`, `int64` / `int8` / `int16` / `int32` / `uint8` / `uint16` / `uint32` / `uint`, `uint64`, `uintptr` | `i64` / `i8` / `i16` / `i32` / `u8` / `u16` / `u32` / `u64` |
| `float32` / `float64` / `bool` | `f32` / `f64` / `bool` |
| `string` | `String` (owned), `&str` (a borrowed parameter) |
| `[]T` | `Vec<T>` (owned), `&[T]` or `&mut [T]` (a borrowed parameter) |
| `struct` | a `struct` deriving `Clone, Default, PartialEq` (and `Copy` when every field is) |
| `type T U` (U not a struct), `type A = B` | `type T = R;`, the underlying type's Rust type; methods of `T` are functions `t_m(recv, ...)` taking the receiver first (RFC 0007) |
| `*T` | `&T` or `&mut T`; `p := &T{...}` owns the value |
| `(T, error)` | `Result<T, Iface>` (see [Errors](#errors)) |
| `io.Writer` | `&mut dyn std::io::Write` |

Go's integers wrap on overflow, so emitted crates turn Rust's overflow checks
off in every profile; a signed division by a value that is not a constant
uses `wrapping_div` and `wrapping_rem`, so `math.MinInt64 / -1` wraps as in
Go. A panic, including an index out of range or a division by zero, prints
`panic: <message>` to standard error and exits with status 2, as Go does.
Floats print with Go's formatting (`rt::Float`), slices print as `[a b c]`,
and `%x` of a negative number prints a minus sign, all as in Go.
Go 1.21's `min` and `max` are supported for integers (`std::cmp::min` and
`std::cmp::max`, folded from the left for more than two arguments); calls with
float arguments are rejected rather than translated with Rust's NaN rules.

`int` is 64 bits, as on every target patina mode builds for. Converting a
float that does not fit to an integer is implementation-specific in Go;
patina mode uses Rust's `as`, which saturates.

## Ownership: what the borrow checker decides

Values fall into four kinds:

- **Copy**: numbers, booleans, structs of them. Copied, as in Go.
- **Value**: strings, and structs of strings and Copy values. One owner;
  copying one never changes a program's meaning, because nothing in it can
  be changed through another copy (Go strings are immutable).
- **Shared**: anything holding a slice. Two Go copies share the backing
  array, so a change through one is seen through the other. A Rust copy
  would not share it, so the checker never copies these on its own.
- **Pointers**: borrows of a variable, or, when they escape, boxes with
  one owner (see [Pointers](#pointers)).

Each parameter and receiver gets a mode from what the function does with it:

| What the function does | Mode | Rust |
| --- | --- | --- |
| only reads it | shared borrow | `&T`, `&str`, `&[T]`, `&self` |
| changes memory the caller shares (elements, `*p`, `p.X`) | exclusive borrow | `&mut T`, `&mut [T]`, `&mut self` |
| keeps it (stores, returns or hands it on), or changes its own copy | owned | `T`, `mut x: T`, `self` |

At every hand-off (an assignment, an owned parameter, a `return`, a literal
field or an `append`), the checker moves the value when nothing uses it
afterwards, and otherwise copies it when a copy keeps Go's meaning:

- a Value is always copied (cloned);
- a Shared value is copied only into a function that neither keeps it nor
  changes what it shares, so the copy dies before anyone could tell;
- an element of a slice is never moved out: a Value element is copied, a
  Shared one is rejected.

Otherwise the program is rejected, with both lines and a fix, for example
[`testdata/reject/ownership`](../testdata/reject/ownership/want.txt):

```text
./main.go:33:2: m.Body is changed after m was handed to out.Queue on line 32
        out.Queue(m)     // line 32: out.Queue keeps m
        m.Body[0] = 'D'  // line 33: this also changes the copy out.Queue kept, which shares m.Body's memory
    patina mode does not copy m on its own: a copy would not share that memory, so the program could behave differently
    if out.Queue should keep the original, hand it a copy: Message{To: m.To, Body: bytes.Clone(m.Body)}
    or finish using m before handing it over
```

It also rejects, in Go terms:

- using a variable while a pointer to it is still in use;
- passing a variable to a call together with a later argument that changes
  it (when the earlier argument is a string, the checker copies it first
  instead, and when the later argument only reads a number, it computes the
  arguments into variables first, as Go evaluates them);
- reading a variable and changing it in operands whose order Go leaves
  unspecified (`fmt.Println(c.N, c.Next())`);
- a range loop over a slice that both appends to it and changes it, or
  replaces it; and copying a Shared element out of a range loop that then
  changes it.

Within one expression, such as the operands of `+` or an `if` condition,
a read of a variable, or of a place under one (a field, an element, `*p`),
before a call that changes it reads the changed value: gc makes an
expression's calls before it reads the variables. The Go spec leaves that
order unspecified; GoPatina matches gc. The generated Rust makes such calls
first, into locals (`let call = add(&mut a, 10); a.n + call`), a
`switch` tag's before the `match`, an `else if` condition's inside its
`else`, and a loop condition's each time round, before its test:
`loop { let call = ..; if x + call >= 20 { break; } .. }`, the post
statement still run before each `continue`; and a `case` expression's in
an `else` of the cases before it, when Go comes to it.

A range loop over a slice that the body does not change iterates over a
borrow of it; one that the body changes iterates over the indices of the
length it had when the loop started, as Go does.

### Read-only slice suffix arguments

`read(s[i:])` can pass a temporary view without copying if it is a
standalone call to a local function with one `[]int` parameter and no
results. `s` must be a `[]int` local or parameter; `i` must be an `int`
local or parameter, or an integer literal or named integer constant that
fits `int`. The callee may read the length or elements, range over or
print the slice, or forward it to another proven reader. It cannot write
through the view, reassign it, or keep it after the call. See the
[slice suffix RFC](rfcs/0004-read-only-slice-suffix.md) for the exact rules.

The view ends when the call returns. It uses `len(s)`, not capacity, so
`i == len(s)` is empty (including `i == 0` on a nil slice), and a dynamic
out-of-bounds start panics before the callee runs. Explicit high bounds,
three-index slices, saved views, and computed bounds are not supported.

`gopatina build -patina -explain` (or `-emit-rust -explain`) lists every
decision: each parameter's mode with the reason, each move and each copy.

## Errors

`error` is an interface ([RFC 0012](rfcs/0012-interfaces.md)): an error value
is an `Iface` like any other, so it can be stored, passed, compared, kept in
fields and slices, printed, switched on and asserted, and any type with an
`Error() string` method can be one. `errors.New` and `fmt.Errorf` make
values of Go's `*errors.errorString`, each equal only to itself.

A function whose last result is `error` returns `Result<T, Iface>`:

- `return v..., nil` is `Ok(...)`; `return zero values..., e` with an error
  that cannot be nil (`errors.New`, `fmt.Errorf`, a value of a concrete
  type, or the `err` of the enclosing check) is `Err(e)`; `return zero
  values..., err` with an error that may be nil is `Ok` or `Err` by its
  value; `return f(...)` passes `f`'s `Result` on. A value returned with an
  error that is or may be non-nil must be the zero value, so a caller sees
  exactly what Go's caller sees, with one exception: a value other than the
  zero value with a non-nil error (`return -1, errors.New(...)`, or a
  package-level sentinel error that nothing changes) is allowed when no
  caller can read it. Every call must check its error at once: it is
  propagated (`?`); or it is `if v, err := f(); err != nil { ... }` with a
  body that does not read `v`; or it is a check whose body ends with
  `return`, `break`, `continue` or `panic`; or all its values are `_`. The
  `Err` drops the value, which Go's caller never reads there either. A call
  that keeps the error, `return f(...)`, or `f` used as a value is refused.
- A call whose error is checked at once (`v, err := f()` followed by
  `if err != nil { ... }`, or `if v, err := f(); err != nil { ... }`) is a
  `match`, and `if err != nil { return ..., err }` is Rust's `?`.
- Any other call keeps its error as a value: its results are split into
  the values, zero when the error is not nil, and the error.

The provided `errors` API ([RFC 0011](rfcs/0011-provided-packages.md)):
`fmt.Errorf` with one `%w` of an error variable makes Go's `*fmt.wrapError`;
`errors.Unwrap`, `errors.Is` and `errors.As` (to `&v` for a local `v` of an
interface or error type) follow Go's errors package, through the wrapped
errors and the program's own `Unwrap() error` and `Is(error) bool` methods.

Package-level variables of an interface type that nothing changes, such as
sentinel errors (`var ErrNotFound = errors.New("not found")`), are
thread-local statics initialized in Go's order, read as copies of the
value; one that the program changes, or an interface value inside a
package-level struct or slice, is not supported yet.

Not supported yet: a precision on an error printed with `%v` or `%s`, an error result
that is not the last, more than one `%w` in a format and error types with
`Unwrap() []error` (`errors.Join`'s form), and `errors.As` in a program with
an error type that has an `As` method.

## The crate

`gopatina build -emit-rust -o dir ./pkg` writes:

| File | |
| --- | --- |
| `Cargo.toml` | edition 2024, `rust-version = "1.85"`, no dependencies, the reproducible release profile (`codegen-units = 1`, `debug = false`, `strip = true`, `incremental = false`) |
| `Cargo.lock` | for `--locked` |
| `rust-toolchain.toml` | Rust beta-2026-12-27, minimal profile, the target |
| `.cargo/config.toml` | the explicit target (from `GOOS`/`GOARCH`) |
| `src/main.rs` | the program, with the Go comments |
| `src/rt.rs` | the runtime support it uses, and nothing else |
| `gopatina-manifest.sha256` | the sha256 of every other file, for `sha256sum -c` |

`-o` defaults to `rust` in the package directory, and gopatina refuses to
write into a directory that holds files it did not write.

`gopatina verify ./pkg` emits the package twice into different directories
and requires identical manifests, then builds it through the `-patina` path
and with plain `cargo build --release --locked` in another directory, and
requires byte-identical binaries. CI runs it on every golden program.

Targets: `linux/amd64` and `linux/arm64` (the `-gnu` targets), `darwin/amd64`,
`darwin/arm64`, `windows/amd64`, `windows/arm64`. With `-static`, linux/amd64
and linux/arm64 build Rust's musl targets instead: fully static binaries,
linked by `rust-lld` with Rust's own musl runtime, so no C toolchain is
needed. That is opt-in for now; see RFC 0001's amendment and
bench/results/2026-11-27-allocators.md.

## Interfaces

[RFC 0012](rfcs/0012-interfaces.md). GoPatina compiles the whole program,
so it knows every type ever converted to an interface: an interface value
is one enum of those types, `Dyn`, held by value
(`Iface = Option<Dyn>`, `None` for a nil interface, or `Option<Box<Dyn>>`
where a dynamic value can hold an interface value), and a method call
through an interface is a `match` on it. A copy of an interface value only
read while its source does not change is a borrow of the source
(`let b = &a;`); any other copy is a clone, as Go copies it.

A pointer converted to an interface moves into it: the interface owns
the object ([RFC 0017](rfcs/0017-one-owner.md)), and `x.(*T)`,
`errors.As(err, &q)` and a type switch's `case *T:` binding borrow it
(`Option<&T>`, or `Option<&mut T>` where the program changes through it).
A pointer converted while it is still used, a field's pointer converted,
and a copy of an interface value holding a pointer while the original is
still used would give the object two owners, and are errors. A nil
pointer variable may be converted and still used.

Supported: interface types (named, literal, embedded, `any`) whose methods
take and return supported types; converting values of the program's own
types, the basic types and slices to them, explicitly or implicitly;
method calls through them (a nil interface panics as in Go); `==` and
`!=` (two values of an uncomparable type panic as in Go); `x.(T)` and
`v, ok := x.(T)` to concrete and interface types, with Go's panics;
type switches; interface values in variables, parameters, results, struct
fields and slices; `Println` and plain `%v` and `%T` of them.

Not supported yet, each with its own error:

- interface methods with a parameter that holds a slice (in Go the callee
  shares it), or with `error`, `io.Writer` or pointer parameters or results;
- converting a provided type (`time.Duration`), a type whose `String` may
  panic, or a struct with a field `fmt` prints through a method;
- `Print`, `Sprint` and `Fprint` of an interface value (they put spaces
  between operands by their dynamic types), and flags, widths and verbs
  other than `%v` and `%T` on one;
- a `switch` on an interface value (as opposed to a type switch), and a
  type switch with an init statement;
- package-level variables holding an interface value that the program
  changes, or inside a struct or slice;
- `errors.As` to a pointer type in a program with its own `Unwrap`
  method;
- interfaces with type sets (generic constraints), and method values.

## Libraries

[RFC 0014](rfcs/0014-library-crates.md). A package other than `main`,
given to `gopatina build -emit-rust`, becomes a Rust library crate that a
Rust project depends on like any other: its exported functions, methods,
structs, constants and sentinel errors are `pub` items with Rust types.
Strings and slices are taken as `&str` and `&[T]` when the function only
reads them, and as `String` and `Vec<T>` when it keeps them; results are
owned. A function whose last result is an `error` returns
`Result<T, Error>`, where `Error` is an opaque Go error that prints its
`Error()` text and compares as Go's `==`; an exported sentinel error is a
function, `pub fn err_not_found() -> Error`. The crate's `api.txt` lists
every `pub` signature and, under each function, every parameter it takes
ownership of and why. The crate is named after the last element of the
package's import path (`-crate-name` overrides it), versioned with
`-version vX.Y.Z`, and a workspace using it sets
`[profile.dev.package.<crate>] overflow-checks = false`, since Go's
integers wrap.

Not supported yet in a library, each with its own error: `init`
functions; package-level variables the library changes or initializes by
calling the program; exported variables other than sentinel errors; and,
in the API, interfaces other than `error`, pointers that escape, and
`error` anywhere but a function's last result (a parameter or an exported
field).
`gopatina build -patina` of a library is refused: it has no binary.

## Pointers

[RFC 0013](rfcs/0013-pointers.md). A pointer that only lends a variable to
a call stays a borrow, as before. A pointer type `*T` some pointer of which
escapes (is returned, stored in a field, reassigned, compared, set to
`nil`, or held by a package-level variable) is a heap pointer, and every
object has one owner ([RFC 0017](rfcs/0017-one-owner.md)).

**Owned pointers** ([RFC 0016](rfcs/0016-owned-pointers-and-cycle-collection.md)).
A heap pointer is a plain `Option<Box<T>>`, a `Box` with one owner,
`None` for `nil`, as Rust writes a pointer that may be absent; no runtime
type stands between, and no reference count. A use that would give an
object a second owner is an error naming the use, why, and how to write
it; a pointer type whose one owner cannot be inferred yet is not
supported yet, with the reason. Its pointers
are only ever new (`&T{...}` or a function's result), moved once into the
variable, field or result that owns them, and then only read through,
tested for `nil` and lent to functions; `T` is a struct of numbers,
booleans, strings and heap pointers, declared in any package of the
program. That is a tree built and then read.
A parameter or receiver that is lent one is an `Option<&T>`; a read
through it is `n.unwrap().f`, through a variable or field
`p.as_ref().unwrap().f`, a lend `p.as_deref()`, and `p == nil` is
`p.is_none()`. Two owned pointers compare by address, as Rust compares
references, and comparing is only a read of both: `std::ptr::eq(a, b)`
for two never `nil` (`&*b` for a `Box`, the `T` it owns),
`a.is_some_and(|p| std::ptr::eq(p, b))` where one may be, and
`a.map(std::ptr::from_ref) == b.map(std::ptr::from_ref)` where both may
be. Two owners are never equal; an owner and a borrow of it are. Unwrapping `None` is Go's nil dereference, with Go's panic
message. Such a tree can only be built by nested new pointers, so a chain
is never deeper than the calls that built it, and Rust's own drop frees
it.

**Pointers never nil** ([RFC 0017](rfcs/0017-one-owner.md), step 2).
Where the program shows that an owned pointer is never `nil`, it is held
without the `Option`, as Rust writes it:

- a function whose every `return` is a new pointer (`&T{...}`, `new(T)`,
  a call of such a function, or a local variable holding one) returns a
  `Box<T>`, and `Some(...)` wraps it where an `Option` holds it;
- a local variable declared from such a value, never assigned again and
  never compared with `nil`, is a `Box<T>`;
- a parameter or receiver that the function only reads through or lends,
  never compares with `nil` or assigns, and reads through before anything
  else it does could be seen (in Go's order: an expression's calls first)
  is a `&T`, and a method with such a receiver takes `&self`. A caller
  holding an `Option` unwraps it at the call, which panics exactly where
  Go's callee would. So every call must pass it with nothing to see after
  it among the arguments (only constants and variables), or pass a
  pointer that is itself never `nil`, and never pass `nil` itself.

`if p != nil { ... }`, for an owned pointer `p` that may be `nil` (a
variable, a parameter or a field of one), is `if let Some(p) =
p.as_deref() { ... }`, the body reading through the binding;
`if p != nil && c { ... }` with no `else` nests `if c` inside it (Rust
1.85, the crates' oldest, has no let chains). The binding is not made
when the body assigns the variable, returns or stores `p` itself, or
tests it again.

**Changes through an owned pointer** ([RFC 0017](rfcs/0017-one-owner.md),
step 3). A number, boolean or string field changed through an owned
pointer (`p.v = x`, `p.v += x`, `p.v++`) keeps the type owned. The
change is made in place, as Rust does through an exclusive borrow. A
parameter or receiver that the function changes through, directly or by
lending it to a function that does, is a `&mut T`, or an
`Option<&mut T>` where it may be `nil`, and a method that changes its
receiver takes `&mut self`. A variable written through is
`p.as_mut().unwrap().v = x`, and the body of `if p != nil` that changes
`p` binds it with `as_deref_mut()`. An `Option<&mut T>` is reborrowed
(`as_deref_mut()`) where it is used again, and moved at its last use.

A call that lends a pointer to be changed while another argument reads
it, `f(n, g(n))` or `f(n, n.v)`, computes that argument first, as a
statement does for any pointer, and other fields of the same variable
do not overlap (`f(w.left, w.right.v)`). Two uses are errors, each naming
the line, why, and the rewrite:

- lending one object twice to a call that changes it through one of them
  (`n.m(n)`, `f(n, n)`, `f(n, n.next)`): two names for it while it is
  changed;
- assigning a parameter another pointer: the parameter holds a borrow of
  the caller's object, which a new object cannot replace; a new local
  variable can.

**Moves** ([RFC 0017](rfcs/0017-one-owner.md), step 4). An owned
pointer held in a local variable moves to a new owner when it is assigned
to another variable (`b := a`, `b = a`, `var b = a`), to a field
(`x.next = head`), or given to a new pointer's literal
(`&T{next: head}`). From there its old name is dead: using it is an
error that names the line it moved on, until the variable is assigned
again. A field may also be assigned a new pointer
(`t.next = &T{...}`), which frees the old one. In Rust these are plain
moves (`x.next = head;`, `head = Some(x);`). A struct type whose
pointers are moved into its fields can form a chain longer than any call
depth, so it gets the `Drop` a Rust programmer writes for a linked list:
the links taken out one at a time in a loop (with a stack of links for
two or more such fields), and its literals name every field, since a type
with a `Drop` has no `..Default::default()`.

**Temporary borrows** ([RFC 0017](rfcs/0017-one-owner.md), step 5). A
local variable that only ever holds a pointer another place owns (it is
assigned a variable, a field read through one, or `nil`, and at least
once something other than `nil`), and that only reads through it (fields
read, methods that only read, tests for `nil`, lent to functions that
only read it, assigned to another such variable) borrows it, as Rust's
`let mut p = head.as_deref()` does: an `Option<&T>`. Its owner keeps the
object, and is still usable after the borrow's last use. `for p :=
head; p != nil; p = p.next { ... }` is Rust's `while let Some(n) = p {
...; p = n.next.as_deref(); }`, the body reading through the binding.
Changing or moving the owner while the borrow is still in use is an
error, as in Rust: "head is changed on line 9 while p, a borrow of it,
is still in use on line 10". A borrow given another borrow (`end = p`)
shares what that one borrows, so moving on to the next node is no
change to the owner.

**Takes** ([RFC 0017](rfcs/0017-one-owner.md), step 6). A pointer moved
out of a field into a local variable (`l := t.left`, `l = t.left`, `var
l = t.left`) whose very next statement in the same block assigns that
field again (`t.left = nil`, `t.left = &T{...}`) is a take: the variable
owns the object, and the field never names it meanwhile. Rust writes
`let l = t.left.take();`, which leaves `None`, so a refill with `nil` is
already done; another value is stored after it.

**Slices of owned pointers** ([RFC 0017](rfcs/0017-one-owner.md), step
7). A struct whose pointers have one owner may hold a slice of them in a
field (`Kids []*Node`): a `Vec<Option<Box<T>>>` owning each. `x.f =
append(x.f, ...)` pushes new pointers or moves local ones in
(`x.kids.push(Some(...))`). An element is read, changed in place and lent
by index (`x.kids[i].as_ref().unwrap().v`), and through elements of
elements, and an element is given a new pointer (`ps[0] = leaf(7)` is
`ps[0] = Some(leaf(7))`). The value of a `range` over the slice borrows
each element in turn (`for k in &x.kids`), and it must be a temporary
borrow: one kept elsewhere would give the element two owners, an error.
A cycle, such as vertices whose edges point back at them, has no single
owner, and is refused once its types are owned
(`testdata/reject/owned_graph_cycle`).

**Second owners are errors** ([RFC 0017](rfcs/0017-one-owner.md)). A
use that gives an object a second owner, which one owner per object
cannot express, is an error naming the use and how to write it with one:

- a pointer copied out of a place and kept, `k0 := root.Kids[0]` changed
  through, `[]*Node{root, root.Kids[1]}`, `ps[0] = root` with `root` used
  after, one tag stored in every leaf, a ring closed through `Prev` and
  `Next` (`testdata/reject/owned_aliases_kept`);
- a range variable that keeps or changes through an element;
- a variable's address held in a variable, field or literal while the
  variable is still used by name (`cp := &cx`, then `cx` beside `cp`:
  `testdata/reject/owned_address_kept`);
- a borrow a function lends back kept in a field or literal
  (`testdata/reject/owned_returned_borrow_kept`). Kept in a local, it is a
  borrow of the argument's variable, `keepC := hold(&c)` as
  `let keep_c = hold(Some(&mut c))`, and a change to `c` while `keepC` is
  in use is the borrow checker's error
  (`testdata/reject/owned_returned_borrow_addr`).

A local that only reads through a pointer another place owns is a
temporary borrow, and may be compared with nil or with another pointer
(`for p := head; p != stop; p = p.Next`). A local that changes through
one, a `&mut` borrow, is not supported yet, and the error says so. An
interface value owns the pointer it is given ([Interfaces](#interfaces)).

**Field addresses lent** ([RFC 0017](rfcs/0017-one-owner.md)). The
address of a field of data inside an owned pointer's box, lent to a call
that keeps nothing (`inc(&p.n)`, `(&p.in).Inc()`, `p.in.Inc()`), is
Rust's `inc(&mut p.n)` and `p.r#in.inc()`; through a pointer that may be
nil, `inc(&mut q.as_mut().unwrap().n)`. Rust unwraps such a pointer whole
to lend its field, so another argument that reads through it is computed
first, as Go evaluates it (`let arg = q.as_ref().unwrap().next...;`, a
string's as a copy), and one that changes it is an error
(`testdata/reject/owned_lend_through_nil`). The field's pointer type must
not escape elsewhere in the program: an escaping `*int` makes every
`&x.f` of type `*int` a pointer into a struct, not supported yet.

**Value methods of types holding a slice** ([RFC 0017](rfcs/0017-one-owner.md)).
Go's copy of a value holding a slice shares the slice. So a value method
called through an owned pointer (`p.Total()`, `ns.Set(9)` on a named
slice) borrows the box's value rather than cloning it: `&self` where the
method only reads, `&mut self` where it changes the slice's elements
(`s.clear()`, `nums_set(&mut ns, 9)`). A value method that keeps or
returns its receiver still copies it, and keeps the type shared.
`*p` of such a value may be printed (`fmt.Println(*ns)`).

**Walking to a returned borrow** ([RFC 0017](rfcs/0017-one-owner.md)).
A function may walk from its pointer input to the node it returns: a
local only ever given the input, a field of itself (`p = p.Next`) or
`nil`, and only read through, compared and returned, is a borrow of the
input all the way, and returning it lends the input back:
`func find(head *Node, v int) *Node` is
`fn find(head: Option<&Node>, v: i64) -> Option<&Node>`, walking with
`p = p.unwrap().next.as_deref()`. A walker that changes through the node
it holds, a `&mut` walk, is not supported yet.

**Kept parameters** ([RFC 0017](rfcs/0017-one-owner.md), step 8). A
parameter that its function keeps (returns, moves into a variable, a
field, a literal or a slice, or passes to a parameter kept in turn) is
moved in: an `Option<Box<T>>` by value, `mut` where the function changes
through it. Its caller gives it a new pointer, a local variable or kept
parameter (dead from there: a later use is the use-after-move error), or
the field the call's result is assigned back to, taken out for the call
(`t.left = insert(t.left.take(), v)`). A take may also move into a field
(`n.next = s.top.take(); s.top = n`). A search tree's insert and a stack's
push read as Rust writes them.

**Local slices of owned pointers** ([RFC 0017](rfcs/0017-one-owner.md)).
A local variable or parameter of type `[]*T` owns its elements as a
field's slice does: a `Vec<Option<Box<T>>>` built by a literal of new
pointers or moved locals (`vec![Some(...), ...]`), appended to
(`s.push(Some(x))`), changed in place and lent by index, and lent whole
(`&[Option<Box<T>>]`, ranged over with `for n in ns`). A copy of such a
slice that is still used is an error: Go's copy shares the elements, so
each would have two owners.

**Struct values owning pointers** ([RFC 0017](rfcs/0017-one-owner.md)).
A struct of the program that is not behind a pointer, and whose fields
are owned pointers, slices of them and plain data, owns its pointers as a
Rust struct owns its `Box` fields: built by a literal, given new pointers
in its fields, lent, returned and moved whole. It may also be a field of
an owned pointer's struct (`o.In.Back = &Outer{}` is
`o.r#in.back = Some(Box::new(..))`); storing an object in such a field
inside itself (`o.In.Back = o`) is a cycle, refused
(`testdata/reject/owned_struct_value_cycle`). A copy of one that is still
used is an error, as for a slice of pointers: each pointer would have two
owners.

**The address of a local value handed on** ([RFC 0017](rfcs/0017-one-owner.md)).
A local struct value whose address is returned, assigned, put in a
literal or appended moves into a new box at the `&` when nothing uses it
after: `n := Node{V: 1}; n.Name = "n"; return &n` is
`let mut n = Node { .. }; n.name = ..; Some(Box::new(n))`. Until the `&`
it is a plain local, read and changed through its fields. The `&` must be
its only one, and must not run again with the value already moved: not in
a loop or function literal the value is declared outside of. Each of
several names declared together takes its own box (`a, b := "a", "b";
return &a, &b`), unless one call gives them all (`a, b := f()`). A local
slice of data moves the same way when nothing else uses it
(`ns := Ints{1, 2}; return &ns` is `vec![1, 2]`); through its pointer it
is indexed (`(*p)[i]` is `p[i]`), changed in place and measured
(`len(*p)`). An `&x` given to a parameter that its callee keeps, with
nothing using `x` after, moves the same way: `keepIn(h, &tt)` is
`keep_in(&mut h, Some(Box::new(tt)))`. Other addresses of locals still
make the type shared.

**Local borrows** ([RFC 0017](rfcs/0017-one-owner.md)). A pointer to a
local, `p := &x`, that the function uses itself (through `*p` and `p.f`,
by a method with a pointer receiver, or lent to a function that keeps
nothing) and never assigns, returns or stores is a Rust borrow of `x` for
its life: `let p = &mut x` where something changes through it, `&x` where
it only reads. While `p` is still in use, `x` is not: changing `x` is an
error, and so is reading it beside an exclusive `p` that is used again
after. A print that reads a place through `p` and then `x`, as in
`fmt.Println(p.N, x.N)`, reads `p.N` into a local first
(`let n = p.n; println!("{} {}", n, x.n)`), so the borrow ends before `x`
is read, as Go's copy of the argument already does:

```
./main.go:24:17: n is used on line 24 while m, a borrow of it, is still in use on line 25
    m changes n through its borrow, so n cannot be used until m's last use (RFC 0017)
    finish with m before n is used, or use n through m
```

**Returned borrows** ([RFC 0017](rfcs/0017-one-owner.md), decision 4). A
function or method that returns one of its pointer inputs, or a place
through it (`n.Next`, `n.Kids[0]`, `*pp`), on every path or `nil`, and
otherwise only reads through that input, lends it back: Rust's
`fn second(n: &Node) -> Option<&Node> { n.next.as_deref() }`. The caller's
result is a borrow of its argument, not a new owner, so the argument stays
the owner and the result is held only while the argument is not changed.
Where Rust's elision would not tie the result to that input (a function
with more than one borrowed input, or a method lending back a parameter,
not its receiver), the lifetime is named:
`fn after<'a>(a: Option<&'a Node>, b: &Node) -> Option<&'a Node>`. A
function that changes through the input it lends back, or lends it to a
call, or whose caller changes through the result, lends it exclusively:
`fn bumped(n: &mut Node) -> Option<&mut Node>`. The caller's result is then
a local borrow of the argument, as `p := &x` is: the argument is not used
while the result is.

Moving a pointer out of an element, a slice of pointers held in a
package-level variable, and a field handed to a keeper without being
refilled are not supported yet: those are later steps. `-explain` notes
that each struct type's pointers have one owner.

A statement that reads through a heap pointer and calls the program makes
its calls first, as gc does. Dereferencing `nil` panics with Go's message,
`runtime error: invalid memory address or nil pointer dereference`, and
exit status 2; a method call on a nil pointer works until the method
dereferences it.

Slices of pointers (`[]*T`) are vectors of heap pointers. A pointer to a
named type of the program can be an interface's dynamic type: method calls
through the interface, assertions (`x.(*T)`), type switches, `==` (which
compares the pointers), `%T`, `errors.As` into a `*T`, and a nil `*T` in a
non-nil interface, all as in Go.

A pointer is printed only through its type's `String` or `Error` method
(directly, in a slice, or in an interface), because Go prints any other
pointer by its address. The method may dereference its receiver: for a nil
pointer, Go's fmt prints `<nil>` when the method panics, and so does patina
mode (the one place it catches a panic).

Not supported yet, each with its own error:

- a pointer into a struct field or a slice element that escapes (`&x.f`,
  `&s[i]` returned or stored), and a pointer to a pointer variable that
  escapes;
- printing a pointer whose type has no `String` or `Error` method, or an
  interface value that can hold one; and a pointer to a type other than a
  named type of the program in an interface;
- converting `*T` to an interface where `T` holds a slice and has value
  methods (a call would run on a copy that does not share its elements);
- a pointer type whose objects would have more than one owner, with the
  use that gives them a second one;
- calling, through a heap pointer, a value method that changes its copy
  of a value holding a slice;
- a condition that reads through a heap pointer and calls a function of
  the program, and a package-level pointer variable that the program
  changes;
- a package-level variable holding pointers in a slice, an array or a
  struct;
- the address of a range variable that escapes.

With one owner per object, no cycle of pointers can form, and Rust's own
drop frees every object when its owner goes.

