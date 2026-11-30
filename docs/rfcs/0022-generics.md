# RFC 0022: Generics

- **Status:** Accepted (2026-11-29), with the recommended option on each of
  the six decisions below and the conditions recorded under them. The
  coordinator decided for the project lead. Steps 1, 2 and 3 are built (see
  "Step 1 as built", "Step 2 as built" and "Step 3 as built" below).
- **Author(s):** GoPatina contributors
- **Created:** 2026-11-29
- **Discussion:** the pull request that adds this file
- **Supersedes / superseded by:** answers
  [RFC 0001's open question 6](0001-gopatina.md#open-questions)

## Summary

Patina mode translates Go's type parameters by monomorphization done in Go
source. Before the checks run, each generic function or type that a program
instantiates is expanded into one ordinary declaration per instantiation,
with the type arguments in place of the type parameters, and the package is
type-checked again. The subset checks, the borrow checker and the emitter
then see only ordinary Go code, which they already translate exactly. A
generic declaration that is never instantiated produces no Rust. Step 1
takes generic functions, step 2 generic types and their methods, and step 3
the standard library's generic functions that programs call most.

## Motivation

Generics are the largest area of Go that patina mode still refuses
outright. In the parity corpus, four programs declare or call generic code
(gotour/generics/index, gotour/generics/list, gobyexample/generics and
gobyexample/range-over-iterators), and gobyexample/custom-errors calls
`errors.AsType`, a generic function of the standard library. Every one is
refused today: "a generic function", "a generic type", "a method on a
generic type", "an instantiated generic function".

Programs written since Go 1.18 use generics for small helpers like `Index`,
`Map`, `Filter` and `Max`, and for container types. Code that uses them is
refused as a whole, even when nothing else in it is outside the subset.

## Guide-level explanation

```go
func Index[T comparable](s []T, x T) int {
	for i, v := range s {
		if v == x {
			return i
		}
	}
	return -1
}

func main() {
	fmt.Println(Index([]int{10, 20, 15, -10}, 15))
	fmt.Println(Index([]string{"foo", "bar", "baz"}, "hello"))
}
```

is translated as if the program had been written

```go
func Index_int(s []int, x int) int { ... }
func Index_string(s []string, x string) int { ... }

func main() {
	fmt.Println(Index_int([]int{10, 20, 15, -10}, 15))
	fmt.Println(Index_string([]string{"foo", "bar", "baz"}, "hello"))
}
```

and becomes

```rust
fn index_int(s: &[i64], x: i64) -> i64 { ... }
fn index_string(s: &[String], x: &str) -> i64 { ... }
```

Each instance is checked and translated like any other function. `Index_int`
takes `x` by value because an `int` is `Copy`, and `Index_string` borrows
`x` because a `String` is not. The ownership rules, printing, integer
wrapping and every other rule already built apply to each instance as they
apply to hand-written code.

A refusal inside an instance points at the generic source and names the
instance: `main.go:12:3: ... (in Index[[]byte])`.

## Reference-level explanation

**The expansion** (a new package, `internal/mono`). After `load` has
type-checked the program, the expansion finds every instantiation from
`types.Info.Instances` in every package the program translates (RFC 0009).
It works through them as a worklist: expanding `F[int]` substitutes `int`
for `T` in the instantiations inside `F`'s body, so `G[T]` there becomes
`G[int]`, which joins the list. Go rejects instantiation cycles that grow
without bound, so the list ends.

For each instance, the expansion writes the generic declaration again as Go
source:
- each type parameter replaced by its type argument, spelled with
  `types.TypeString` against the declaring package;
- the declaration renamed (see Naming);
- every call or reference to an instance in the program replaced by the
  new name, with explicit type arguments removed.

The expanded files replace the originals, and the package is type-checked
again. Each expanded declaration carries a `//line` directive, so positions
in diagnostics, explain.txt and fma-sites.txt are the generic source's. The
expansion keeps a map from each instance to its generic declaration and type
arguments, which diagnostics use to name the instance.

**Constants converted to a type parameter.** In generic code, `T(100)` is not
a constant: the spec says a conversion of a constant to a type parameter
gives a non-constant value. Written out for `int8`, `int8(100) + int8(100)`
would be a constant expression, and an overflow error at compile time. In
the generic code it wraps at run time. The expansion keeps Go's meaning by
writing each such conversion as a call of an identity function of the
instance's own type, `T_int8(100)`, which is not constant. In Rust it
is a function marked `#[inline(always)]` (decision 2), and the
arithmetic on its result wraps as all run-time arithmetic does. Other expressions mean the
same written out as in the generic code. Each needs the type parameter
through a variable, and a variable is never a constant. Cases that might
differ need a test against gc each, and the step 1 golden carries them.

**Naming.** An instance is named after its declaration and its type
arguments, joined by underscores, with each argument written as an
identifier:
- `Index[int]` becomes `Index_int`;
- `Map[string, []int]` becomes `Map_string_slice_int`;
- `Max[*Node]` becomes `Max_ptr_Node`;
- a type from another package is prefixed with its package name.

Such a name can collide with a declared name or another instance's name.
Then, and only then, a number is added (`_2`). Rust's names follow from the
Go names as they do today (`index_int`). Names are stable: the same program
gives the same names, in the order of first instantiation in the source.

**Uninstantiated generics.** A generic declaration that the program never
instantiates produces no Rust, as gc emits no code for it. Go has already
type-checked it, so it is not checked again. This accepts gotour/generics/list,
which declares `List[T]` and never uses it.

**What is refused**, by name:
- a type argument that cannot be written at package level: a type declared
  inside a function, or a struct type with unexported fields of another
  package;
- an instance whose expansion the subset refuses: the refusal is reported
  at the generic source, with the instance named;
- generic code in a library's exported API (RFC 0014): a Rust caller would
  need Rust generics, which this RFC does not emit (decision 1);
- each later step's features, until that step: generic types and methods
  before step 2, generic functions of the standard library before step 3.

**The steps' scope.**
- **Step 1: generic functions.** Constraints are `any`, `comparable`,
  `cmp.Ordered`, unions of types (`~int | ~float64`), and interfaces with
  methods. Instantiation is explicit or inferred. The type arguments are
  any types the subset takes. Corpus: gotour/generics/index,
  gotour/generics/list (uninstantiated).
- **Step 2: generic types and methods.** `type List[T any] struct`, its
  methods and generic type aliases (Go 1.24). gobyexample/generics then
  moves to its other refusal, the two owners of its linked list's tail
  (RFC 0017).
- **Step 3: generic functions of the standard library.** `slices.Index`,
  `slices.Contains`, `slices.Max`, `slices.Min`, `slices.Reverse`,
  `maps.Keys` and `maps.Values` where they return slices, `cmp.Compare`,
  and `errors.AsType`. Each is written in Rust for each instance, as the
  provided packages are (RFC 0011). gobyexample/custom-errors then moves to
  its other refusal.

## Decisions

1. **Strategy: monomorphization in Go source (recommended), Rust generics
   with trait bounds, or substituting types inside each pass.**
   - Rust generics would keep one function per generic declaration, which
     is closer to the source to read. But every rule GoPatina has is written
     for concrete types: printing per static type, integer widths and
     wrapping, Copy against move, owned pointers and boxes (RFC 0017),
     interfaces (RFC 0012), NaN rules. They would all need a trait layer in
     `rt` that does each generically, `rt::GoValue` with printing, zero
     value, clone and wrapping arithmetic, and each one would need
     re-proving.
   - Substituting inside each pass gives the same Rust as expansion, but
     touches every type query in subset, borrow and emit.
   - Expansion reuses all of them unchanged. Go's observable behaviour is
     per instantiation anyway. The cost is code size: one Rust function per
     instance, as gc's stenciling also produces by GC shape.
2. **Constants converted to a type parameter: an identity call per
   instance (recommended), or refusing every such conversion.** Refusing is
   simpler but refuses common code, such as `var zero T` compared with
   `T(0)`, or `sum := T(0)`.
3. **Names: readable names from the type arguments (recommended), or a
   hash.** The emitted crate is meant to be read. A hash is stable but
   tells the reader nothing.
4. **Uninstantiated generic code: emit nothing (recommended), or check it
   against the subset anyway.** Checking it would refuse programs for code
   that never runs and has no Rust form.
5. **Diagnostics: at the generic source with the instance named
   (recommended), or at the expanded source.** The expanded source is not a
   file the programmer has.
6. **Libraries: refuse generic exported API (recommended), or emit Rust
   generics only there.** Emitting Rust generics only for libraries would
   bring decision 1's trait layer back for a few APIs. Until a library
   needs it, the instances its own code uses are translated, and the
   generic API is refused by name.

### Decided (the coordinator, 2026-11-29)

Each decision takes its recommended option, with these conditions:

1. **Monomorphization in Go source** (`internal/mono`), then a second
   type-check and the unchanged pipeline.
2. **An identity call per instance** for each constant converted to a type
   parameter, so it stays non-constant as in Go. In the emitted Rust the
   function is `#[inline(always)]`, and the arithmetic keeps wrapping. A
   golden line per integer width, `int8` through `uint64`, checks the wrap
   against gc.
3. **Readable names**, with `_2` only on a collision.
   - Names are deterministic: the same program gives the same names on
     every run and every machine.
   - They never collide with a user's identifier. The existing collision
     check covers expanded names too.
   - A name is capped at about 60 characters. Past that it is a readable
     prefix plus a short hash.
4. **Never-instantiated generic declarations emit nothing**, as gc does.
   go/types still type-checks them, as today, but the subset does not check
   them.
5. **Diagnostics at the generic source**, naming the instance
   (`in Index[[]byte]`).
6. **A generic exported API of a library is refused by name**, for now.
   Emitting Rust generics for libraries is future work (Future
   possibilities).

Conditions on the whole RFC:

- **Instance budget.** A program has at most 512 instances. Past the cap,
  translation refuses by name, never silently. The debug output reports
  the instance count.
- **`comparable` with an interface type argument.** Go panics at run time
  when it compares a dynamic value that is not comparable, such as a slice
  in a `map[any]V` key or in `==` of two `any`. The translation keeps that
  panic exactly or refuses by name. It never compiles into something that
  behaves otherwise.
- **Type switches on `T`** (`switch any(v).(type)`) and conversions through
  `any` in generic bodies are covered by goldens after expansion.
- **The zero value** (`var zero T`, `*new(T)`) has a golden per kind:
  numeric, string, pointer, slice, map and struct.
- **Methods of generic types that satisfy an interface** still dispatch
  through the interface after expansion. One golden covers it (step 2).
- **Difftest and progen.** progen gains the generic helper as proposed, a
  difftest batch runs at each step, and defects stay at 0.
- **Coverage reporting.** Generics counts as partial only once step 1 lands
  with its goldens, not at this RFC.

## Steps

1. Generic functions, with the expansion, naming, constant conversions and
   diagnostics. Goldens: instances over ints of several widths (wrapping
   through `T(c)`), strings, floats (NaN through `==` and `cmp.Ordered`),
   structs, pointers and interfaces. They also cover nested and recursive
   instantiation, inferred and explicit type arguments, and an
   uninstantiated declaration. The program generator gains a generic helper
   per program, with a stream of its own, called with two type arguments.
2. Generic types and their methods, and generic type aliases.
3. The standard library's generic functions listed above.

### Step 1 as built

- **The expansion** (`internal/mono`, called from `internal/load` after
  each package's type-check). The instances go into one more file of the
  package, `gopatina_instances.go`, with the imports they use and the
  identity functions. Each instance is preceded by a doc comment naming it
  and a `//line` directive. Every edit inside an instance, and every
  renamed use in the program's own files, is followed by a `/*line*/`
  directive, so positions are the generic source's. `load` takes the
  directives out of the comments it hands on, and keeps the original
  sources for quoting.
- **What is blanked out**, keeping every other position:
  - generic functions nothing outside generic code instantiates;
  - generic types that nothing instantiates outside their own declaration
    and methods, with those methods;
  - constraints with a type set that only blanked code uses, including
    one used only by another such constraint;
  - imports that only blanked code uses.

  A library's exported generic functions stay (decision 6), with the
  generic functions they use, and so do instantiated generic types (step
  2). The subset checker refuses both by name.
- **Instances inside instances.** The type arguments of an instantiation
  inside a generic function are substituted with the outer instance's.
  This covers pointers, slices, arrays, maps, channels, function and
  struct types, and generic named types. The list of instances is a
  worklist in source order, so names are deterministic.
- **Names.** Instances are named after the function and their type
  arguments. Basic types keep their names; other types are written
  `ptr_`, `slice_`, `arrayN_`, `map_K_V`, `chan_`, `func`, `struct`,
  `any`, `iface`, or `pkg_Name`. A name gets `_2` only on a collision with
  any name the package declares or another instance's. A name longer than
  60 characters is cut to 51, with `_` and 8 hex digits of a SHA-256 of
  the instance added. Identity functions are named after the type
  parameter in lower case (`t_int8`), so they never join a library's API.
- **Debug output.** `-explain` prints each instance, at its generic
  source, with its name, and the instance count against the budget of 512.
- **The conditions, as tested:**
  - **identity per width:** the `generics` golden's `Twice` and `Scale`
    lines, `int8` through `uint64`, and `Pow` by recursion;
  - **type switches and conversions through `any`:** its `Kind` and
    `AsInt`;
  - **zero values:** numeric, string, pointer, slice and struct kinds in
    its `Zero`. A map's zero value, a nil map, is refused by RFC 0019's
    rule (`testdata/reject/generic_zero_map`). `*new(T)` is refused, as
    `new` is (`generic_new`).
  - **`comparable` with `any`:** `Index[any]` in `generics`, and in
    `generics_uncomparable` the panic Go gives for two `[]int` values,
    matched exactly;
  - **the budget** (`generic_budget`), local type arguments
    (`generic_local_type`), refusals naming their instance
    (`generic_in_instance`), and another package's generic function
    (`generic_imported`);
  - **progen:** each program declares `GA`, wrapping arithmetic and a
    comparison, with constants converted to `T`, over every integer type.
    It is called with two type arguments, one inferred and one explicit,
    from a random stream of its own. That makes two instances a program,
    so a difftest batch of 200 programs, 400 instances, stays within the
    budget. The gates' difftest of 400 programs has 0 defects.
- **Fixed on the way:** comparing a range element of a slice of interface
  values with a borrowed interface value (`v == x` in `Index[any]`)
  dereferenced only one side.
- **Byte-identical.** No golden before this step changed.

### Step 2 as built

- **Instances of generic types** (`internal/mono`). An instance of a
  generic type of the package, `Pair[string, int]`, is written out as a
  type of its own, `Pair_string_int`, in the instances file. Each of the
  type's methods is written out for it, with the receiver's type
  parameters replaced. So the instance has the method set Go gives it,
  and its values dispatch through the interfaces it satisfies: the
  `generic_types` golden calls `Len` through `Sizer` and `String`
  through `Shower`. An instance of a generic type alias is an alias,
  `type Vec_int = []int`.
- **Types inside instances.** Every type written where a type parameter
  was goes through one writer. It renames the package's generic types'
  instances inside it, `map[string]*Box[[]int]` as
  `map[string]*Box_slice_int`, and makes those instances. A use renamed
  whole, `Box[Pair[string, int]]{}`, renames the instance inside it once,
  and an import only such uses need is blanked out, `time` in
  `Box[time.Duration]`.
- **Go's names.** `%T` and a failed type assertion print Go's name for an
  instance, `main.Box[main.Pair[string,int]]`. Its type arguments are
  written by their own Go names, with no space between them. `load`
  hands the names on (`Generics.TypeNames`), and the emitter prints them
  where Go would (`generic_type_names` golden, a panic included). The
  `Dyn` variants of instances are camel case, `PairStringInt`, as Rust
  names its types.
- **Blanked out:** every generic type the package expands, with its
  methods, alone in its declaration with the declaration, or as one spec
  of a group. A library keeps its exported generic types and their
  methods (decision 6), with the generic code they use. The subset
  refuses them by name, as it does an instance of one.
- **Fixed on the way:** a `Len` method after a doc comment now gets its
  `is_empty` (clippy's `len_without_is_empty`).
- **Not yet:** gobyexample/generics translates its list, then stops at
  RFC 0017's rule: the list's `tail` is a second owner of a node.
- **Byte-identical.** No golden before this step changed.

### Step 3 as built

- **How they are written.** The unresolved question was Rust per function,
  or the standard library's own Go. Step 3 takes a third way. `mono`
  writes each instance of a listed function as the Go of its
  standard-library source, which needs no `unsafe` or internal packages
  for these, into the instances file. The rest of the pipeline then
  translates it like the program's own code. Each function's Go is a
  template in `mono.shims`, with the instance's types written in:
  - `slices.Index`, `slices.Contains` and `slices.Reverse` are the loops
    of `slices.go`;
  - `cmp.Compare` is `cmp.go`'s, NaN first;
  - `errors.AsType` is `errors.As` with a target of its own, as its
    documentation describes it.
- **slices.Max and slices.Min** of integers and strings keep Go's panic on
  an empty slice (`generics_std_panic`). Of floats they are refused, by
  name: Go's `max` takes a NaN and orders -0 below +0, which a comparison
  does not.
- **Uses.** A use is renamed with its selector, `errors.AsType[*E](err)`
  as `errors_AsType_ptr_E(err)`. Inside generic code, inferred and
  explicit uses are written in terms of the outer instance's types. An
  import only such uses needed is blanked out.
- **Not built.** `maps.Keys` and `maps.Values` were listed for when they
  return slices. Since Go 1.23 they return iterators (`iter.Seq`), which
  are another RFC's.
- **The non-nil error rule.** gobyexample/custom-errors returns -1 with an
  error from a function whose one caller binds the value to `_` and
  keeps the error as a value. A value bound to `_` cannot be read. The
  check now accepts such a call before it looks at how the error is used.
- **Byte-identical.** No golden before this step changed. New goldens are
  `generics_std` and `generics_std_panic`, and the new reject test is
  `generic_std_float_max`.

## Testing

Each step's goldens print every result and must equal Go's output, and no
existing golden changes. A test expands every golden and parity program
with generics, type-checks the expansion and compares the positions of its
diagnostics with the generic source's. The constant-conversion cases each
have a golden line checked against gc. The negative suite names each
refusal above. Difftest's generic helpers compare instances against Go on
every batch.

## Compatibility

Default mode is unchanged. No program patina mode accepts today changes,
since every program with generic code is refused now. The step 1 refusals
replace today's four generic refusals with narrower ones.

## Drawbacks

- One Rust function per instance: a generic helper called with ten type
  arguments is ten functions in the crate. gc's own output has a similar
  shape.
- The emitted Rust does not show that `index_int` and `index_string` come
  from one Go function, except through their names and explain.txt.
- A second type-check of each package with generic code adds time to a
  translation. It is bounded by the expanded source's size.

## Prior art

- gc compiles generics by GC-shape stenciling with dictionaries: one body
  per shape (all pointer types share one), plus a dictionary for what
  differs. Expansion per type argument is the simplest point on the same
  line.
- Rust monomorphizes its own generics after type-checking. Expansion before
  the checks is the same idea, moved to where GoPatina's checks run.
- C++ templates are instantiated as source, with errors reported in the
  template. Decision 5 follows that model, and names the instance where
  C++'s messages do not.

## Unresolved questions

- Whether step 3 should be done by expanding the standard library's own Go
  source for those functions (like a program's own generics) instead of
  writing them in Rust. Their source uses `unsafe` and internal packages in
  places, so the recommendation is Rust, function by function.
- How many instances a program may have before translation should warn.

## Future possibilities

- Rust generics for a library's API (decision 6): future work, when a
  library needs one. Until then such an API is refused by name.
- Range-over-function iterators (Go 1.23), which are generic in their
  standard-library form (`iter.Seq[V]`), for gobyexample/range-over-iterators.
