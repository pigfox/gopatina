# RFC 0024: Go strings that may not be valid UTF-8

- **Status:** Accepted (2026-11-30, option (b); the coordinator decided
  for the project lead, with the conditions under "Decisions"). Steps 1
  and 2 are built (see "Step 1 as built" and "Step 2 as built" below),
  and so are the containers' three runs ("The containers as built").
- **Author(s):** GoPatina contributors
- **Created:** 2026-11-30
- **Discussion:** the pull request that adds this file
- **Supersedes / superseded by:** amends [RFC 0023](0023-stdlib-from-source.md)
  (its unresolved question on `[]byte` to string, and step 2a's
  mid-character slice)

## Summary

A Go string is an immutable sequence of bytes, any bytes. Patina mode
writes every Go string as a Rust `String` or `&str`, which must be valid
UTF-8. Wherever a Go program makes a string whose bytes may not be valid
UTF-8, patina mode cannot be exact, and must refuse. It does refuse
`string(b)` of a `[]byte` today, and since RFC 0023 step 2a it panics at
run time on a string sliced inside a UTF-8 sequence. The panic is a
deviation from Go, not a refusal, and the standing rule does not allow
it. This RFC compares three representations and recommends one:
`rt::GoStr`, a byte string, only for the strings whose bytes may not be
UTF-8. `String` stays everywhere else, chosen by an analysis, as RFC 0021
chose `GoSlice`.

## Where Go makes a string that may not be UTF-8

- `string(b)` of a `[]byte`, and `string(b[i:j])`: strconv's buffers,
  a file's contents (`os.ReadFile`, gobyexample/reading-files), network
  data.
- `s[i:j]` of a string with a bound inside a UTF-8 sequence.
- Literals with `\x` escapes or invalid bytes, refused today ("a string
  constant ... is not valid UTF-8").
- `strings.Builder.WriteByte`, and concatenations of any of the above.

Everything else stays valid: literals, `string(r)` of a rune (Go writes
U+FFFD for an invalid one), `fmt`'s output of valid operands,
`strconv.Itoa`, `FormatInt`, `FormatFloat` and `Quote` (ASCII or escaped
by their specification), and `[]byte(s)` (bytes, not a string).

## Options

**(a) Keep `String`; prove validity, refuse the rest.** A dataflow pass
proves which strings are valid: literals, concatenations of valid ones,
and slices at proven boundaries, such as constant indexes on ASCII, rune
starts from a range or `utf8.DecodeRuneInString`, and `strings.Index`
with a valid needle. It also covers `string(b)` where every byte written
into `b` is proven ASCII. Every other source is refused by name.

- **Exactness.** Exact where proven, refused elsewhere, so it meets the
  rule.
- **Readability.** No change.
- **Goldens.** None change except step 2a's: `text[:i]` with a variable
  `i` is refused.
- **Corpus.**
  - gobyexample/reading-files is refused for good, since a file's bytes
    cannot be proven.
  - strconv needs byte-range proofs over its digit tables and arithmetic
    (`'0' + n%10`), and Quote's UTF-8 encoding of runes. That is a large
    analysis.
  - strings-and-runes slices at `i += width` from DecodeRuneInString,
    which needs that proof too.
  - Step 2a's `s[:i]` with an unproven `i` goes back to being refused.

**(b) `rt::GoStr` where the bytes may not be UTF-8, `String` elsewhere
(recommended).** A string variable, parameter, field or result is a
`GoStr` when a value that may not be UTF-8 flows into it. Each such source
in the list above is a seed. Joins follow assignments, calls and returns,
as `GoSlice` does (RFC 0021, decision 1). `GoStr` is `Rc<[u8]>`, cheap to
copy as Go's string header is, with Go's operations on bytes:
- `len`, `s[i]`, `s[i:j]` at any byte;
- `+`, `==` and `<`;
- range decoding with U+FFFD for each invalid byte, as Go does;
- printing the raw bytes;
- `%q` and `%x`.

A `GoStr` passed where a `String` is wanted is a seed as well, so the
choice is closed under flow. Standard functions whose specification
returns valid UTF-8 (strconv's formatting functions, `fmt.Sprint` of valid
operands) are facts the analysis trusts; the differential tests of RFC
0023, decision 3, check them.

- **Exactness.** Exact for every byte string. The mid-character slice
  becomes a `GoStr` slice, Go's behavior, and the step 2a panic goes.
- **Readability.** No change where strings stay valid, which is nearly
  every program. `rt::GoStr` appears only where bytes may not be valid,
  with conversions at the seams.
- **Goldens.** None of the 138 golden programs with strings changes. Each
  makes only valid strings. Step 2a's goldens may change where a slice
  bound is not proven: `text[:i]` would become a `GoStr`, or stay a
  `String` if the analysis proves `i` a boundary.
- **Corpus.**
  - gobyexample/reading-files: `string(dat)` becomes a `GoStr`, exact.
    The program still needs `os.ReadFile` and the other gaps of RFC 0023.
  - strconv translates from source with its internal buffers as `GoStr`.
    Its exported formatting results are `String`, by its specification.
  - strings-and-runes: its slices may be `GoStr`, and its range decodes
    as Go does.
  - %q (gotour/basics/zero, methods/type-switches, both matching today):
    unchanged.
  - Range over strings: 2 corpus programs range over a string
    (gobyexample/range-over-built-in-types, skipped, and
    gobyexample/strings-and-runes, refused), counted by type, not by
    text. Both range over valid literals, and are unchanged.

**(c) Bytes everywhere.** Every Go string is an `rt::GoStr`.

- **Exactness.** Exact, with no analysis.
- **Readability.** Worse everywhere. Literals become `rt::GoStr::from`,
  and every string operation is an `rt` call; no `&str` or `format!` of
  plain strings remains. All of `strings`, `fmt` and `os`'s string
  functions must be written again on bytes.
- **Goldens.** All 138 with strings change.
- **Corpus.** The same programs as (b) become reachable. No program
  gains beyond (b).

## Decisions

Accepted on 2026-11-30, by the coordinator for the project lead.

1. **Representation: (b).** `rt::GoStr` only where bytes may not be valid
   UTF-8, and `String` everywhere else.
2. **Trusted specifications.** The standard functions below are trusted to
   return valid UTF-8, as their documentation says. The differential tests
   check them (RFC 0023, decision 3). A function that is not on this list
   is treated as "may be invalid": its string results are seeds, and are
   never assumed valid. Adding a function to the list is a change to this
   RFC.

   *Always valid, whatever the inputs:*
   - `strconv.Itoa`, `FormatInt`, `FormatUint`, `FormatFloat`,
     `FormatBool`;
   - `strconv.Quote`, `QuoteToASCII`, `QuoteRune`, `QuoteRuneToASCII`
     (invalid bytes come out escaped as `\x..`);
   - `time.Duration.String`, `time.Month.String`;
   - the conversion `string(r)` of a rune (U+FFFD for an invalid rune),
     and string constants (refused at compile time when invalid).

   *Valid when every string input is valid:*
   - `fmt.Sprint`, `Sprintf`, `Sprintln` and `fmt.Errorf` (also `.Error()`
     of their result), when the format is a valid constant and no operand
     is printed by `%s` or `%v` from a `GoStr` or a `[]byte`;
   - `errors.New` (its `.Error()`);
   - `strings.Join`, `Repeat`, `ReplaceAll`, `Split` (each element), `Cut`
     (`before` and `after`), `TrimPrefix`, `TrimSuffix`, `TrimSpace`,
     `ToLower`, `ToUpper`.

   *Not trusted, so seeds:* `string(b)` of a `[]byte` or a slice of one;
   `s[i:j]` whose bounds are not proven rune boundaries (step 3 proves
   them); `strings.Builder.String` after `WriteByte`; `os.Args`, a file's
   or a reader's contents; and every function not listed above.
3. **Until `GoStr` lands:** the step 2a mid-character panic stays as
   documented, and no new path makes a string from arbitrary bytes.
   `string([]byte)` stays refused.

### Conditions

- **Exact semantics of `GoStr`.**
  - `range` decodes each invalid byte as U+FFFD with width 1, exactly as
    Go does.
  - `len` counts bytes, and `s[i]` is a byte.
  - `==`, `<`, map keys and hashing compare bytes.
  - `+` is exact.
  - `[]byte(gs)` and `string(rune)` round-trip.
- **fmt.** `%s` and `%v` write the raw bytes to stdout unchanged. `%q`,
  `%x` and `%X` match gc exactly on invalid bytes. The goldens cover
  invalid sequences:
  - lone continuation bytes;
  - truncated 2-, 3- and 4-byte sequences;
  - overlong encodings;
  - surrogates (`ED A0 80`);
  - `0xFF`.
- **`GoStr` to `String`.** Only where the analysis proves the value valid.
  Never `String::from_utf8_lossy`, or any lossy conversion, on a path the
  program could observe.
- **Analysis.** Deterministic, with a test that a `GoStr` appears only
  where a may-be-invalid seed reaches. `-explain` reports how many
  `GoStr`s there are, and why each is one.
- **Fuzzing.** progen gains `string([]byte)` of random bytes, slices at
  random offsets, and range over such strings. difftest stays at 0
  defects at every step.

## Steps

Each step is one run, a pull request of its own.

1. `rt::GoStr` and the seed and join analysis. The seeds are
   `string([]byte)` and `s[i:j]` with unproven bounds. Removes the step
   2a panic.
2. `GoStr` operations: range, compare, concat, fmt verbs (`%s`, `%q`,
   `%x`, `%v`), and conversions at the seams.
3. Proven slice boundaries (constant bounds on literals, rune starts,
   `strings.Index`), so that common substrings stay `String`.
4. Then RFC 0023 step 2b resumes with `string(b[i:j])` of strconv's
   buffers.

### Step 1 as built

- **Kinds** (`subset.GoStrs`). Each string expression is `ascii`,
  `valid` or `bytes`, ordered so; a GoStr is a local variable or
  parameter of kind `bytes`.
  - A constant is `ascii` or `valid`.
  - `string(b)` of a `[]byte` is `bytes`, a seed.
  - `s[i:j]` is `ascii` when `s` is, and otherwise `bytes`, a seed. So
    any slice of an ASCII string stays a `&str` or a `String` (step 3's
    proof begins here, with the strings whose every byte is a boundary).
  - `x + y` is the larger of its operands' kinds.
  - A local variable's kind is the largest of the values stored in it, a
    parameter's the largest of its direct calls' arguments.
  - Anything else is `valid`. That covers a variable defined by a range, a
    multi-value assignment, a type switch, or through its address; a
    parameter of a method, a function literal, a function used as a value
    or a library's exported function; and a value from a field, an element
    or a function's result. Strings stored there are Strings, which a
    `bytes` value may not reach (below).

  The kinds are the least fixed point of these rules, which does not
  depend on the order the program is walked in. A test checks that the
  reasons recorded for each GoStr lead back to a seed, in every golden
  program, and that a second analysis finds the same GoStrs.
- **`rt::GoStr`** (`gostr.rs`) is an `Arc<[u8]>`, cheap to copy as Go's
  string header is. It is compared, ordered and hashed by its bytes.
  - `GoStr::slice(bytes, i, j)` slices any string's bytes with Go's
    checks and messages.
  - `GoStr::from_bytes` copies a `[]byte`.
  - `GoStr::of` holds a valid string where a GoStr is wanted. It is the
    only conversion, and it goes one way: nothing converts a GoStr to a
    String, so no lossy conversion exists.
- **Uses translated:**
  - stored in a local variable (declared, defined or assigned, singly or
    in pairs);
  - passed to a parameter of a function of the program called directly
    (`&rt::GoStr` or an owned `rt::GoStr`, as the borrow checker plans
    for a string);
  - `len`, indexing (a byte), slicing (another GoStr);
  - `==`, `!=`, `<`, `<=`, `>`, `>=` against any string, comparing bytes
    as Go does (`a.as_bytes() < b.as_bytes()`), and `== ""` as
    `is_empty()`;
  - `fmt.Println`, which writes the bytes to stdout unchanged
    (`rt::write_bytes`, as `Printf("%s")` of a `[]byte` already did).
- **Refused by name, for step 2:**
  - concatenation (`+`, `+=`);
  - returning one, or a named result holding one;
  - a parameter of a method or a function literal, and a capture by a
    function literal;
  - a variable defined by a range, a multi-value assignment, a type switch
    or through its address that also holds one;
  - passing one in a `go` or `defer` statement, to a variadic parameter,
    to a function value or to another package (`strings`, `fmt.Printf` and
    the rest of `fmt`);
  - storing one in a field, an element, a global or `_`.

  `range` over a GoStr is refused too (the general use above) until step
  2 decodes it as Go does.
- **Step 2a's panic is gone.** `rt::substr` now slices only strings proven
  ASCII, where every byte is a boundary. A slice that may cut a UTF-8
  sequence is a GoStr, Go's bytes. RFC 0023's step 2a deviation no longer
  exists.
- **`-explain`** reports the number of GoStrs, and for each the value
  that made it one: `string(b)`, a slice that may cut a sequence, or
  another GoStr passed or stored, with its position.
- **Goldens.**
  - `gostr_bytes` covers each invalid sequence the conditions name: lone
    continuation bytes, 2-, 3- and 4-byte sequences cut short, overlong
    encodings, a surrogate, `0xFF`. It also covers every cut of a word of
    multibyte characters, bytewise comparisons, and GoStrs passed,
    stored, sliced and indexed. Its output is byte-identical to gc's.
  - The reject test `gostr_uses` covers the refusals.
  - Step 2a's two goldens changed, as this RFC expected:
    - `goslice_args`: two slices of a range variable, not proven ASCII,
      are now GoStrs;
    - `substr_panic`: `rt::substr` lost its panic.

    No other golden changed.
- **Fuzzing.** Each progen program makes a string of random bytes, most of
  them ones UTF-8 cannot hold where they are, and slices a word of
  multibyte characters at random offsets. It measures, indexes, compares,
  prints and passes them, on a random stream of its own, so no existing
  program changed. `range` joins with step 2.

### Step 2 as built

- **Results.** A function's string result has the largest kind its
  return statements give it, and a call of a function of the program has
  its result's kind. A GoStr result is an `rt::GoStr` in the signature.
  Returns, including `(string, error)` returns, convert a valid value with
  `GoStr::of`. In `a, b := f()`, `var a, b = f()` and `return f()`, each
  string takes its result's kind. A variable that is a GoStr where its
  result is not, or the other way, is refused by name, since a tuple
  cannot convert on the way.
- **Concatenation.** `x + y + ...` with a GoStr is
  `rt::GoStr::concat(&[x.as_bytes(), y.as_bytes(), ...])`, the bytes in
  order. `s += x` into a GoStr local is `s = rt::GoStr::concat(&[s, x])`.
- **Range.** `for i, r := range s` over a GoStr is `s.runes()`. It decodes
  as Go's `utf8.DecodeRune` does: each byte that does not begin a valid
  sequence is U+FFFD, of width 1, and offsets are bytes. Validity is
  Rust's `str::from_utf8`, which refuses overlongs, surrogates and code
  points past U+10FFFF as Go does. A loop whose body changes the string
  ranges over a copy, as Go evaluates the operand once.
- **`[]byte(s)`** of a GoStr is its bytes, copied.
- **fmt.** `Print`, `Println`, `Printf`, their `Sprint` forms and their
  `Fprint` forms to a writer, with a GoStr operand, write the parts as
  bytes (`rt::write_bytes`), or for `Sprint*` make a new GoStr of them.
  - `%v` and `%s` write the bytes unchanged.
  - `%q` is `rt::quote_bytes`: Go's `strconv.Quote`, with each byte that
    does not begin a valid sequence as `\xNN`. Valid runes are quoted by
    the existing `rt::quote`.
  - `%x` and `%X` are the existing `rt::hex_bytes`.
  - A flag, a width or a precision on a GoStr's verb is refused by name,
    and so is `fmt.Errorf` of one, since errors hold Strings.
  - `Sprint*` of a GoStr operand is itself a GoStr.
- **Functions reached other ways.** A GoStr parameter or result of a
  method, a function literal, a function used as a value or a library's
  exported function is refused by name. Their types are fixed by an
  interface, a function type or the API.
- **Still refused, by name:** a GoStr stored in a field, an element, a map
  key or value, or a global; captured by a function literal; passed in
  `go` or `defer`; or held by a variable defined by a range, a type switch
  or through its address. These are the containers, the runs after this
  one, before step 3.
- **Goldens.** `gostr_ops` prints every sample of `gostr_bytes`'s
  invalid sequences with `%q`, `%x`, `%X`, `%s` and `%v`. It also covers
  `U+10FFFF + 1` (`F4 90 80 80`), an encoded U+FFFD, a line separator and
  control bytes. It ranges over each and converts each to `[]byte` and
  back. Concatenation, `+=`, `Sprint`, `Sprintf`, `Sprintln`, `Fprintln`
  to stderr, `Fprintf` to stdout, `(string, error)` and multi-value
  results are covered too. Stdout and stderr are byte-identical to gc's.
  No golden's `main.rs` changed. Two goldens' `rt.rs` gained the new
  `rt::GoStr` methods (`gostr_bytes`, `goslice_args`).
- **Fuzzing.** progen's byte strings are now concatenated, `+=`'d, ranged
  over, converted to `[]byte`, printed with `%q %x %X %s %v`, and put
  through `Sprint` and `Sprintf`.

### The containers as built

The containers come in three runs: fields and captures; elements and
maps; then globals. Each is refused by name until its run.

**First run: fields and captures.**

- **Fields.** A string field of a struct type the program declares is a
  place, as a local is. Its kind is the largest of the values stored in
  it, by `x.f = s`, `x.f += s`, or a composite literal (`T{f: s}`,
  `T{s}`). A GoStr field is an `rt::GoStr` in the struct. A literal sets it
  with `GoStr::of` when the value is valid. A literal that leaves it out
  zeroes it with `GoStr::default()`, where a struct with a `Drop` lists
  every field. Reads of `x.f` are GoStrs, used as any other.
- **Captures.** A function literal may read and change a GoStr local it
  captures; Rust's closure borrows it as it does a String. A literal's
  own GoStr parameters and results stay refused, since a function type
  fixes them.
- **Refused, by name:**
  - a value holding a GoStr field (a struct, or a pointer, slice, array or
    map of one) made an interface value: passed to an interface parameter,
    fmt's operands among them, converted, assigned, returned, or put in a
    literal as one. fmt prints such values through `rt::Show`, which
    writes Strings, and the bytes cannot pass through it;
  - a GoStr field of a library's exported type, whose users see a String;
  - a GoStr field of a struct a `sync.Mutex` guards;
  - a pointer to a GoStr field.
- **Golden** `gostr_fields` covers fields set by literals (keyed,
  positional, nested), by `=` and `+=`, and zeroed in a list with a
  `Drop`. Its fields are read, sliced, ranged over, compared (`==` of
  structs holding them too), passed and printed with `%q` and `%x`. A
  closure that changes a captured GoStr is covered too. Its output is
  byte-identical to gc's.
- **Fuzzing.** Each progen program keeps a byte string in a struct field,
  `+=`s it, and changes another in a closure that captures it.

**Second run: elements and maps.**

- **The place is the container's type.** A slice is shared by every value
  that aliases it, and a value moves freely between the variables,
  fields, parameters and results of its type. So each slice, array or map
  type whose elements (or keys) are strings has one element place (and
  one key place), as a field is one place for every struct value. Types
  with the same underlying type share it, since Go assigns one to the
  other. Its kind is the largest of the values stored in any value of the
  type, and at least `valid`: a container may also be made where no store
  is seen, by another package. A GoStr place makes that type's strings
  `rt::GoStr` everywhere in the package (`Vec<rt::GoStr>`,
  `[rt::GoStr; N]`, `rt::Map<rt::GoStr, V>`).
- **Stores.** `x[i] = s`, `x[i] += s`, `m[k] = s`, a composite literal
  (keyed or not), `append(xs, s, ...)`, and for keys any `m[k]`,
  `delete(m, k)` and a literal's keys. A GoStr is stored with its bytes; a
  valid string with `GoStr::of`. A missing element or map value is
  `GoStr::default()`, the empty string. Map keys compare and hash by their
  bytes, as Go's do.
- **Reads.** `x[i]` and `m[k]` are GoStrs. A variable defined by a range
  over the container, or by `v, ok := m[k]`, takes the element's (or
  key's) kind. A generic function of the package needs nothing more: the
  loader has made each instance a function of its own.
- **Refused, by name:**
  - a value of such a type (or holding one) passed to or returned from
    another package (`strings.Split`, `strings.Join`, `sort.Strings`), or
    read from another package's variable (`os.Args`), or held by a named
    type of another package (`sort.StringSlice`);
  - made an interface value (fmt's operands among them), or taken out of
    one by a type assertion or a type switch;
  - held by a global (the third run), by a struct a `sync.Mutex` guards,
    or by a library's exported function, type or variable;
  - passed in `go` or `defer`;
  - a pointer to such an element;
  - a variable a range or a lookup defines from a container whose
    strings are Strings, that then holds bytes;
  - a multi-value result stored in such an element when its kind differs
    from the element's, or when it comes from another package;
  - `m[k] += s` of a GoStr map value.

  Since a type's strings are GoStrs everywhere or nowhere, a package that
  stores such bytes in a `[]string` and also takes a `[]string` from
  `strings.Split` is refused. Such programs were refused before this run
  too (any GoStr stored in an element was), so none regresses; converting
  at those boundaries is left for later.
- **Golden** `gostr_elements` covers cuts of a word appended to a slice,
  ranged over and passed to functions; a literal, an assignment, `+=`,
  `append`, `make` and `copy`; comparisons and slices of elements; an
  array; a slice in a struct field; a map with GoStr keys (`++`, lookup,
  `v, ok`, `delete`, range) and one with GoStr values (missing keys
  included). Its output is byte-identical to gc's. No other golden
  changed. The reject golden `gostr_uses` changed one message: a range
  variable over a `[]string` that then holds bytes now gets the new,
  narrower refusal.
- **Fuzzing.** Each progen program keeps its byte strings in a `[3]string`
  array and as keys and values of maps, changes them, ranges over them,
  looks them up and deletes one. Arrays rather than slices: the programs
  also take `[]string` from `strings.Split`, which this run refuses beside
  a GoStr slice.

**Third run: globals.**

- **A global is a place, as a local is.** A package-level string
  variable of the program (of any of its packages, read or set as `v` or
  `pkg.V`) has the largest kind of the values stored in it: by its
  initializer, and by any assignment in the program, since any function
  may assign it. A GoStr global is an `rt::GoStr` in Rust, in the form a
  String global takes (RFC 0010):
  - nothing changes it after initialization: a static
    `LazyLock<rt::GoStr>`, its initializer converting a valid value with
    `GoStr::of`;
  - changed, and no goroutine reaches it: a thread-local
    `RefCell<rt::GoStr>`, made on first use, since a GoStr has no const
    constructor;
  - changed, and a goroutine reaches it (RFC 0002): a
    `LazyLock<rt::Shared<rt::GoStr>>`, one value behind a lock, used as a
    String one is.
- **Initializers are walked as function bodies are.** So the values a
  package-level initializer stores in elements, keys and fields count: a
  global slice, array or map (which the program may only read, RFC 0010
  and RFC 0019) or a struct global holding GoStrs is a static of them,
  read, ranged over, indexed, looked up and passed as any value of its
  type. Before this run the analysis did not see those initializers, so
  a global set to a slice that cuts a UTF-8 sequence (`var cut =
  word[:2]`) was emitted as a `String`, and did not build.
- **No new refusal.** A library exports no variable but a sentinel error
  (RFC 0014), so its users never see a GoStr global. What stays refused
  is refused for every global, as before: a changed slice, array, map or
  struct holding strings (RFC 0010), a global named in a function
  literal, and `string(b)` of a global `[]byte`.
- **Fixed on the way**, each found by this run's programs:
  - `for _, x := range xs` over a static slice of strings wrote
    `for x in &XS`, which does not build: a `LazyLock` is not iterable.
    It is now `(*XS).iter()`, as for numbers.
  - `%q` of a static string wrote `rt::quote(&*S)`, which clippy refuses
    (explicit_auto_deref); it is now `rt::quote(&S)`.
  - The layout of a static's initializer follows rustfmt in two more
    cases: a lone closure argument is held to its body's widths, not the
    call's, and a closure whose body is a struct literal breaks inside
    the literal.
- **Known gap, found by this run, not fixed:** a range by value over an
  array of strings binds its variable to the element by reference
  (`.iter()`) without the borrow checker knowing it (it records that for
  slices only), so such a variable used as a map key does not build, with
  Strings and GoStrs alike. progen indexes its array for that reason.
- **Golden** `gostr_globals`, a program of two packages: statics made by
  `string(b)`, a cut, a concatenation and a call; another package's
  static read as `pkg.V`; a `[]string`, a `[2]string`, a map with GoStr
  keys, one with GoStr values and a struct, filled by their initializers,
  then read, ranged over and looked up; and a global a goroutine and main
  both change. Its Rust holds no `RefCell`. `package_vars` gained a
  changed GoStr global (stored by a call, `+=`, a multi-value assignment
  and a valid string); it is the golden `testdata/shared-cells.txt`
  already lists for a global in a `RefCell`, so that list does not grow.
  Both print what gc prints, byte for byte. No other golden changed.
- **Fuzzing.** Each progen program has a static cut of a multibyte word,
  a `[2]string` and a map of byte strings filled by their initializers,
  and a string global it changes, on a stream of their own, so no program
  made before changed. The difftest's goroutine check runs main in a
  goroutine, which makes that global an `rt::Shared`.

## Testing

- Goldens per step: invalid bytes printed, ranged over, quoted and
  compared, each checked against gc.
- A test that no golden before this RFC changes, except step 2a's, whose
  change is reviewed.
- The difftest generator gains byte strings: `string([]byte{...})` with
  invalid bytes, and slices inside runes.

## Drawbacks

- Two string representations, chosen by an analysis, as `GoSlice` beside
  `Vec`: a program's string can change type when one byte conversion is
  added.
- Every provided `strings` function a `GoStr` reaches needs a byte
  version, or a refusal by name.
