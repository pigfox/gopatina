# RFC 0024: Go strings that may not be valid UTF-8

- **Status:** Accepted (2026-11-30, option (b); the coordinator decided
  for the project lead, with the conditions under "Decisions")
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
