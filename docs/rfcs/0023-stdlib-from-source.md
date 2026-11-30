# RFC 0023: Standard packages from their Go source

- **Status:** Accepted (2026-11-30), with the recommended option on each of
  the four decisions below and the conditions recorded under them. The
  coordinator decided for the project lead. Step 1 is built, and step 2 in
  part (see "Step 1 as built" and "Step 2a as built" below).
- **Author(s):** GoPatina contributors
- **Created:** 2026-11-30
- **Discussion:** the pull request that adds this file
- **Supersedes / superseded by:** extends [RFC 0009](0009-packages.md)
  (every package translated from source) and
  [RFC 0011](0011-provided-packages.md) (provided packages)

## Summary

Patina mode already translates a standard package from its Go source when
it does not provide the package (RFC 0009). This RFC is about making that
work for chosen packages: strconv first, then encoding/base64. It does not
add a new mechanism. It audits what in each package's source, and in the
packages it reaches, the subset still refuses, and turns those gaps into
subset steps that every program benefits from. Two packages whose source
closure cannot be translated within reason are provided in Rust instead, as
fmt is: flag and crypto/sha256. A rule refuses, by name, any package whose
closure the program reaches but patina mode cannot translate.

## Motivation

Nine refused programs in the parity corpus fail in one cluster, "uses the
standard package internal/strconv". Reading their imports shows that only
one of them, gobyexample/number-parsing, calls strconv. The other eight
reach internal/strconv through another package:

| program | imports | package that blocks it |
| --- | --- | --- |
| gobyexample/number-parsing | fmt, strconv | strconv |
| gobyexample/base64-encoding | encoding/base64, fmt | encoding/base64 (and strconv under it) |
| gobyexample/command-line-flags | flag, fmt | flag |
| gobyexample/command-line-subcommands | flag, fmt, os | flag, os.Args |
| gobyexample/sha256-hashes | crypto/sha256, fmt | crypto/sha256 |
| gobyexample/regular-expressions | bytes, fmt, regexp | regexp |
| gobyexample/text-templates | os, text/template | text/template |
| gobyexample/xml | encoding/xml, fmt | encoding/xml |
| gotour/methods/images | fmt, image | image |

The cluster's first refusal is in fact mono's (RFC 0022). internal/strconv's
`ftoa32` and `ftoa64` instantiate `shortFloat[F]` with `type F = float32`,
an alias declared inside the function, which mono refused. With that fixed
(step 1), each program meets the refusals of the packages it really uses.
They are audited below.

## The audit

Measured with go1.27.4 and the gopatina at this RFC, with mono's alias fix
applied. For each candidate, a program calls its main functions; the table
lists the packages translated from source for it, and what the subset
refuses in them. Provided packages, such as fmt, errors, sync and runtime,
end the closure.

**strconv** (Atoi, Itoa, FormatInt, ParseInt, ParseFloat, FormatFloat,
Quote). The closure is 6,554 lines:

| package | lines | unsafe | assembly | linkname |
| --- | --- | --- | --- | --- |
| math/bits | 693 | yes | 0 | 2 |
| internal/strconv | 3,442 | yes | 0 | 0 |
| internal/stringslite | 122 | yes | 0 | 0 |
| unicode/utf8 | 578 | no | 0 | 0 |
| strconv | 1,719 | no | 0 | 0 |

Its `unsafe` is a handful of conversions on hot paths. Where math/bits
uses it, the calls patina mode makes are intrinsics already (RFC 0009).
The program gives 181 diagnostics, 49 distinct. The ones that occur most:
- 38: a slice expression (`s[i:j]`) in internal/strconv, mostly a buffer
  read up to its length. This is RFC 0021's remaining step: slice
  expressions passed to functions and returned.
- 25: a value returned together with an error that may be non-nil. The
  parse functions return their partial results with a `*NumError`. This
  needs RFC 0012's error lowering to keep a value beside the error.
- 22: an `append(s, t...)` into a slice whose capacity is observed, and
  appends gc keeps on the stack (RFC 0021, decision 6).
- 15: an append whose result is not assigned back to its first operand
  (`return append(dst, ...)`).
- 9: a labeled statement (labeled `break` and `continue`).
- 6: converting a `[]byte` to a string. Patina strings are valid UTF-8, and
  these buffers are ASCII digits; Quote's are any UTF-8.
- 5: taking the address of a package-level variable (internal/strconv's
  tables).

**encoding/base64** (StdEncoding, URLEncoding, EncodeToString,
DecodeString). The closure is strconv's and 809 more lines
(encoding/base64 and internal/byteorder), with no `unsafe`, assembly or
linkname. It gives 41 diagnostics, 17 distinct: strconv's slice
expressions and byte strings, and its own:
- a `*Encoding` that the package-level encodings share (`StdEncoding`,
  `URLEncoding`, each a value its methods take by pointer);
- `copy` of slice expressions;
- a string constant that is not valid UTF-8 (the decode map);
- `new`.

**flag**. The closure is 28,287 lines, because flag uses reflect to find a
value's zero for its usage text. It pulls in reflect, which has `unsafe`,
assembly and 44 linknames, and unicode's tables. The program gives 2,980
diagnostics. Translating flag from source is not within reach.

**crypto/sha256**. The closure is 14,689 lines: the FIPS 140 module, its
AES, GCM and DRBG, the self-test and entropy source, with assembly in five
packages. Its generic Go path, `crypto/internal/fips140/sha256`'s
`blockGeneric`, is exact and small, but the package that calls it cannot be
reached without the rest. It gives 486 diagnostics.

## Decisions

1. **Per package: from source (recommended for strconv and
   encoding/base64), or provided in Rust (recommended for flag and
   crypto/sha256).**
   - From source is exact by construction: it is gc's own code, and each
     gap closed is a subset feature that programs use too.
   - Provided means a Rust implementation per function, as fmt and
     strings are (RFC 0011), checked against gc. That is the way for a
     package whose closure cannot be translated.
2. **The closure rule (recommended): a package is translated only when its
   whole closure the program reaches is.** Patina mode refuses, by name,
   the first function in the reach chain that leads to a refusal. The
   parity tool already reports it so (`calls strconv.Atoi, whose
   standard-library code patina mode does not support yet`). The rule
   keeps that, and stops mono from refusing generic code the program does
   not reach (step 1).
3. **Exactness against gc (recommended): a differential test per package.**
   For each package, a Go program calls its functions with a table of
   inputs, including:
   - edge values: empty, the integer limits, overflow, every base,
     invalid syntax;
   - floats from the difftest generator and from Go's own strconv tests,
     with every format, precision and bit size;
   - for Quote, invalid UTF-8.

   The program prints each result and each error with `%v`. Patina mode
   must print the same bytes as gc, the error values included:
   `*NumError`, its `Func`, `Num` and `Err`, `ErrSyntax` and `ErrRange`,
   and messages such as `strconv.ParseInt: parsing "x": invalid syntax`.
   From source, that is a test of the translation. Provided, it is the
   implementation's test. The generator gains strconv calls, as it gained
   the other provided packages.
4. **crypto/sha256's generic path (recommended: provided, the hash
   itself).** SHA-256 is fully specified, so a Rust implementation of
   `New`, `Write`, `Sum` and `Sum256` is exact by the standard. FIPS 180-4's
   test vectors and gc's output on the corpus's inputs check it.
   Translating `blockGeneric` from source alone would need its package's
   closure, which the audit rules out.

### Decided (the coordinator, 2026-11-30)

Each decision takes its recommended option, with these conditions:

1. **Per package.** strconv and encoding/base64 are translated from
   source; flag and crypto/sha256 are provided in Rust.
2. **The closure rule**, as proposed. "Generic code nothing reaches" is
   decided by a deterministic reachability pass from main and the exported
   roots, with the same result on every run. The first call in the reach
   chain is refused by name.
3. **Exactness**, as proposed, and also:
   - shortest round-trip float formatting (`'g'` and precision -1)
     against gc on a large random float corpus, not only Go's vectors;
   - ParseFloat of hex floats, of underscores with base 0, and bitSize
     32 rounding;
   - ParseInt and ParseUint at every bitSize boundary;
   - AppendInt and AppendQuote, if they are reached;
   - progen strconv calls in the difftest at each step, at 0 defects.
4. **crypto/sha256, provided:** the hash only (`New`, `Write`, `Sum`,
   `Sum256`, `Size`, `BlockSize`), checked with the FIPS 180-4 vectors and
   with chunked writes of random lengths against gc.

Conditions on the provided packages, flag and crypto/sha256:

- **The provided API is minimal.** A function not provided is refused by
  name, never stubbed.
- **flag** reproduces Go's exact usage text and error messages, and exit
  status 2, for bad flags and for `-h`. A table of argument vectors tests
  it against gc. `os.Args` comes with it.
- **Provided Rust code** is covered 100%, and passes clippy and rustfmt as
  emitted code does.
- **No new third-party crate** goes into emitted programs without asking
  the coordinator first. A hand-written SHA-256 is fine.
- **docs/compat.md** marks each package "from source" or "provided".

**Order:** the mono alias fix first, then strconv in several runs, then
encoding/base64, crypto/sha256 and flag.

## Steps

1. **mono's alias fix, and generic code nothing reaches.** A type argument
   that is an alias declared in a function is written as the type it
   stands for. mono expands only generic code a translated package's
   reached declarations use, so a refusal in unreached generic code no
   longer refuses the program.
2. **strconv from source.** Close its gaps, each as a subset feature with
   goldens of its own:
   - slice expressions passed to functions and returned (RFC 0021's
     remaining step);
   - a value returned beside a non-nil error (RFC 0012);
   - `append(s, t...)`, and an append assigned elsewhere;
   - labeled `break` and `continue`;
   - `[]byte` to string, where the bytes are checked valid UTF-8 or
     refused;
   - the address of a package-level table.

   Corpus: gobyexample/number-parsing. Each gap is a run of its own, in
   this order, the largest first.
3. **encoding/base64 from source.** Its own gaps: the shared package-level
   `*Encoding`, `copy` of slice expressions, and a byte table that is not
   UTF-8 (a `[256]uint8` in Rust). Corpus: gobyexample/base64-encoding.
4. **crypto/sha256, provided.** Corpus: gobyexample/sha256-hashes.
5. **flag, provided**, with `os.Args` (a provided `Vec<String>`): `String`,
   `Int`, `Bool`, `Parse`, `Args`, `NewFlagSet` and its methods, and Go's
   exact usage and error text. Corpus: gobyexample/command-line-flags and
   command-line-subcommands.

The programs that need regexp, text/template, encoding/xml or image are
out of this RFC's scope.

### Step 1 as built

- **Aliases declared in a function** (`mono.unlocal`). A type argument is
  first written with each function-local alias replaced by the type it
  stands for, inside pointers, slices, arrays, maps and channels too. So
  `shortFloat[F]` with `type F = float32` is `shortFloat_float32`.
- **The reachability pass** (`mono.reachable`), in a package other than
  main. The roots are:
  - its exported functions and types;
  - `init` and `main`;
  - every package-level variable, whose initializer may run;
  - its exported constants.

  A declaration is reached when a reached one uses what it declares, and
  a type brings all its methods. The closure is a set, so it is the same
  whatever order it is found in, on every run. An instantiation in a
  declaration outside it is neither written out nor refused. Every
  declaration outside it is blanked out, so none is left using one that
  went. This is safe: what main reaches in the package is reached from
  its exported roots. A package with no such instantiation is not
  touched, and the reach from main still decides what is translated
  (RFC 0009).
- **What it changes.** The nine programs of the internal/strconv cluster
  now meet the refusals of the code they reach, the ones the audit
  lists, instead of mono's. No program newly matches yet; step 2 begins
  on strconv's.
- **Byte-identical.** No golden changed.

### Step 2a as built

The first of step 2's runs takes the largest gap: slice expressions, which
in strconv are mostly strings sliced, and arrays and slices passed to the
functions that fill or read them.

- **Strings.** `s[i:j]` of a string is `rt::substr`. It checks the high
  bound, then the low, with Go's messages (`[:5] with length 3`,
  `[2:1]`, `[-1:]`). It is a `&str` where the string is read: an
  argument, a print, a comparison, or `len`. It is an owned `String` where
  it is kept, which Go's sharing of the bytes cannot tell apart, since
  strings do not change. A bound inside a UTF-8 sequence is allowed in Go
  and gives bytes a Rust `str` cannot hold. As built, `rt::substr`
  panicked there, a deviation; [RFC 0024](0024-strings.md) step 1
  removed it. `rt::substr` now takes only strings proven ASCII, and any
  other slice is an `rt::GoStr`, Go's bytes. RFC 0004's suffix arguments
  no longer take strings, which the substring covers.
- **Slice expressions passed to functions** (`ArgSlices`). `f(s[i:j])`
  (two or three indexes) of a slice variable, a view or a local array,
  passed to a parameter of a function of the program, is a view of the
  array lent for the call:
  - `&s.view(i, j)`, or `&mut s.view_mut(i, j)` for a parameter that
    writes its elements;
  - for an array, `rt::array_view` and its kin.

  The parameter, a `&[T]` or `&mut [T]`, takes the view by deref, so the
  callee is unchanged. A slice passed so is a GoSlice, since `j` may
  reach past its length up to its capacity, as in Go. RFC 0004's
  suffix, `f(s[i:])` of an `[]int` that stays a `Vec`, is planned by the
  borrow checker as before. The borrow checker records a write through
  such an argument as a change of the slice. Its conflict check refuses
  another argument reading the same slice. A parameter that keeps or
  replaces its argument (one owned), or whose capacity the callee
  observes, is refused by name (`slice_arg_kept`, `slice_arg_cap`).
- **What remains of strconv's slice expressions:** `string(a[i:j])` (bytes
  to a string, a later run), `append(dst, s[i:m]...)`, a range over
  `s[:m]`, and slices of a field's array (`d.d[:]`).
- **Byte-identical.** No golden before this step changed. The goldens are
  `goslice_args` and `substr_panic`.

## Testing

- A golden per subset feature of step 2, checked against Go.
- Decision 3's differential test per package, run by the gates, with the
  inputs above.
- For crypto/sha256, the FIPS 180-4 vectors.
- For flag, every flag kind, `-h`, and each error's text and exit status.
- No existing golden changes, and difftest stays at 0 defects.

## Compatibility

Default mode is unchanged. No program patina mode accepts today changes:
each package is refused today.

## Drawbacks

- Step 2 is several runs before strconv works at all, since every gap in
  its closure must close first.
- Provided packages are Rust code to maintain beside Go's, and to check
  again at each Go release (RFC 0003). Flag's usage text, in particular,
  follows gc's.

## Alternatives

- **Provide strconv in Rust too.** It would be faster than step 2, but the
  floats would have to match gc's `ftoa` and `atof` exactly. That is the
  code with the most edge cases, and translating gc's own avoids it. The
  subset features step 2 needs are wanted by programs anyway.
- **Translate flag from source** after growing the subset to reflect and
  unicode's tables. That is not within reach, and it would bring reflect,
  which RFC 0001 excludes.

## Unresolved questions

- Whether `[]byte` to string, in step 2, checks the bytes at run time and
  panics or refuses on invalid UTF-8. Go has no such failure. A string
  that is not UTF-8 is a Go string, and patina strings cannot hold one.
  The recommendation is to refuse the conversion where the bytes may not
  be valid UTF-8, and accept it where they are only digits or are checked
  (strconv's), case by case.
