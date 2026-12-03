# Yaegi v2.0.0 Go test-suite measurement (research 2026-11-30, web-fetch agent)

- Harness: compare/gotestdir/ (main.go, gate.sh, run.sh, results/govm.tsv). No interp/ in v2.
- Dirs (top-level *.go only, no recursion): ".", ken, chan, interface, internal/runtime/sys, syntax, fixedbugs, abi, typeparam, typeparam/mdempsky.
- Go: README says test/ of go1.27.3; gate.sh GOVER=go1.27.3; README tables measured on go1.26.9.
- Recipe = first non-build-constraint comment line. Build tags true: linux amd64 unix gc cgo goexperiment.swissmap goexperiment.aliastypeparams, go1.N for N<=26.
- run-like: run rundir runindir runoutput buildrun buildrundir; compile-like; errorcheck-like. asmcheck/skip never run.
- errorcheck with flags other than -e excluded; run tests ignore -gcflags for interpreters.
- Hard exclusions: needsTestdir = fixedbugs/bug369.go, fixedbugs/issue21317.go, linkobj.go.
- results/govm.tsv: frozen pass list (2343, all actions), regression gate only; new passes printed, not failing; a failing frozen pass is retried once alone.
- Pass rule (checkOutput): timeout -> TIMEOUT; nonzero exit -> FAIL_EXIT; stdout+stderr (\r\n normalised) != .out (missing .out = empty) -> FAIL_OUTPUT; else PASS.
- README counts linux/amd64: run 1040, rundir 115, runindir 10, runoutput 22, buildrun 1, buildrundir 4, errorcheckandrundir 1, compile 514, compiledir 124, build 30, builddir 2, errorcheck 522, errorcheckdir 21, errorcheckoutput 4.
- The blog's 1044/1066 (go1.27; gc 1055/1066, v1 641) is NOT reproducible from the tag: README run = 1040, gc 1040/1040 on go1.26.9; README latest 23 Oct: cmd/yaegi 1023/1040, -aot 1022/1040, v2 branch 1031/1040. The blog (24 Nov) is likely from a later measure. The 1066 is probably "run" on go1.27's test/ (more files).
- Sources: github.com/traefik/yaegi/tree/v2.0.0/compare/gotestdir (main.go, gate.sh), docs/DEVELOPMENT.md, the traefik.io blog.

## Local count (go1.27.1 test/, same dirs as Yaegi, first non-build-tag comment line, before tag filtering)
run 1071, errorcheck 672, compile 527, compiledir 125, rundir 115, build 33, errorcheckdir 26, runoutput 22, runindir 11, skip 9, errorcheckwithauto 5, errorcheckandrundir 5, errorcheckoutput 4, buildrundir 4, builddir 3, buildrun 2.
=> the blog's 1066 is likely "run" on go1.27.x after build-tag filtering. The toolchain module (golang.org/toolchain go1.27.4) has no test/; the source tarball go1.27.4.src.tar.gz does.
RFC number: 0025.
