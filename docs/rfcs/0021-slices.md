# RFC 0021: Slicing, capacity and nil slices

- **Status:** Accepted (2026-11-28), with the recommended option on each of
  the six decisions below and the conditions recorded under them. The
  coordinator decided for the project lead. Steps 1 and 2 are built, and
  step 3 in part (see "Step 1 as built", "Step 2 as built", "Step 3a as
  built" and "Step 3b as built" below).
- **Author(s):** GoPatina contributors
- **Created:** 2026-11-28
- **Discussion:** the pull request that adds this file
- **Supersedes / superseded by:** extends [RFC 0004](0004-read-only-slice-suffix.md)
  (read-only `f(s[i:])`); answers the rest of
  [RFC 0001's slice question](0001-gopatina.md#open-questions)

## Summary

Patina mode accepts `s[i:j]` (and `s[i:]`, `s[:j]`, `s[:]`), `cap`, and
`s == nil` for slices. A slice whose capacity a program can observe is an
`rt::GoSlice<T>`: a `Vec<T>` holding the whole backing array, with the
window `start..start+len` that Go's slice header describes, so `cap` and
re-extension (`s[:4]` after `s[:0]`) are exact, and `append` grows it by Go's
own rule. Every other slice stays a plain `Vec<T>`, as today. Reslicing a
variable into itself (`s = s[1:4]`) moves its window. A slice expression kept
in a second variable while the first is still used is an RFC 0017 borrow of
the first: a shared view while neither changes, an exclusive one while only
the view is used. This needs no counted references and no `unsafe`.

## Motivation

The parity histogram (2026-11-28) puts slices third: five Go Tour programs
(`append`, `making-slices`, `nil-slices`, `slice-bounds`, `slice-len-cap`)
need only this, and `s[i:j]` appears in eleven of the 62 unmatched programs.
Four of the five also print `cap(s)` after `append`, so the capacity must be
Go's, not Rust's: `append(s, 2, 3, 4)` on a slice of length and capacity 2
gives capacity 6 in Go, by its growth rule and its allocator's size classes.

## Guide-level explanation

```go
s := []int{2, 3, 5, 7, 11, 13}
s = s[:0]           // len=0 cap=6 []
s = s[:4]           // len=4 cap=6 [2 3 5 7]: back within the capacity
s = s[2:]           // len=2 cap=4 [5 7]
var t []int
fmt.Println(t == nil, cap(t)) // true 0
t = append(t, 2, 3, 4)        // len=3 cap=3 when t escapes; see "Stack buffers"
```

becomes

```rust
let mut s = rt::GoSlice::from(vec![2, 3, 5, 7, 11, 13]);
s.reslice(0, 0);    // the window moves; the elements stay in the buffer
s.reslice(0, 4);
s.reslice(2, s.len());
let mut t: rt::GoSlice<i64> = rt::GoSlice::nil();
println!("{} {}", t.is_nil(), t.cap());
t.append(&[2, 3, 4]);
```

A slice kept in a second variable while the first is still used is a borrow:

```go
b := make([]int, 0, 5)
c := b[:2]        // c views b's array: [0 0]
d := c[2:5]       // d views b's array beyond c's length: [0 0 0]
fmt.Println(b, c, d)
```

`c` and `d` are `rt::View<'_, i64>`, borrows of `b`'s buffer with their own
windows. A program that changes `b` while `c` is still used, or changes the
array through `c` and then reads it through `b` while `c` is live, is refused
as RFC 0017 refuses two owners: Rust would reject it, and the program has to
be written with one name for the array at a time.

## Reference-level explanation

**Which slices are `GoSlice`.** A slice variable, parameter, field or
result is a `GoSlice` when its capacity is observable: it is an operand of
`cap`, it is resliced beyond its length (`s[:j]` with `j` possibly above
`len(s)`, or any three-index slice), it is compared with `nil`, or a value
flows into it from one that is. The analysis is a fixed point over
assignments, calls and returns, as the pointer plans of RFC 0013 are. A
slice nobody can see the capacity or nil-ness of stays a `Vec<T>`:
`Vec`'s own growth is then unobservable, and nothing changes for the
programs patina mode already accepts.

**Capacity and growth.** `GoSlice<T> { buf: Vec<T>, start: usize, len:
usize, nil: bool }`; `cap = buf.len() - start`. `buf` holds every element of
the backing array, zero-valued past the last append, exactly as Go's array
does (Go's capacity elements exist and are zero, and `s[:cap]` reads them).
`append` writes into the capacity when it fits, else allocates a new `buf`
of Go's new capacity: Go's `growslice` (double below 256 elements, then
`newcap += (newcap + 3*256) / 4` until it fits) rounded up to the
allocator's size class for the element size, from `runtime/sizeclasses.go`
of the pinned Go release. A test compares the rule against Go for every
element size the subset has (1, 2, 4, 8, 16, 24 and the program's structs)
and every capacity up to 1 MiB of elements.

**Stack buffers.** Measured with the pinned Go 1.27.4: a slice that escapes
to the heap grows by `growslice` (the Tour's append prints caps 1, 2, 6),
but one the compiler keeps on the stack starts in a 32-byte buffer, so
`append` to a nil `[]int` that does not escape gives capacity 4. The capacity
a program prints therefore depends on Go's escape analysis (decision 6). The
recommended way is to ask the pinned toolchain: `go build -gcflags=-m` on the
package names each `make`, literal and `append` whose backing array stays on
the stack, and those `GoSlice`s start with Go's stack buffer. A test pins the
rule for the release in `.go-version`, as the size-class table is pinned.

**Reslicing.** `s = s[i:j]` into the same variable changes the window;
`s[i:j]` with `j > cap` or `i > j` panics with Go's message (`slice bounds
out of range [:5] with capacity 4`). `s[i:j:k]` sets the capacity too (step
3).

**Views.** `t := s[i:j]` (and a slice expression passed to a call, returned,
or stored) where `s` is still used afterwards is a borrow of `s` (RFC 0017):
`rt::View<'a, T>`, a reference to `s`'s whole buffer with its own window, so
`t[:cap(t)]` reaches `s`'s array as in Go (the Tour's making-slices prints
`d := c[2:5]` with len 3, cap 3, from a `b` of capacity 5). It is shared while neither `s` nor
`t` changes an element, and exclusive (`ViewMut`) while only `t` is used
between its creation and its last use. `append` to a view is refused in this
RFC: when the capacity allows, Go writes it into `s`'s array, which the
owner would see.

**Nil.** `var s []T` and the zero value of a `GoSlice` field are `nil: true`;
`make`, a literal, `append` and every reslice of a non-nil slice give `nil:
false`, and a reslice of a nil slice stays nil, as in Go. `s == nil` reads the
bit. Printing, `len` and `range` treat a nil slice as empty, as Go does.

## Decisions

1. **Representation: `GoSlice` only where capacity or nil-ness is
   observable (recommended), or every slice a `GoSlice`.** Converting every
   slice changes every golden and costs a window check on each index; the
   analysis keeps today's `Vec<T>` wherever Go's capacity cannot be seen.
2. **Growth: Go's rule and size classes exactly (recommended), or Rust's
   `Vec` growth.** Go programs print `cap`; parity needs Go's numbers.
3. **Aliasing: views as RFC 0017 borrows (recommended), copy on slicing, or
   only same-variable reslicing.** Copying would make a change through the
   view invisible to the owner, which Go shows; refusing every second name
   is smaller but leaves `making-slices` and most real code out.
4. **`append` to a view: refuse in this RFC (recommended), or emulate the
   shared write.** Emulating means a `ViewMut` whose `append` writes into
   the owner's capacity, sound but large; it can follow.
5. **Nil: a bit in `GoSlice` (recommended), or `Option<Vec<T>>`.** The bit
   keeps one type for nil and empty, which Go prints the same.
6. **Stack buffers: ask the pinned Go compiler's escape analysis
   (recommended), refuse `cap` of a slice that may stay on the stack, or
   ignore it.** Ignoring it prints a different capacity for non-escaping
   slices. Refusing is safe but must predict Go's escape decisions, which
   change between releases. Asking `go build -gcflags=-m` is exact for the
   pinned release, at the cost of one Go build per translation of a package
   that calls `cap`.

Decision 3 is the one that touches the ownership model: it adds a view as a
third kind of borrow beside `&T` and `&mut T`, under RFC 0017's existing
liveness rules. It adds no shared ownership.

### Decided (the coordinator, 2026-11-28)

Each decision takes its recommended option, with these conditions:

1. **Selective `GoSlice`.** The propagation is deterministic and documented,
   and no existing golden changes. A test proves that a program which never
   observes `cap` or nil-ness gets byte-identical output to the output before
   this RFC.
2. **`growslice` exactly, with the pinned release's size classes.** The
   table test against Go covers every element size the corpus uses, plus a
   sweep of 0 to 4096 appends for `int`, `byte`, `string` and a 24-byte
   struct.
3. **Views as a third borrow kind under RFC 0017's liveness.** Before step 2
   ships, the borrow checker has a negative test suite for views, each case
   refused by name:
   - a write through the owner while a view is live;
   - a view outliving its owner;
   - a view passed to a goroutine;
   - a view in a returned struct.

   The fuzzer and progen generate reslices.
4. **`append` to a view is refused.**
5. **Nil is a bit in `GoSlice`.**
6. **The escape-analysis query.** It is pinned to `.go-version`, with two
   limits:
   - Translation still works without a Go toolchain installed. Then `cap` of
     a slice that might stay on the stack is refused, by name, with a message
     saying how to enable it.
   - The query's result is cached per package and toolchain version, so
     repeated translations do not rebuild.

**Order:** RFC 0021 step 1, then step 2, then the generics RFC: slices
unlock more programs than generics.

## Steps

1. `GoSlice` with `cap`, Go's growth, nil, and same-variable reslicing,
   `s = s[i:j]`. Corpus: Go Tour append, nil-slices, slice-bounds,
   slice-len-cap.
2. Shared views, `t := s[i:j]` read while `s` is unchanged. Corpus: Go Tour
   making-slices.
3. Exclusive views and three-index slices; slice expressions passed to
   functions generally (extending RFC 0004).
4. `append` to a view (decision 4), if the corpus asks for it.

### Step 1 as built

- **The propagation** (`internal/subset/goslices.go`). A seed is a local
  slice variable or parameter used in `cap(s)`, compared with `nil`, or
  resliced into itself with two indexes (`s = s[i:j]`, `s[i:]`, `s[:j]`).
  A call `f(..., s, ...)` of a function of the program joins `s` and the
  parameter it is passed to. The GoSlices are the classes of that relation
  holding a seed; nothing else joins two slices. Each reslice into itself
  is a seed, since `s[:j]` may reach past the length, except
  `s = s[:0]` (or `s[0:0]`) into a local variable, which cannot: on its
  own it leaves the slice a `Vec` and is `s.clear()`, which keeps the
  buffer for the next append (added 2026-12-10, for the word counter of
  the language comparison; golden `truncate_zero`).
- **The uses step 1 translates.** A GoSlice is declared nil, with a
  literal or with `make`. It is read with `len` and `cap`, indexed, ranged
  over, printed by fmt and compared with nil. It is changed by
  `s = s[i:j]` and `s = append(s, x, ...)`, and passed to a parameter of a
  function of the program. Its elements are numbers, booleans or strings.
  Every other use is refused by name, among them:
  - views, `t := s[i:j]` (step 2), and three-index slices (step 3);
  - `append(s, t...)` into one;
  - one captured by a closure;
  - one returned or passed in a `go` or `defer` statement.
- **Stack buffers, measured further.** gc gives a non-escaping append a
  stack buffer of 32 bytes only on some paths:
  - the slice's length must be 0 before the append;
  - the buffer is used once per variable;
  - gc does not do it for `append(s, t...)`;
  - a slice that later moves to the heap climbs the size classes one at
    a time (`ssagen/ssa.go`, `runtime.growsliceBuf`).

  These are compiler internals, not a rule the release documents. So
  step 1 translates an append into a GoSlice only where gc's `-m` report
  says `append escapes to heap`, and growslice's rule then decides the
  capacity exactly. An append gc reports as `does not escape` is refused,
  and so is every append into a GoSlice when the go command is missing or
  is not Go 1.27.4 (`internal/goescape`). The report is replayed from the
  go command's build cache, which is keyed by the package's files, the
  flags and the toolchain, and is asked once per process per version of a
  package. Without Go 1.27.4, a record of its report kept beside the
  package, `gc-escapes.txt`, stands in for it, but only when the record
  names Go 1.27.4 and a hash of the package's files as they are now. The
  golden programs carry one, so CI's other Go releases translate them as
  the pinned gc would. `TestGoSliceRecords` checks each record against the
  pinned gc, and `-update-gc-escapes` rewrites the records.
- **Byte-identical.** `TestGoSlicesSelective` checks that no golden program
  other than `goslices` has a GoSlice, and `TestGolden` holds each crate
  byte for byte. No existing golden changed.
- **Not yet.** progen and the difftest generator gain reslices and `cap`
  with step 2, before views ship (decision 3), as step 2 does.

### Step 2 as built

- **Views** (`internal/subset/goslices.go`). `t := s[i:j]`, two indexes,
  of a GoSlice or a view `s` declares a view. It joins `t` with `s`, and
  it is a seed, since `t[:j]` may reach past its length. In a class with a
  view, every parameter is a view too, so one function takes both. A view
  is passed as itself (`rt::View` is `Copy`), and a GoSlice is lent as one
  (`s.as_view()`). `rt::View` holds `&[T]`, the whole array, with its own
  window. `View::view` gives a view of the same array, so `u := t[i:j]`
  borrows the GoSlice, not `t`.
- **What a view does.** It is read with `len` and `cap`, indexed, ranged
  over, printed, compared with nil, passed to a parameter, and sliced into
  another view. It is never changed. Writing an element, `append`
  (decision 4), a reslice into itself and an assignment to it are refused,
  and wait for step 3.
- **Liveness** (decision 3). A change of a GoSlice is refused while a view
  of its array, directly or through other views, is still used. That is
  between the view's declaration and its last use, or inside a loop that
  uses the view without declaring it. A change is an assignment to the
  slice (`append` or a reslice), an assignment to an element, or `++` or
  `--` of one. These are the places where Rust's borrow checker would
  reject the shared borrow. A view declared in a loop is a new one each
  iteration.
- **The negative suite** (`testdata/reject/view_*`). Each case is refused
  by name:
  - a write through the owner while a view is live (`view_owner_changed`,
    and in a loop, `view_loop_changed`);
  - a view outliving its owner (`view_returned`);
  - a view passed to a goroutine (`view_to_goroutine`);
  - a view in a returned struct (`view_in_struct`);
  - an append to a view (`view_appended`, decision 4).
- **Generated programs.** Each progen program now makes a slice, with a
  length and a capacity or as a literal, and calls `cap` on it. It
  reslices the slice into itself within the capacity, and views it twice
  with every shape of bounds. It passes the slice and its views to a
  function that takes views, and changes the slice only after their last
  use. It also makes a nil slice and a view of it. A panic case may
  reslice out of range, to test Go's message. No program appends into
  these slices, so a batch needs no escape analysis on any Go release.
- **Byte-identical.** No golden before step 2 changed.
  `TestGoSlicesSelective` allows GoSlices only in `goslices` and the new
  `goslice_views`.

### Step 3a as built

Step 3 is built in two runs. 3a, here, takes three-index slices and
exclusive views. 3b takes slice expressions passed to functions generally
(extending RFC 0004), views of arrays, and writing through a parameter.

- **Three indexes.** `s = s[i:j:k]` into a GoSlice and `t := s[i:j:k]`, a
  view, check their bounds in Go's order and panic with Go's messages
  (`[::k] with capacity c`, `[:j:k]`, `[i:j:]`, and each negative
  bound). These are measured against gc. The reslice drops the array
  past `k`. Nothing else holds it: a view would be live, and the checker
  refuses that. So the next append that needs room reallocates, as in
  Go, and the old elements past `k` are untouched. A three-index view
  holds the array only up to `k`. The runtime items are new (`slice3.rs`,
  item `ViewMut`), so step 1's and step 2's goldens are unchanged.
- **Views written through** (`ViewMuts`, `internal/subset/goslices.go`).
  A view `t := s[i:j]` (or three-index) with an element changed,
  `t[i] = x`, `t[i] op= x` or `t[i]++`, is an `rt::ViewMut`, a mutable
  borrow of the array, so its writes are the array's. It is read like any
  view, and lent as a view (`as_view`) to a function that takes views.
  While it is used, nothing else may use the array. A use of the slice is
  refused, between the view's declaration and its last use, or in a loop
  that uses the view without declaring it. So is another view of the
  array whose life overlaps it. These are the places where Rust's borrow
  checker rejects a mutable borrow beside another.
- **Refused by name** (`testdata/reject/view_mut_*`):
  - the slice used while its view written through is still used;
  - another view of the array live beside it;
  - a view of a view, or a parameter, written through (3b);
  - a view of a view written through.
- **Generated programs.** Each progen program now takes a three-index view
  and a three-index reslice, and writes through a view, then prints the
  slice, which sees the writes. It still makes no append, so no escape
  analysis is needed.
- **Byte-identical.** No golden before this step changed. The golden
  `goslice_step3` ends in a three-index panic, matched with Go's
  message and exit status.

### Step 3b as built

3b targets the corpus programs that were left one step from matching.
It takes:
- views of arrays;
- the slice assignments, `copy` and `slices.Equal` that gobyexample/slices
  needs.

Slice expressions passed to functions generally, and writing through a
parameter, are left for a later run.

- **Views of arrays.** `t := a[i:j]` (or three-index) of a local array of
  numbers, bools or strings is a view whose backing array is the array's
  elements (`rt::array_view`, `array_view_mut`, `array_view3`,
  `array_view3_mut`; item `ArrayView`). It follows every rule of step 2
  and 3a: a change of the array while a view is used is refused, and so
  is any use of it while a view written through is used. A view of a
  package-level array, of a field, or of an array of other elements is
  refused as before.
- **Declarations and assignments.** A view may be declared with
  `var t []T = s[i:j]`. It may be viewed again from the slice it views,
  `t = s[i:j]`, which is its new window on the same array. A GoSlice may
  be assigned `make(...)` or a literal, a change of it like any other.
- **copy and slices.Equal.** `copy(dst, src)` of two different slice
  variables of numbers, bools or strings is `rt::copy`, Go's count
  included. The borrow checker records it as a change of `dst`. A view as
  `dst` is a view written through, and a parameter that takes views is
  refused as `dst`. `slices.Equal` of such slices is Rust's `==`, which
  compares them as Go does, a NaN equal to nothing.
- **Slices of slices** of printable values print as Go's `%v` does,
  through a `Show` for `Vec` that only programs printing one include.
- **A fix to step 3a.** A view's borrow lasts to the end of the statement
  of its last use, as Rust's does there. So `fmt.Println(w, s)`, with `w`
  written through, refuses the use of `s` by name, where 3a let the
  program through to rustc (`view_mut_same_statement`).
- **Corpus.** gobyexample/slices and Go Tour moretypes/slices now match.
  moretypes/slices-pointers stays refused, by name: it writes through one
  view of an array while another is still used, which no borrow can
  express.
- **Byte-identical.** No golden before this step changed. The new runtime
  is in items of its own.

## Testing

Each step's goldens print `len`, `cap` and the elements after every
operation and must equal Go's output; the growth rule has its own table test
against Go; the difftest generator gains slice expressions and `cap`, and its
oracle compares them with Go. Refusal tests name every view the borrow rules
reject.

## Drawbacks

- Two slice representations, chosen by an analysis: a program's slice can
  change from `Vec<T>` to `GoSlice<T>` when one `cap` call is added.
- The size-class table and the stack-buffer rule must follow the pinned Go
  release; a toolchain bump that changes either fails its test until it is
  updated.
- With decision 6's recommendation, translating a package that calls `cap`
  runs the Go compiler once for its escape analysis.
- Programs that keep two live names for one array and write through both
  are refused, as RFC 0017 refuses two owners.

## Unresolved questions

- Whether `copy(dst, src)` belongs here or in a later RFC (it is in six of
  the 62 programs, usually with views).
- Whether a `[]byte` slice of a string (`[]byte(s)[i:j]`) should be a view.
