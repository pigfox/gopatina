# RFC 0025: Go's own test suite as a measure of patina mode

- **Status:** Draft
- **Author(s):** GoPatina contributors
- **Created:** 2026-12-05
- **Discussion:** the pull request that adds this file
- **Supersedes / superseded by:** none

## Summary

Go's source tree carries a test suite of its own, `test/`: about a
thousand single-file programs with the output gc must print. This RFC
proposes running its `run` cases through `gopatina build -patina`, at the
Go release GoPatina already pins (`toolchain.json`, now 1.27.4), and
reporting for each case whether patina mode refuses it, builds and prints
what Go prints, or gets it wrong. The result is a second number beside the
coverage measure ([COVERAGE.md](../COVERAGE.md)), not a replacement for
it, and a frozen pass list that a later change may not shrink.

## Motivation

GoPatina has three ways of knowing it is right today: the golden
programs, the generated programs of `gopatina-difftest`, and the coverage
measure. The golden programs and progen are ours, so they test what we
thought of. The coverage measure counts how much real Go the subset
checker accepts, but it translates and runs nothing (COVERAGE.md, "Known
biases": "An upper bound for what patina mode builds").

`test/` is the opposite on both counts. It was written by the Go team to
pin down gc, including the corners of the specification (conversions,
shifts, constant arithmetic, method sets, closures in loops, panics and
their messages), and every `run` case says what it must print. A case
patina mode accepts and gets wrong is a miscompile that progen did not
generate. A case it refuses tells us which language feature stands
between the subset and that program, which is the same question the
coverage measure answers for library code, asked of programs.

Other Go implementations publish their pass counts on this suite (see
"Prior art"). We want a number of our own that anyone can reproduce from
the repository, at a Go release we name.

## Guide-level explanation

```sh
go build -o gopatina ./cmd/gopatina
go run ./cmd/gopatina-gotest -gopatina ./gopatina -json gotest.json -md gotest.md
```

`gopatina-gotest` fetches the source archive of the Go release pinned in
`toolchain.json` (`go1.27.4.src.tar.gz`), checks its SHA-256 against the
one recorded in `testdata/gotest/lock.json`, and unpacks only `test/`.
For each selected case it builds the file twice, with the Go toolchain of
the same release and with `gopatina build -patina`, runs both, and puts
the case in exactly one row:

| Outcome | Meaning |
| --- | --- |
| `pass` | patina mode built it, and its output and exit status equal the case's `.out` file and Go's |
| `refused` | the subset checker or the borrow checker refused it, with a diagnostic; the report keeps the first diagnostic and its feature (the categories of `internal/coverage`) |
| `mismatch` | it built, and printed something else or exited differently: a defect |
| `build-failed` | patina mode accepted it and rustc or clippy did not: a defect |
| `timeout` | either side ran past the limit |
| `go-failed` | Go itself did not build or pass the case on this machine: not counted against GoPatina, listed |

The report gives the counts, the share passing of the cases Go passes,
the refusals ranked by feature (how many cases each feature blocks, and
how many it alone blocks), and every defect with its file name.

`testdata/gotest/pass.txt` is the frozen pass list. A run fails when a
case on the list does not pass (after one retry alone, for a timeout), and
prints the new passes without failing; adding them is a reviewed change,
like the parity baseline (`testdata/parity/baseline.json`).

## Reference-level explanation

### The pinned corpus

- **Release.** The suite is `test/` of the Go release in
  `toolchain.json`'s `go.pinned`, the one CI and `scripts/gates.sh`
  already build with. The toolchain module that `GOTOOLCHAIN` downloads
  (`golang.org/toolchain`) does not contain `test/`, so the source archive
  is fetched from `https://go.dev/dl/` and pinned by hash: for go1.27.4,
  `73cfb8571aec0c01177687db87163d46aa20e9779672772891aa17654d9a6099`
  (measured 2026-12-05).
- **Bumps.** `scripts/go-bump.sh` also rewrites `lock.json` (release and
  hash) and re-runs the suite; a case that leaves the pass list on a bump
  is reviewed in that pull request like any other.
- **Why our own release, not another project's numbers.** The research
  behind this RFC (2026-11-30) tried to reproduce the figure Yaegi
  published for its v2 release, 1044 of 1066 `run` cases, from the
  `v2.0.0` tag's harness (`compare/gotestdir`), and could not. The tag's
  README counts 1040 `run` cases, measured on go1.26.9, with gc passing
  1040 of 1040 and `cmd/yaegi` 1023; its gate script names go1.27.3. 1066
  is most likely the `run` count of a later go1.27 `test/` after build-tag
  filtering, measured after the tag. The counts move with the release
  (Go 1.27.1's `test/` has 1071 files whose recipe is `run` in the
  directories Yaegi uses, before build-tag filtering; Go 1.27.4's has
  1074), so a share is only meaningful with the release it was measured
  on, and the harness that measured it. We pin both and publish both.

### Which cases

- **Directories**, top-level `*.go` files only, as Yaegi selects them:
  `.`, `ken`, `chan`, `interface`, `internal/runtime/sys`, `syntax`,
  `fixedbugs`, `abi`, `typeparam`, `typeparam/mdempsky`.
- **Recipe.** The first comment line that is not a build constraint, as
  gc's harness (`cmd/internal/testdir`) reads it. Only `run` is in scope: one file, built and
  run, its output compared with the `.out` file beside it, or with
  nothing when there is none. Go 1.27.4 has 1074 such files in those
  directories before build-tag filtering (measured 2026-12-05).
- **Build tags.** Evaluated for the platform of the run (`linux/amd64` on
  the test server), `gc`, and `go1.N` for every release up to the pinned
  one. A file whose constraint is false there is not selected, and the
  report counts it.
- **Flags.** A `run` case with arguments to the compiler (`run
  -gcflags=...`) is listed as `skipped-flags` and not built: patina mode
  has no equivalent of gc's flags. Arguments to the program are passed.
- **Out of scope for now.** `rundir`, `runindir`, `runoutput`,
  `buildrun` and `buildrundir` (several packages or generated input),
  `compile*`, `build*`, and every `errorcheck*` recipe. `errorcheck` asks
  whether gc reports a given error; patina mode reports Go's errors
  through gc itself (go/types), and a subset refusal is not the error the
  case expects, so the question does not carry over. The report counts
  each recipe it leaves out.
- **Hard exclusions**, named in the harness with a reason each: cases
  that read files beside them through `os.Args[0]` or the working
  directory, as Yaegi's `needsTestdir` list does
  (`fixedbugs/bug369.go`, `fixedbugs/issue21317.go`, `linkobj.go`).

### Comparing

- Output is standard output and standard error together, with `\r\n`
  written as `\n`, compared with the `.out` file (absent means empty), as
  Yaegi's `checkOutput` and `test/run.go` do.
- Exit status must equal Go's. For a case that panics, the first line of
  standard error must equal Go's, as `gopatina-difftest` already requires
  of its panic cases; the stack trace after it is not compared.
- `-patina` builds go through the same `gopatina` binary and cache rules
  as the difftest, one case per crate, with a time limit per build and per
  run (defaults: 2 minutes and 10 seconds).

### Where it runs

- On the test server, not a workstation, and in a scheduled workflow
  (weekly, and on demand), like `parity.yml`. It is not a pull-request
  gate: about a thousand cargo builds take far longer than the rest of CI.
  A pull request that changes the subset or the emitters may run it by
  hand and quote the report.
- The pass list is the regression gate: the scheduled run fails, and
  opens an issue, when a listed case stops passing.

### The coverage measure stays

`gopatina-coverage` keeps measuring what it measures: the share of
functions of the standard library and 51 modules that the subset accepts,
with intervals, and the TinyGo comparison. Neither number replaces the
other:

| | Coverage measure | Go test suite |
| --- | --- | --- |
| Code | libraries, as written for production | programs written to test a compiler |
| Runs | the subset checker only | subset, borrow checker, rustc, clippy, the binary |
| Finds | which features block real code | the same, and miscompiles |
| Unit | functions, lines, packages | cases |

The README and the site may quote either only with its release, its date
and the harness commit, and never as a share of "Go" without saying which
cases.

## Compatibility

Default mode and `-emit-rust` are untouched: this adds a command, two
files under `testdata/gotest/` and a workflow. No program changes
meaning.

## Drawbacks

- The fetch adds a network dependency to the measure (the archive is
  35 MB for go1.27.4; it is cached by hash).
- `test/` is written for gc. Many cases test what patina mode refuses by
  design (`unsafe`, `reflect`, goroutine scheduling corners), so the
  share will be low for a long time, and a low number is easy to quote
  without its context. The report therefore leads with the refusals by
  feature, not with the share.
- One more scheduled job to keep green.

## Rationale and alternatives

- **Use Yaegi's harness and frozen list as they are.** Its selection and
  comparison rules are good and we follow them, but its list is of what
  Yaegi passes, at a release we do not build with, and its published
  totals could not be reproduced from its tag. A harness of our own, at
  our pinned release, is reproducible from this repository alone.
- **Run every recipe.** `errorcheck` does not carry over (above), and the
  multi-file recipes need package support the suite does not yet have a
  shape for; they can be added one recipe at a time.
- **Count only passes.** A refusal is information (which feature blocks
  the case); a mismatch is a defect. Folding both into "not passing"
  would hide the one result that matters most.
- **Not doing this.** We would keep testing only what we wrote ourselves.

## Prior art

- **Go** (`cmd/internal/testdir`, formerly `test/run.go`): the harness
  this suite was written for; the recipes and the output rule come from it.
- **Yaegi** v2.0.0 (`compare/gotestdir`): the closest model. Its
  directories, recipe rule, build tags (`linux amd64 unix gc cgo` and
  `go1.N` up to N=26), output rule and three hard exclusions are the ones
  above. Its frozen pass list (`results/govm.tsv`, 2343 passes over all
  recipes) is a regression gate in the same way.
- **marmot** (github.com/Gaurav-Gosain/marmot), an experimental Go
  compiler on MLIR and LLVM that keeps go/types, SSA and the standard
  library's source. It builds each conformance program with itself and
  with stock Go and compares standard output, standard error and exit
  status, as proposed here. Its site (`marmot.gaurav.zip/docs/trust`,
  last updated 2026-12-02) reports a "goroot" tier, "single-file
  programs from Go's own test suite", at 106 of 108; it does not say
  which directories of `test/` or which Go release. These are its own
  figures; we have not reproduced them.
- **TinyGo** publishes per-package importability and test results for the
  standard library, already the floor of the coverage measure
  (COVERAGE.md, "The standard library against TinyGo").
- **gccgo** runs a copy of gc's `test/` in GCC's own test suite
  (`gcc/testsuite/go.test`).

## Unresolved questions

- Whether the selected directories should grow beyond Yaegi's.
  (`test/codegen` holds `asmcheck` cases only and stays out.)
- Whether a case refused for a feature RFC'd as out of scope (`reflect`,
  `unsafe`) is counted apart, as the coverage measure excludes those
  functions, so the share is of the cases in scope.
- Where the scheduled run's reports are kept (a branch, as the bench
  results are, or workflow artifacts).

## Future possibilities

- The multi-file recipes (`rundir`, `runindir`, `buildrundir`) once
  RFC 0009's packages cover them.
- Running the same cases under `-emit-rust` for `darwin/arm64` and the
  other targets in `internal/patina`, refusals only, since a Rust target
  changes word sizes and multiply-add fusion.
- A `-race` row once goroutines (RFC 0002) reach the cases in `chan/`.
