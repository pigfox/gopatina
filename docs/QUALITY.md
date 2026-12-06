# Quality and performance policy

GoPatina's mission is that Go developers get Rust's performance and safety
without the painful Rust learning curve. Two standing rules follow from it:
everything is tested, and everything patina mode produces is measured against
Rust.

## The two bars

GoPatina holds itself to two measurable bars. Each is a target until a run
on the test server meets it. On 2026-11-22 the speed bar was met on its
primary metric, user instructions; its result on run time, and the
correctness bar, are pending. [BENCHMARKS.md](../BENCHMARKS.md) and
<https://gopatina.org/evidence> give the status of each.

### Speed: equivalent to hand-written Rust within ±0.5%, at 5σ

For each benchmark, let μ be the mean of the paired log ratios
ln(T<sub>GoPatina</sub> / T<sub>Rust</sub>) over interleaved runs, and
δ = ln(1.005) ≈ 0.0049875, so the margin on the ratio is (1/1.005, 1.005),
about ±0.5%.

- **Hypotheses.** H₀: |μ| ≥ δ (the two differ by at least the margin);
  H₁: |μ| < δ (equivalent).
- **Test.** Two one-sided tests (TOST, Schuirmann 1987), each at
  α = P(Z > 5) = Φ(−5) ≈ 2.87 × 10⁻⁷. H₀ is rejected, and the benchmark
  called equivalent, exactly when the (1 − 2α) confidence interval
  μ̂ ± t<sub>1−α, N−1</sub> · s / √N lies inside (−δ, δ), where μ̂ and s are
  the mean and standard deviation of the N log ratios. The verdict is
  *slower* or *faster* when the interval lies wholly beyond +δ or −δ, and
  *inconclusive* otherwise.
- **Runs.** The binaries alternate in ABBA order after warm-up runs, so slow
  drift affects both alike. N is chosen from a pilot run's s:
  N ≈ (5 · s / (δ − |μ̂|))².
- **Metric.** Wall time by default; user instructions and cycles from the
  CPU's counters when the machine allows them. With counters, user
  instructions are the primary metric: other processes do not change them,
  and they vary by about a millionth between runs. They count work, not
  time, so the bar is reported as met on instructions, and separately as
  met on run time once cycles or wall time also pass on a quiet machine.
  Every result names its metric.

### Correctness: the Six Sigma bar, at most 3.4 defects per million

A test is one generated program, or one panic case, built with Go's
reference build (`go build -gcflags=all=-N -l`: optimization and inlining
off, the closest the gc compiler comes to the language specification) and
with `gopatina build -patina`. Where gc fuses float multiply-adds (arm64,
amd64 from `GOAMD64=v3`), the reference is the default `go build`, which
GoPatina matches there (go-rust-disconnects.md, entry 35), and `-N -l`,
which keeps locals in memory and so fuses less, is the other build; the
golden programs of gc's miscompiles (`testdata/golden/gc_*`) keep `-N -l`. It is a defect when the patina binary's
standard output, first line of standard error or exit status differs from
the reference build's, or when patina mode fails to build it. Each batch is
also built with plain `go build`; a program whose optimized Go build prints
something other than the reference build is a **Go compiler disagreement**,
recorded and kept for review, and not a GoPatina defect. Two have been found
(2026-11-22): optimized gc builds on amd64 (one program from Go 1.22.0, the
other from Go 1.26.0, both up to 1.27.1, the newest tested) printed
results that contradict the specification and a hand calculation, while the
reference build and GoPatina agreed with both
(`testdata/golden/gc_inline_carry_*`). Let p be the probability that a
test is a defect, and p₀ = 3.4 × 10⁻⁶.

- **Where 3.4 per million comes from.** It is the Six Sigma convention
  (Harry 1988): a process whose mean lies 6σ from its specification limit,
  allowing the conventional long-term drift of the mean by 1.5σ, leaves
  6 − 1.5 = 4.5σ, and P(Z > 4.5) ≈ 3.4 × 10⁻⁶, that is 3.4 defects per
  million opportunities (DPMO).
- **Hypotheses.** H₀: p ≥ p₀; H₁: p < p₀.
- **Test.** With 0 defects in N independent tests, the exact one-sided upper
  bound on p at confidence 1 − α is 1 − α<sup>1/N</sup>, which is below
  −ln(α) / N. H₀ is rejected at level α when N ≥ −ln(α) / p₀.
- **The bar: 6σ confidence.** α = P(Z > 6) = Φ(−6) ≈ 9.87 × 10⁻¹⁰, so the bar
  is met by 0 defects in at least **6,099,050** tests. The project lead chose
  the higher confidence on 2026-11-21: "I think the higher sigma is better,
  right?"
- **The milestone: 95% confidence.** α = 0.05, the usual reading of Six
  Sigma: 0 defects in at least 881,098 tests, where −ln(0.05) / N ≈ 3 / N is
  the rule of three (Hanley and Lippman-Hand 1983). It is reported on the
  way to the bar, as a milestone, not as the bar.
- **Between them,** 5σ confidence (α ≈ 2.87 × 10⁻⁷, the speed bar's) would
  need 4,430,882 tests.
- **What it covers.** The bound is for programs drawn from GoPatina's
  generator (below), inside the phase 1 subset; it says nothing directly
  about other programs.

## Testing

### Unit tests: 100% coverage, enforced

- Every Go package in this repository has **100.0% statement coverage**
  from its unit tests.
- CI enforces it: the `test` job runs
  `go test -race -covermode=atomic -coverprofile=coverage.out ./...` and fails
  if `go tool cover -func=coverage.out` reports a total below `100.0%`.
- A pull request that lowers coverage does not merge. Code that cannot be
  reached from a test is a design smell; restructure it (for example, inject
  the dependency) rather than excluding it.
- Check locally before pushing:

  ```sh
  go test -race -coverprofile=coverage.out ./...
  go tool cover -func=coverage.out | tail -n 1   # must say 100.0%
  ```

Coverage is a floor, not the goal: tests must assert behaviour, not just
execute lines.

### Other test layers, by phase

Each phase of the roadmap in RFC 0001 adds a layer, and that layer is a
requirement for the phase to be complete, not an extra.

Phase 1 has its layers, and the borrow-checker layers for the phase 1
subset: golden crates in `testdata/golden/*/rust`
(`go test ./internal/emit -update` rewrites them), `-explain` reports and
exact rejection diagnostics in `testdata/*/*/explain.txt` and `want.txt`
(`go test ./internal/borrow -update`), the emitter's own `-explain` lines for
loop specialization in `testdata/golden/*/emit-explain.txt`
(`go test ./internal/emit -update`), the differential, compile, clippy (`-D warnings`, with a documented allow
list for Go-faithful patterns), rustfmt
and `gopatina verify` tests in `internal/patina/rust_test.go` (run with
`GOPATINA_RUST_TESTS=1` by the `toolchains` workflow, with Rust stable and the
MSRV), and `FuzzCheck`, `FuzzBorrow` and `FuzzEmit`, run by CI for 60 seconds
each. The differential tests build the Go program with Go's reference build
(`go build -gcflags=all=-N -l`) and compare
standard output, the first stderr line (Go's stack trace after a panic is
ignored) and exit status; the emitted binary prints Go's panic wording itself,
so no translation happens in the test. `gopatina fix` and its tests are
planned.

### Defect rate: generated differential tests

The golden programs are written by hand, so they test what their authors
thought of. `cmd/gopatina-difftest` measures a defect rate instead. It builds
random programs inside the phase 1 subset, made by `internal/progen`, with
Go's reference build and with `gopatina build -patina`, runs both, and counts
every program whose output differs, or that patina mode fails to build, as a
defect. The programs exercise wrapping integer arithmetic (including
`MinInt64 / -1`), shifts, bitwise operators, `min` and `max`, slices and
`append`, `switch`, helper calls, string building and formatted printing,
and a named integer type of a random width (every integer type, RFC 0007 and RFC 0008) with a `String`
method, wrapping arithmetic in that width (shifts up to past the width), and
a named slice of it with pointer-receiver methods, and float-to-integer
conversions of values far out of range, NaN and the infinities (from
`float64` and `float32` to every integer width), `float32` arithmetic and
printing, shifts by run-time counts of every integer type, declarations of
a second package of the same program (types, methods, constants,
functions) used across the package boundary, package-level variables read
and changed in statements that also call what changes them (the oracle
decides an order the Go specification leaves open: gc calls first, RFC
0010), and fmt
widths and flags (a width on a slice, `%x` with the `0`, `#` and `-` flags
on integers, strings and bytes);
each is valid Go that terminates without a panic. They also contain the
loop nests RFC 0006 specializes (counted, sieve-like and cube nests over a
slice made with a variable length), now and then at exactly a
specialization threshold. Program k depends only on
the seed and k, so a failure is reproducible and a run can be split across
machines with `-start`.

Programs are built many to a batch, one Go package and one crate, and
compared program by program through marker lines. Each batch ends with one
more program, its panic case. In most batches it panics at run time: an
index out of range (of a slice or a string, positive or negative), an
integer division or remainder by zero, a `make` length or capacity out of
range, an explicit `panic`, or a cube nest one past its RFC 0006
threshold, where the general copy must reproduce Go's wrap-around and index
panic. It must match Go's output, the first line of
Go's standard error and Go's exit status. Programs and panic cases together
are the tests. With no defect among N tests, the upper bound on the defect
rate at confidence 1 − α is below −ln(α) / N: 881,098 defect-free tests bound
it at 3.4 per million with 95% confidence (the milestone), and 6,099,050 with
6σ confidence (the bar, [above](#correctness-the-six-sigma-bar-at-most-34-defects-per-million)).
The runs above are on amd64. The `difftest-arm64` workflow, started by
hand, runs the same seed on an arm64 runner. There gc fuses a float
multiply and add into one rounding (`FMADDD`, also with `-N -l`), as the
specification allows, and Rust does not, so its defects measure how often
that changes a program's output; it changes nothing.

A long run belongs on the test server, not a workstation. With 150 programs
to a batch, each part of 98,000 programs is 98,654 tests (one panic case per
batch); parts 0 to 8 (887,886 tests) reach the milestone, and parts 0 to 61
(6,116,548 tests) the bar:

```sh
go build -o gopatina ./cmd/gopatina && go build -o gopatina-difftest ./cmd/gopatina-difftest
for i in $(seq 0 61); do
  ./gopatina-difftest -seed 1 -start $((i*98000)) -programs 98000 -per 150 -jobs 6 \
    -gopatina ./gopatina -failures difftest-failures \
    >difftest-part$i.json 2>difftest-part$i.log
done
```

Each part is independent of the others (program k depends only on the seed
and k), so a stopped run resumes at the first part without a report, and
the parts' tests add up.

Each report (`difftest-part<i>.json`) gives programs, panic cases, tests,
defects, defects per million tests and, with no defects, the 95% and 6σ
bounds for that part; `difftest.log` lists each batch as it finishes, and failing
batches are kept with both outputs under `difftest-failures`.

A run's disk use is bounded. Each batch builds in a directory of its own,
with its crate cache and cargo targets, removed once it is compared; the
run's own Go build cache is cleared whenever it passes `-gocache-max` (2048
MiB by default), since it keeps every batch's packages, never used again.
Before each batch the run checks the disk holding its working directory:
below `-min-free` percent free (15 by default) it clears the Go build
cache, and if that is not enough it stops with an error naming the batch
to resume from with `-start`. Everything the run made goes when it ends,
also on SIGINT or SIGTERM, which first stop every build and program
running, with what each started (each runs in a process group of its own),
so none fills the directory again once it is removed. A run killed
outright leaves its temporary directory, which the next run removes once
that run's process is gone.

Two more checks run beside the comparison:
- **Lint** (`-lint N`, default every 10th batch): the batch's crate from
  `gopatina build -emit-rust` must pass `cargo clippy -D warnings`, as the
  golden crates must. Some lints are allowed here because the random Go
  program itself trips them: `x % 1`, `x = x`, `else { if }`, code after a
  `panic`, and so on. Hand-written Rust translating that Go would trip them
  too. The list is `inputLints` in `cmd/gopatina-difftest/extra.go`.
  Anything else is a defect (`lint_failed`). A lint check is not counted as
  a test.
- **Library** (`-libraries N`, default every batch): `internal/progen`
  makes a library package that exercises what RFC 0014 exposes, and
  GoPatina emits it as a crate. A Rust program calls the crate, and its
  output must match a Go program calling the package. Each check is a test
  (`library_checks`); a difference, or a crate that doesn't build, is a
  defect (`library_failed`), kept under `difftest-failures/seed<s>-lib<k>`.
- Both need `cargo` (`-cargo`). A machine without clippy stops the run
  rather than passing it.

### Parity on real programs

Generated programs overstate parity: the generator writes what the subset
accepts. `gopatina-parity` measures GoPatina on programs written for
people, the corpora in `testdata/parity`: Go by Example (CC BY 3.0) and A
Tour of Go (BSD-3), vendored unchanged with each one's licence and
attribution, 190 programs.

```
go run ./cmd/gopatina-parity -gopatina $(which gopatina) -md parity.md
```

Each program is copied into a module of its own and taken through: Go
(built, then run three times), `gopatina build -emit-rust`, `cargo build
--release`, `cargo clippy -D warnings`, and the Rust binary's run, whose
standard output, exit status and (for a nonzero status) first line of
standard error must equal Go's. A program is **skipped**, never counted as
passing, when it imports a package outside the standard library, uses the
network, runs other programs or waits for signals; when Go does not build
it or it does not finish; when its output varies between Go runs; or when
`testdata/parity/skip.txt` lists it (output that varies, but not always
within three runs: the clock, map iteration order, goroutine scheduling).
Failures are grouped into clusters by a fingerprint, the message with the
program's own names and numbers replaced; a diagnostic inside a standard
package's source counts once, as "uses the standard package P".

The report gives three rates of the programs tested: accepted by patina
mode, compiled to Rust, and matching Go's output. The baseline
(`testdata/parity/baseline.json` and `.md`, GoPatina b343cd0, go1.27.1,
2026-11-25):

| of 139 tested (51 skipped) | programs | rate |
| --- | --- | --- |
| accepted by patina mode | 33 | 23.7% |
| compiled to Rust | 32 | 23.0% |
| output matches Go | 30 | 21.6% |
| clippy clean (of 32 compiled) | 30 | 93.8% |

The largest clusters: the standard package `math` (16 programs), channel
types (13), `unicode/utf8` (11), the go statement (10) and
`internal/stringslite` (10, through `strings`). The run's Rust-side
failures are GoPatina defects to fix: two crashes (an index out of range
in gopatina, regular-expressions and text-templates), a literal out of
range for its Rust type (numeric-constants), and an interface holding a
pointer without a String method printed through `unreachable!` where Go
prints `&{Hello}` (interface-values, interface-values-with-nil).

The parity workflow runs it every Monday and on demand, not on pull
requests; it fails when fewer programs are accepted, compiled or matched
than in the baseline (counts, not rates: a program may move between
skipped and tested). It also fails when a program tested in both ends
at an earlier stage than in the baseline (crashed, refused, not
compiled, mismatched, matched, worst first) or stops being clippy
clean, even when the counts hold: a refusal by name that becomes a
crash is a regression the totals hide. A change that raises the numbers updates the
baseline in the same pull request. Each such change adds a row to
`testdata/parity/history.md`, so the trend shows.

| Phase | Required test layers (in addition to 100% unit coverage) |
| --- | --- |
| 0: pass-through CLI | CLI tests that run a stand-in `go` command and check arguments, streams and exit status are passed through unchanged |
| 1: `-emit-rust` and `-patina` | **Golden tests**: each Go input in `testdata/` has the exact Rust it must produce, reviewed in the pull request. **Compile tests**: every golden output builds with stable `rustc`. **Differential tests**: the Go program run with `go run`, and the `-patina` binary, print the same output. |
| 2: borrow checker | **Rejection tests**: programs that must not compile, each with the exact Go-style diagnostic. **Fix tests**: each automatic fix, its `-explain` report and its `gopatina fix` rewrite. **Agreement tests**: nothing GoPatina accepts is rejected by rustc. **Fuzz tests** (`go test -fuzz`) on the checker and the emitter, run in CI for a fixed time budget. |
| 3: concurrency (RFC 0002) | Race tests under `-race` for default mode, and tests that patina mode rejects or fixes programs with data races. |
| 4: stdlib and interop | Integration tests that build small real programs and call real Rust crates. |

## Performance: shadow Rust and keep up

### Policy

- **What is measured.** A benchmark suite of small, classic programs, each
  written twice: in Go (built with `gopatina build -patina`, which compiles the
  generated crate with rustc in release mode) and as equivalent, idiomatic,
  hand-written Rust.
- **Against which Rust.** The latest stable Rust toolchain at the time of the
  run (`rustup toolchain install stable`). **Both** Rust binaries, GoPatina's
  and the hand-written one, are built by that same rustc
  (`bench/run.sh --toolchain same`, the default): GoPatina's crate pins an
  older rustc for reproducible builds, and different rustc releases generate
  different machine code for the same source, so comparing across releases
  measures the compilers, not GoPatina. The comparison as shipped (GoPatina
  with its pinned rustc, `--toolchain shipped`) may be reported beside it,
  labelled as such, but is not the bar. The rustc that built each binary is
  read from the binary itself and recorded with every result, together with
  the Go version, the GoPatina commit, the machine and the operating system.
- **What is reported.** For each benchmark, the ratio of GoPatina's time (and
  peak memory) to hand-written Rust's and to plain Go's, with the spread over
  repeated runs.

### Where benchmarks run

There are two kinds of run, and they are kept apart:

- **Per pull request, on GitHub-hosted runners: ratios only.** For every pull
  request that changes code generation (the borrow checker's fixes, the Rust
  emitter, or the runtime support code), CI builds the GoPatina binary, the
  hand-written Rust and the plain Go program **in the same job**, runs each
  many times, and reports the **median** of each and the ratios between them.
  Shared runners are too noisy for absolute numbers, so none are reported;
  running all three side by side on one machine makes the ratios
  meaningful.
- **Official numbers, on the maintainer's own test server, outside GitHub.**
  Release numbers, and any figure published as GoPatina's performance, come
  only from a dedicated test server run by the maintainer. It benchmarks only
  code that is already merged into `main` with the maintainer's approval, and
  is **never triggered by a pull request**. It runs only when the server is
  quiet: before starting, the runner checks the machine's load and that no
  other CI job is running, and waits until both are clear. Results are
  committed to the repository with the machine description, the Go and Rust
  versions, the GoPatina commit and the date.

### Publishing official results

- **Every official run is the full suite**: every benchmark, never a subset.
- **Each run is published** as a results file,
  `bench/results/<date>-<gopatina version>.json`, plus a human-readable
  summary table, proposed in a pull request that the maintainer approves like
  any other change.
- **Once merged**, the numbers appear in [`BENCHMARKS.md`](../BENCHMARKS.md),
  the published home of the results (the latest run in full, every earlier
  run below it), in the README's Benchmarks section (the latest headline
  ratios), and in the GitHub release notes for that version. Each shows the
  machine, the Go and Rust versions, the commit and the date, and links to the
  raw results file.
- **Target.** Identical speed to hand-written Rust on each benchmark, tracked over
  time. "Identical" means equivalent within ±0.5% at 5σ, the speed bar
  [above](#speed-equivalent-to-hand-written-rust-within-05-at-5σ)
  (`bench/run.sh --equiv`, [bench/README.md](../bench/README.md)). This is a goal that guides the work, **not a claim**. A pull request
  that makes a ratio worse beyond run-to-run noise must explain why in its
  description.

### Status

**The first test-server results (2026-11-22) are in
[`BENCHMARKS.md`](../BENCHMARKS.md):** the speed bar is met on user
instructions at 5σ and 6σ; on run time it is pending a quiet run. The harness,
[`bench/run.sh`](../bench/run.sh), and three cases (`fib`, `sieve` and the
read-only `s[i:]` case `suffix-sum`) exist, and the
[`bench` workflow](../.github/workflows/bench.yml) (the per-pull-request
ratio run) runs them on pull requests that change code generation, reporting
ratios only. A local verification run on the maintainer's workstation has
been published in [`BENCHMARKS.md`](../BENCHMARKS.md) with its raw results
and environment, but it is **not** an official run: the dedicated,
quiet test server does not exist yet. No figure is published without the
raw results and the versions that produced it.
