# Parity history

One row per pull request that changes what `gopatina-parity` measures, so
the trend shows (docs/QUALITY.md). Rates are of the programs tested;
skipped programs are never counted as passing. Crashed is gopatina
failing with no diagnostic, a defect of its own.

| Date | Change | Tested | Skipped | Accepted | Compiled | Matched | Crashed |
| --- | --- | --- | --- | --- | --- | --- | --- |
| 2026-11-25 | #176, the baseline | 139 | 51 | 33 (23.7%) | 32 (23.0%) | 30 (21.6%) | 2 |
| 2026-11-25 | #177, bare returns of borrows | 139 | 51 | 33 (23.7%) | 32 (23.0%) | 30 (21.6%) | 0 |
| 2026-11-25 | #178, untyped constants beyond their default type (gotour/concurrency/channels added to skip.txt: refused before, its output varies) | 138 | 52 | 33 (23.9%) | 33 (23.9%) | 31 (22.5%) | 0 |
| 2026-11-25 | %v of an interface checks the pointers it can hold (2 wrong outputs now refused: accepted and compiled fall, matched does not) | 138 | 52 | 31 (22.5%) | 31 (22.5%) | 31 (22.5%) | 0 |
| 2026-11-26 | a borrow lent back through a local or a named result (no corpus program changes: the refusal was met inside std code with other blockers) | 138 | 52 | 31 (22.5%) | 31 (22.5%) | 31 (22.5%) | 0 |
| 2026-11-26 | math provided, the functions exact by IEEE 754 (Sqrt, Abs, Floor, Ceil, Trunc and the bit functions): 8 programs blocked only by math now match | 138 | 52 | 39 (28.3%) | 39 (28.3%) | 39 (28.3%) | 0 |
| 2026-11-26 | private_interfaces allowed where Dyn holds main's unexported structs (clippy clean 36 to 37 of 39; nothing else changes) | 138 | 52 | 39 (28.3%) | 39 (28.3%) | 39 (28.3%) | 0 |
| 2026-11-26 | the verb %g of a float (gotour/basics/imports now matches; if-and-else also needs math.Pow) | 138 | 52 | 40 (29.0%) | 40 (29.0%) | 40 (29.0%) | 0 |
| 2026-11-26 | float multiply-adds fused exactly where gc fuses them on arm64 and GOAMD64=v3 (no corpus change on amd64 v1, where gc never fuses) | 138 | 52 | 40 (29.0%) | 40 (29.0%) | 40 (29.0%) | 0 |
| 2026-11-26 | a standard-library refusal clusters by the program's own call (calls filepath.Join, ...), not the internal package below it; counts unchanged | 138 | 52 | 40 (29.0%) | 40 (29.0%) | 40 (29.0%) | 0 |
| 2026-11-26 | defer of a print (gotour defer and defer-multi, gobyexample/exit now match); gobyexample/closing-channels skipped, its goroutines' prints interleave differently between Go runs | 137 | 53 | 43 (31.4%) | 43 (31.4%) | 43 (31.4%) | 0 |
| 2026-11-26 | a fused multiply-add through a local, and float32, on arm64 and GOAMD64=v3 (no corpus change at amd64 v1) | 137 | 53 | 43 (31.4%) | 43 (31.4%) | 43 (31.4%) | 0 |
| 2026-11-27 | NaN payloads match gc where math.Float64bits reads them (no corpus program reads NaN bits) | 137 | 53 | 43 (31.4%) | 43 (31.4%) | 43 (31.4%) | 0 |
| 2026-11-27 | math.Exp, bit for bit on every chip (no corpus program calls it) | 137 | 53 | 43 (31.4%) | 43 (31.4%) | 43 (31.4%) | 0 |
| 2026-11-27 | math.Log, bit for bit on every chip (no corpus program calls it) | 137 | 53 | 43 (31.4%) | 43 (31.4%) | 43 (31.4%) | 0 |
| 2026-11-27 | math.Sin and math.Cos (#202) and math.Pow (#206), measured here: 3 more programs match, among them gotour/flowcontrol/if-and-else and if-with-a-short-statement (math.Pow) | 137 | 53 | 46 (33.6%) | 46 (33.6%) | 46 (33.6%) | 0 |
| 2026-11-27 | printing structs with %v (Println, Print, Sprint): gotour/moretypes/structs and struct-pointers now match | 137 | 53 | 48 (35.0%) | 48 (35.0%) | 48 (35.0%) | 0 |
| 2026-11-27 | the verb %q of a string, as strconv.Quote: gotour/basics/zero and methods/type-switches now match | 137 | 53 | 50 (36.5%) | 50 (36.5%) | 50 (36.5%) | 0 |
| 2026-11-27 | panic(err) and Stringers: no program matches yet. In 8 of the 9 that panic with an error, the error comes from os or strconv (*fs.PathError, *strconv.NumError), whose Error method is not yet known not to panic, and they also call file APIs; gobyexample/enums needs maps | 137 | 53 | 50 (36.5%) | 50 (36.5%) | 50 (36.5%) | 0 |
| 2026-11-28 | closures, step 1 of RFC 0018 (called where they are made): no program matches yet; the corpus's closures escape, recurse or take strings, steps 2 to 4, and their refusals now say which | 137 | 53 | 50 (36.5%) | 50 (36.5%) | 50 (36.5%) | 0 |
| 2026-11-28 | function-typed parameters, step 2 of RFC 0018: no program matches yet; what is left of the corpus's closures is function-typed results and variables (step 3) and closures over strings | 137 | 53 | 50 (36.5%) | 50 (36.5%) | 50 (36.5%) | 0 |
| 2026-11-28 | returned closures and function values, step 3 of RFC 0018: gobyexample/closures, gotour/moretypes/function-closures and gotour/solutions/fib now match | 137 | 53 | 53 (38.7%) | 53 (38.7%) | 53 (38.7%) | 0 |
| 2026-11-28 | recursive closures as nested fns, step 4 of RFC 0018: gobyexample/recursion now matches | 137 | 53 | 54 (39.4%) | 54 (39.4%) | 54 (39.4%) | 0 |
| 2026-11-28 | deferred closures, step 5 of RFC 0018: no program matches yet; the corpus programs that defer a closure also need sync (mutexes, mutex-counter) | 137 | 53 | 54 (39.4%) | 54 (39.4%) | 54 (39.4%) | 0 |
| 2026-11-28 | local maps, step 1 of RFC 0019: gotour/moretypes/mutating-maps now matches | 137 | 53 | 55 (40.1%) | 55 (40.1%) | 55 (40.1%) | 0 |
| 2026-11-28 | package-level maps and struct values, step 2 of RFC 0019: gotour/moretypes/map-literals and map-literals-continued now match | 137 | 53 | 57 (41.6%) | 57 (41.6%) | 57 (41.6%) | 0 |
| 2026-11-28 | range over a map, step 3 of RFC 0019: no program matches yet; the corpus programs that range over a map print in its order (skipped) or need more (gobyexample/maps: clear and maps.Equal) | 137 | 53 | 57 (41.6%) | 57 (41.6%) | 57 (41.6%) | 0 |
| 2026-11-28 | math functions as function values: gotour/moretypes/function-values now matches | 137 | 53 | 58 (42.3%) | 58 (42.3%) | 58 (42.3%) | 0 |
| 2026-11-28 | recover, RFC 0020: gobyexample/recover now matches | 137 | 53 | 59 (43.1%) | 59 (43.1%) | 59 (43.1%) | 0 |
| 2026-11-28 | closures over strings: no program matches yet; the corpus programs that need them also need filepath, slices.SortFunc, templates or sync | 137 | 53 | 59 (43.1%) | 59 (43.1%) | 59 (43.1%) | 0 |
| 2026-11-28 | sorting integers and strings (slices.Sort, sort.Ints, sort.Strings and their checks): gobyexample/sorting now matches | 137 | 53 | 60 (43.8%) | 60 (43.8%) | 60 (43.8%) | 0 |
| 2026-11-28 | goroutines and channels, step 1a of RFC 0002: gobyexample channels, channel-buffering, channel-directions, channel-synchronization, range-over-channels, and Go Tour buffered-channels and range-and-close now match | 137 | 53 | 67 (48.9%) | 67 (48.9%) | 67 (48.9%) | 0 |
| 2026-11-28 | sync.WaitGroup, step 1b of RFC 0002: no program matches yet; the corpus programs that use one also need a Mutex or atomics (step 3) | 137 | 53 | 67 (48.9%) | 67 (48.9%) | 67 (48.9%) | 0 |
| 2026-11-28 | calls from closure bodies, step 6 of RFC 0018: no program matches yet; gobyexample/mutexes also needs a captured struct and a Mutex, sorting-by-functions slices.SortFunc and cmp.Compare | 137 | 53 | 67 (48.9%) | 67 (48.9%) | 67 (48.9%) | 0 |
| 2026-11-28 | select and timers, step 2 of RFC 0002: gobyexample select, timeouts, timers and non-blocking-channel-operations, and Go Tour select now match | 137 | 53 | 72 (52.6%) | 72 (52.6%) | 72 (52.6%) | 0 |
| 2026-11-28 | typed atomic values, step 3a of RFC 0002: gobyexample atomic-counters now matches | 137 | 53 | 73 (53.3%) | 73 (53.3%) | 73 (53.3%) | 0 |
| 2026-11-28 | maps in struct fields (RFC 0019 step 4) and go of a method: Go Tour mutex-counter now matches | 137 | 53 | 74 (54.0%) | 74 (54.0%) | 74 (54.0%) | 0 |
| 2026-11-28 | goroutines sharing a closure (RFC 0002 with RFC 0018): gobyexample mutexes now matches | 137 | 53 | 75 (54.7%) | 75 (54.7%) | 75 (54.7%) | 0 |
| 2026-11-28 | more of fmt (pointers to structs, %+v, %T, several results) and runtime.GOOS: seven Go Tour programs now match | 137 | 53 | 82 (59.9%) | 82 (59.9%) | 82 (59.9%) | 0 |
| 2026-11-28 | arrays as Rust arrays: gobyexample arrays and Go Tour array now match | 137 | 53 | 84 (61.3%) | 84 (61.3%) | 84 (61.3%) | 0 |
| 2026-11-28 | errors as values (non-zero values with an unread error) and map reads in print methods: gobyexample errors and enums now match | 137 | 53 | 86 (62.8%) | 86 (62.8%) | 86 (62.8%) | 0 |
| 2026-11-29 | capacity and nil slices (RFC 0021 step 1): Go Tour append, nil-slices, slice-bounds and slice-len-cap now match (corrected: gobyexample slices did not) | 137 | 53 | 90 (65.7%) | 90 (65.7%) | 90 (65.7%) | 0 |
| 2026-11-29 | views of a slice's array (RFC 0021 step 2): Go Tour making-slices now matches | 137 | 53 | 91 (66.4%) | 91 (66.4%) | 91 (66.4%) | 0 |
| 2026-11-29 | generic functions (RFC 0022 step 1): Go Tour generics/index and generics/list now match | 137 | 53 | 93 (67.9%) | 93 (67.9%) | 93 (67.9%) | 0 |
| 2026-11-29 | generic types and aliases (RFC 0022 step 2): gobyexample/generics now stops at RFC 0017 instead of generics | 137 | 53 | 93 (67.9%) | 93 (67.9%) | 93 (67.9%) | 0 |
| 2026-11-29 | three-index slices and views written through (RFC 0021 step 3a): no program newly matches | 137 | 53 | 93 (67.9%) | 93 (67.9%) | 93 (67.9%) | 0 |
| 2026-11-29 | views of arrays, copy and slices.Equal (RFC 0021 step 3b): gobyexample/slices and gotour/moretypes/slices now match | 137 | 53 | 95 (69.3%) | 95 (69.3%) | 95 (69.3%) | 0 |
| 2026-11-29 | the standard library's generic functions (RFC 0022 step 3): gobyexample/custom-errors now matches | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | a loop that runs once and a range that only prints (clippy): gobyexample/for and gotour/moretypes/range-continued now clippy clean | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | generic code nothing reaches and function-local aliases (RFC 0023 step 1): no program newly matches; the internal/strconv cluster now names the calls that block it | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | strings sliced and slice expressions passed to functions (RFC 0023 step 2a): no program newly matches | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | rt::GoStr for strings that may not be valid UTF-8 (RFC 0024 step 1): no program newly matches | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | operations on rt::GoStr (RFC 0024 step 2): no program newly matches | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
| 2026-11-30 | GoStr in struct fields and closure captures (RFC 0024 containers, run 1): no program newly matches; xml gains the GoStr-field interface refusal | 137 | 53 | 96 (70.1%) | 96 (70.1%) | 96 (70.1%) | 0 |
