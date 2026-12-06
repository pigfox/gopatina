// Command gopatina-difftest measures how often GoPatina miscompiles: it
// builds random programs from internal/progen with the Go toolchain and with
// gopatina build -patina, runs both, and counts each program whose output
// differs, or that patina mode fails to build, as a defect. Each batch also
// ends with a panic case (internal/progen), which must match Go's output,
// the first line of Go's standard error and Go's exit status.
//
// The Go oracle is Go's reference build: go build -gcflags=all=-N -l, with
// optimization and inlining off, so it follows the language specification
// as directly as the gc compiler can. The batch is also built with plain
// go build; a program whose output differs between the two Go builds is a
// Go compiler disagreement, recorded (and kept with all three outputs) but
// not counted as a GoPatina defect. Optimized gc builds have been found to
// disagree with the reference build and with the specification
// (docs/QUALITY.md).
//
// usage: gopatina-difftest [-seed S] [-start K] [-programs N] [-per P]
//
//	[-jobs J] [-gopatina PATH] [-go PATH] [-work DIR] [-failures DIR]
//	[-timeout D] [-write DIR]
//
// Programs are numbered start, start+1, ...; program k depends only on the
// seed and k, so a run can be split across machines by -start and resumed.
// They are built P to a batch (one Go package, one crate), J batches at a
// time. Failing batches are kept under -failures with both outputs. The
// report on standard output is JSON: programs, panic cases, tests (the two
// together), defects, defects per million tests, and, with no defects, the
// upper bounds on the defect rate at 95% and at 6σ confidence,
// -ln(alpha) / tests. Defect-free tests bound it at 3.4 per million from
// 881,098 tests at 95% and from 6,099,050 at 6σ (docs/QUALITY.md).
// A run removes everything it makes when it ends, also on SIGINT or
// SIGTERM: each batch once compared, with its crate cache and cargo
// targets, and its own Go build cache (GOCACHE), so the shared one stays
// small. Its disk use is bounded while it runs (disk.go): -gocache-max
// caps the Go build cache, and below -min-free percent free on its disk
// the run stops, saying where to resume.
// With -write DIR it only writes each batch's source to a directory of
// its own under DIR (b<first>: go.mod, lib/lib.go, main.go), names it on
// standard output, and builds nothing, for tools that build the same
// programs another way (scripts/gates.sh emits them for darwin/arm64).
// The exit status is 0 with no defects, 3 with defects, 1 on an error (such
// as a program the Go toolchain itself does not build or run cleanly, which
// is a generator bug) and 2 on bad usage. See docs/QUALITY.md.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/pigfox/gopatina/internal/fma"
	"github.com/pigfox/gopatina/internal/progen"
)

var (
	exit = os.Exit
	now  = time.Now
	// notify delivers the signals that end a run early (SIGINT, SIGTERM),
	// after which it removes what it made and exits; tests replace it.
	notify = func(c chan<- os.Signal) { signal.Notify(c, os.Interrupt, syscall.SIGTERM) }
)

func main() {
	exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type config struct {
	seed                          uint64
	start, programs, per, jobs    int
	gopatina, goCmd, work, failed string
	write                         string // -write: write the batches' sources here, and stop
	gocache                       string // the run's own GOCACHE
	timeout                       time.Duration
	buildTimeout                  time.Duration // build time allowed per program of a batch
	cargo                         string        // the cargo command, for the checks below
	lint, libraries               int           // run clippy, and a library check, every N batches (0: never)
	goroutines                    int           // run the goroutine check every N batches (0: never)
	gocacheMax                    int64         // MiB the run's Go build cache may take (disk.go)
	minFree                       float64       // percent of the disk that must stay free
	cmds                          *commands     // the builds and programs running
	fuses                         bool          // gc fuses float multiply-adds for the target
}

// outcome is one batch's result.
type outcome struct {
	first, n     int
	mismatched   []int // programs whose output differs
	buildFailed  bool  // patina mode did not build the batch
	buildTimeout bool  // ... because its build ran past -build-timeout
	panicBad     bool  // the panic case (program first+n) differs
	goDisagree   []int // programs whose two Go builds disagree
	// The batch's crate linted, and failing clippy; a library check run,
	// and failing (extra.go).
	lintChecked, lintFailed, libChecked, libFailed bool
	// The batch run with its main in a goroutine, and differing (extra.go).
	goChecked, goFailed bool
}

type report struct {
	Seed              uint64   `json:"seed"`
	Start             int      `json:"start"`
	Programs          int      `json:"programs"`
	PanicCases        int      `json:"panic_cases"`
	Tests             int      `json:"tests"`
	PerBatch          int      `json:"per_batch"`
	Defects           int      `json:"defects"`
	Mismatched        int      `json:"mismatched"`
	PanicMismatched   int      `json:"panic_mismatched"`
	BuildFailed       int      `json:"build_failed"`
	DefectsPerMillion float64  `json:"defects_per_million"`
	Upper95           *float64 `json:"upper_bound_95_per_million,omitempty"`
	Upper6Sigma       *float64 `json:"upper_bound_6sigma_per_million,omitempty"`
	FailedPrograms    []int    `json:"failed_programs,omitempty"`
	// GoDisagreements counts programs whose optimized Go build prints
	// something other than Go's reference build; not GoPatina defects.
	GoDisagreements        int   `json:"go_disagreements"`
	GoDisagreementPrograms []int `json:"go_disagreement_programs,omitempty"`
	// Batches whose crate was linted, and those that failed clippy (each
	// a defect); library checks (each a test), and those that failed (each
	// a defect).
	LintChecks    int `json:"lint_checks"`
	LintFailed    int `json:"lint_failed"`
	LibraryChecks int `json:"library_checks"`
	LibraryFailed int `json:"library_failed"`
	// Batches run with their main in a goroutine, and those that patina
	// mode built and ran otherwise than Go (each a defect).
	GoroutineChecks int     `json:"goroutine_checks"`
	GoroutineFailed int     `json:"goroutine_failed"`
	Seconds         float64 `json:"seconds"`
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("gopatina-difftest", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var c config
	fs.Uint64Var(&c.seed, "seed", 1, "generator seed")
	fs.IntVar(&c.start, "start", 0, "number of the first program")
	fs.IntVar(&c.programs, "programs", 1000, "programs to test")
	fs.IntVar(&c.per, "per", 500, "programs per batch")
	fs.IntVar(&c.jobs, "jobs", 1, "batches built at a time")
	fs.StringVar(&c.gopatina, "gopatina", "gopatina", "the gopatina command")
	fs.StringVar(&c.goCmd, "go", "go", "the go command")
	fs.StringVar(&c.work, "work", "", "working directory (default: a temporary one, removed after)")
	fs.StringVar(&c.failed, "failures", "difftest-failures", "where failing batches are kept")
	fs.DurationVar(&c.timeout, "timeout", time.Minute, "limit for running one batch binary")
	fs.DurationVar(&c.buildTimeout, "build-timeout", 10*time.Second, "build time allowed per program: one build of a batch (gopatina, go or cargo) past this times the batch's programs fails the batch")
	fs.StringVar(&c.cargo, "cargo", "cargo", "the cargo command")
	fs.IntVar(&c.lint, "lint", 10, "run cargo clippy -D warnings on every Nth batch's crate (0: never)")
	fs.IntVar(&c.libraries, "libraries", 1, "run a library check (RFC 0014) every Nth batch (0: never)")
	fs.IntVar(&c.goroutines, "goroutines", 10, "run every Nth batch's main in a goroutine too (RFC 0002; 0: never)")
	fs.Int64Var(&c.gocacheMax, "gocache-max", 2048, "MiB the run's Go build cache may take before it is cleared")
	fs.Float64Var(&c.minFree, "min-free", 15, "percent of the working directory's disk that must stay free: below it the run stops")
	fs.StringVar(&c.write, "write", "", "write each batch's source to a directory of its own under this one (b<first>), and build nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if fs.NArg() != 0 || c.programs < 1 || c.per < 1 || c.jobs < 1 || c.start < 0 || c.gocacheMax < 1 {
		fmt.Fprintln(stderr, "usage: gopatina-difftest [flags]; -programs, -per, -jobs and -gocache-max must be positive")
		return 2
	}
	if c.write != "" {
		return writeAll(c, stdout, stderr)
	}
	// Builds run in each batch's directory, so a relative path to a tool
	// would not be found there; a bare name is looked up in PATH.
	for _, tool := range []*string{&c.gopatina, &c.goCmd, &c.cargo} {
		if strings.ContainsRune(*tool, filepath.Separator) {
			abs, _ := filepath.Abs(*tool)
			*tool = abs
		}
	}
	c.cmds = newCommands()
	c.fuses = targetFuses(c.goCmd)
	begin := now()
	// Everything a run makes goes under its working directory and is
	// removed when it ends, also by a signal: the batches (each removed once
	// compared, with its crate cache and cargo targets; failures are kept
	// under -failures), and a Go build cache of its own, so the oracle's
	// builds of every generated program do not fill the shared one
	// (~/.cache/go-build). A -work directory is the caller's: only what the
	// run made in it is removed. A temporary one holds the run's process
	// id, so a later run can remove it if this one is killed outright.
	for _, d := range sweep(os.TempDir()) {
		fmt.Fprintf(stderr, "gopatina-difftest: removed %s, left by a run that was killed\n", d)
	}
	var made []string
	if c.work == "" {
		dir, err := os.MkdirTemp("", "gopatina-difftest-")
		if err != nil {
			fmt.Fprintln(stderr, "gopatina-difftest:", err)
			return 1
		}
		os.WriteFile(filepath.Join(dir, pidFile), []byte(strconv.Itoa(os.Getpid())), 0o644)
		c.work, made = dir, []string{dir}
	} else {
		made = []string{filepath.Join(c.work, "gocache")}
	}
	c.gocache = filepath.Join(c.work, "gocache")
	if c.lint > 0 {
		// Every Nth batch runs clippy with the crates' pinned toolchain;
		// without it each of those batches fails, so say so now.
		if err := clippyInstalled(c); err != nil {
			fmt.Fprintln(stderr, "gopatina-difftest:", err)
			for _, d := range made {
				os.RemoveAll(d)
			}
			return 1
		}
	}
	var mu sync.Mutex // guards stderr
	g := &guard{work: c.work, gocache: c.gocache, max: c.gocacheMax << 20, minFree: c.minFree, logf: func(format string, args ...any) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprintf(stderr, format, args...)
	}}
	var cleanOnce sync.Once
	clean := func() {
		cleanOnce.Do(func() {
			// First stop every build and program, with what each started,
			// then keep any batch from starting: nothing may write here
			// once it is removed. The run is over, so the lock stays held.
			c.cmds.halt()
			g.mu.Lock()
			for _, d := range made {
				os.RemoveAll(d)
			}
		})
	}
	defer clean()
	sigs := make(chan os.Signal, 1)
	notify(sigs)
	done := make(chan struct{})
	defer close(done)
	go onSignal(sigs, done, clean, stderr)
	type job struct{ first, n int }
	var batches []job
	for first := c.start; first < c.start+c.programs; first += c.per {
		batches = append(batches, job{first, min(c.per, c.start+c.programs-first)})
	}
	results := make([]outcome, len(batches))
	errs := make([]error, len(batches))
	next := make(chan int)
	var wg sync.WaitGroup
	for range c.jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range next {
				if errs[i] = g.before(batches[i].first); errs[i] != nil {
					if errs[i] != errSkipped { // the run is stopping
						logError(&mu, stderr, batches[i].first, batches[i].n, errs[i])
					}
					continue
				}
				g.mu.RLock()
				results[i], errs[i] = batch(c, batches[i].first, batches[i].n)
				g.mu.RUnlock()
				g.after()
				if errs[i] != nil {
					logError(&mu, stderr, batches[i].first, batches[i].n, errs[i])
				}
				if errs[i] == nil {
					mu.Lock()
					fmt.Fprintf(stderr, "batch %d-%d: %d mismatched, build failed %t, %d Go disagreements\n",
						batches[i].first, batches[i].first+batches[i].n-1, len(results[i].mismatched), results[i].buildFailed, len(results[i].goDisagree))
					if results[i].buildTimeout {
						fmt.Fprintf(stderr, "batch %d-%d: %s build timed out after %v (%v per program; programs %d-%d, kept in %s)\n",
							batches[i].first, batches[i].first+batches[i].n-1, c.gopatina, c.buildLimit(), c.buildTimeout,
							batches[i].first, batches[i].first+batches[i].n-1, c.failed)
					}
					mu.Unlock()
				}
			}
		}()
	}
	for i := range batches {
		next <- i
	}
	close(next)
	wg.Wait()
	errs = slices.DeleteFunc(errs, func(err error) bool { return err == errSkipped })
	if err := errors.Join(errs...); err != nil {
		fmt.Fprintln(stderr, "gopatina-difftest:", err)
		return 1
	}
	r := summarize(c, results)
	r.Seconds = now().Sub(begin).Seconds()
	out, _ := json.MarshalIndent(r, "", "  ")
	fmt.Fprintf(stdout, "%s\n", out)
	if r.Defects > 0 {
		return 3
	}
	return 0
}

// logError logs, when it happens, that batch first..first+n-1 ended with
// err: every batch has a line in the log, so a gap in the numbers is a
// batch that never ran.
func logError(mu *sync.Mutex, stderr io.Writer, first, n int, err error) {
	reason, _, _ := strings.Cut(err.Error(), "\n")
	mu.Lock()
	defer mu.Unlock()
	fmt.Fprintf(stderr, "batch %d-%d: ERROR %s\n", first, first+n-1, reason)
}

// onSignal waits for a signal or the end of the run; on a signal it
// removes what the run made and exits with status 1.
func onSignal(sigs <-chan os.Signal, done <-chan struct{}, clean func(), stderr io.Writer) {
	select {
	case s := <-sigs:
		fmt.Fprintln(stderr, "gopatina-difftest: stopped by", s)
		clean()
		exit(1)
	case <-done:
	}
}

func summarize(c config, results []outcome) report {
	r := report{Seed: c.seed, Start: c.start, Programs: c.programs, PerBatch: c.per}
	for _, o := range results {
		r.PanicCases++
		if o.lintChecked {
			r.LintChecks++
		}
		if o.lintFailed {
			r.LintFailed++
		}
		if o.libChecked {
			r.LibraryChecks++
		}
		if o.libFailed {
			r.LibraryFailed++
		}
		if o.goChecked {
			r.GoroutineChecks++
		}
		if o.goFailed {
			r.GoroutineFailed++
		}
		if o.buildFailed {
			r.BuildFailed += o.n + 1
			for k := o.first; k <= o.first+o.n; k++ {
				r.FailedPrograms = append(r.FailedPrograms, k)
			}
			continue
		}
		r.Mismatched += len(o.mismatched)
		r.FailedPrograms = append(r.FailedPrograms, o.mismatched...)
		r.GoDisagreements += len(o.goDisagree)
		r.GoDisagreementPrograms = append(r.GoDisagreementPrograms, o.goDisagree...)
		if o.panicBad {
			r.PanicMismatched++
			r.FailedPrograms = append(r.FailedPrograms, o.first+o.n)
		}
	}
	r.Tests = r.Programs + r.PanicCases + r.LibraryChecks
	r.Defects = r.Mismatched + r.PanicMismatched + r.BuildFailed + r.LintFailed + r.LibraryFailed + r.GoroutineFailed
	if len(r.FailedPrograms) > 100 {
		r.FailedPrograms = r.FailedPrograms[:100]
	}
	if len(r.GoDisagreementPrograms) > 100 {
		r.GoDisagreementPrograms = r.GoDisagreementPrograms[:100]
	}
	r.DefectsPerMillion = float64(r.Defects) / float64(r.Tests) * 1e6
	if r.Defects == 0 {
		u := -math.Log(0.05) / float64(r.Tests) * 1e6
		r.Upper95 = &u
		// alpha = P(Z > 6), the one-sided normal tail at 6σ.
		u6 := -math.Log(0.5*math.Erfc(6/math.Sqrt2)) / float64(r.Tests) * 1e6
		r.Upper6Sigma = &u6
	}
	return r
}

// batch generates, builds, runs and compares one batch. An error means the
// Go side failed, which no generated program may do.
func batch(c config, first, n int) (outcome, error) {
	o := outcome{first: first, n: n}
	dir := filepath.Join(c.work, fmt.Sprintf("b%d", first))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return o, err
	}
	defer os.RemoveAll(dir)
	src, err := writeBatch(c, dir, first, n)
	if err != nil {
		return o, err
	}
	goBin, refBin, pBin := filepath.Join(dir, "go.bin"), filepath.Join(dir, "goref.bin"), filepath.Join(dir, "patina.bin")
	goEnv := []string{"GOCACHE=" + c.gocache}
	// The reference is gc with optimization and inlining off; the other
	// build is the default one. Where gc fuses float multiply-adds, the
	// default build is GoPatina's reference (internal/fma), so the two
	// swap.
	refFlags, goFlags := []string{"build", "-gcflags=all=-N -l", "-o", refBin, "."}, []string{"build", "-o", goBin, "."}
	if c.fuses {
		refFlags, goFlags = []string{"build", "-o", refBin, "."}, []string{"build", "-gcflags=all=-N -l", "-o", goBin, "."}
	}
	if out, err := c.build(c.buildLimit(), dir, goEnv, c.goCmd, refFlags...); err != nil {
		return o, fmt.Errorf("batch %d: go build (reference): %v\n%s", first, err, out)
	}
	if out, err := c.build(c.buildLimit(), dir, goEnv, c.goCmd, goFlags...); err != nil {
		return o, fmt.Errorf("batch %d: go build: %v\n%s", first, err, out)
	}
	cache := "GOPATINA_CACHE=" + filepath.Join(dir, "cache") // removed with the batch
	pOut, err := c.build(c.buildLimit(), dir, append(goEnv, cache), c.gopatina, "build", "-patina", "-o", pBin, ".")
	if err == errBuildTimeout {
		o.buildTimeout = true
		pOut = append(pOut, fmt.Sprintf("\ngopatina-difftest: the build ran past %v (-build-timeout %v per program) and was stopped\n", c.buildLimit(), c.buildTimeout)...)
	} else if _, ran := err.(*exec.ExitError); err != nil && !ran {
		return o, fmt.Errorf("batch %d: %s could not run: %v", first, c.gopatina, err)
	}
	if err != nil {
		o.buildFailed = true
		keep(c, first, n, src, map[string][]byte{"patina-build.txt": pOut})
		return checks(c, first, n, src, dir, o)
	}
	refStdout, refStderr, refCode := c.execute(refBin, c.timeout)
	// Only the panic case may fail, and only with a Go panic (status 2).
	if !(refCode == 0 && len(refStderr) == 0 || refCode == 2 && bytes.HasPrefix(refStderr, []byte("panic: "))) {
		return o, fmt.Errorf("batch %d: the Go binary exited %d: %s", first, refCode, refStderr)
	}
	goStdout, goStderr, goCode := c.execute(goBin, c.timeout)
	pStdout, pStderr, pCode := c.execute(pBin, c.timeout)
	ref, g := segments(refStdout), segments(pStdout)
	o.mismatched = compare(ref, g, first, n)
	last := first + n
	o.panicBad = len(compare(ref, g, last, 1)) > 0 || pCode != refCode ||
		firstLine(pStderr) != firstLine(refStderr)
	opt := segments(goStdout)
	o.goDisagree = compare(ref, opt, first, n+1)
	if len(o.goDisagree) == 0 && (goCode != refCode || firstLine(goStderr) != firstLine(refStderr)) {
		o.goDisagree = []int{last}
	}
	if due(c, c.goroutines, first) {
		failed, files := goroutineCheck(c, dir, src, refStdout, refStderr, refCode)
		o.goChecked, o.goFailed = true, failed
		if failed {
			keep(c, first, n, src, files)
		}
	}
	if len(o.mismatched) > 0 || o.panicBad || len(o.goDisagree) > 0 {
		keep(c, first, n, src, map[string][]byte{
			"goref.out": refStdout, "goref.err": refStderr, "go.out": goStdout, "go.err": goStderr,
			"patina.out": pStdout, "patina.err": pStderr,
			"exit": []byte(fmt.Sprintf("goref %d go %d patina %d\n", refCode, goCode, pCode)),
		})
	}
	return checks(c, first, n, src, dir, o)
}

// checks runs the batch's lint and library checks when they are due
// (extra.go).
func checks(c config, first, n int, src, dir string, o outcome) (outcome, error) {
	if due(c, c.lint, first) && !o.buildFailed {
		failed, out, err := lintBatch(c, dir)
		if err != nil {
			return o, fmt.Errorf("batch %d: lint: %v", first, err)
		}
		o.lintChecked, o.lintFailed = true, failed
		if failed {
			keep(c, first, n, src, map[string][]byte{"clippy.txt": out})
		}
	}
	if due(c, c.libraries, first) {
		failed, files, err := libraryCheck(c, first)
		if err != nil {
			return o, err
		}
		o.libChecked, o.libFailed = true, failed
		if failed {
			keepLibrary(c, first, files)
		}
	}
	return o, nil
}

// buildLimit is the time one build of a batch may take: -build-timeout
// for each of its programs and its panic case. A batch's crate grows with
// its programs (200 programs are some 500,000 lines of Rust).
func (c config) buildLimit() time.Duration {
	return c.buildTimeout * time.Duration(c.per+1)
}

// errBuildTimeout is build's error for a build stopped at its limit.
var errBuildTimeout = errors.New("build timed out")

// build runs a build command in dir, stopped after limit, and returns its
// combined output; errBuildTimeout if it ran past the limit.
func (c config) build(limit time.Duration, dir string, env []string, name string, args ...string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(c.cmds.ctx, limit)
	defer cancel()
	cmd := command(ctx, name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	if !c.cmds.start() {
		return nil, errStopped
	}
	defer c.cmds.end()
	out, err := cmd.CombinedOutput()
	if ctx.Err() == context.DeadlineExceeded {
		return out, errBuildTimeout
	}
	return out, err
}

// execute runs bin with a time limit and returns its output and exit
// status (-1 if it could not run or was killed).
func (c config) execute(bin string, limit time.Duration) (stdout, stderr []byte, code int) {
	ctx, cancel := context.WithTimeout(c.cmds.ctx, limit)
	defer cancel()
	cmd := command(ctx, bin)
	var o, e bytes.Buffer
	cmd.Stdout, cmd.Stderr = &o, &e
	if !c.cmds.start() {
		return nil, nil, -1
	}
	defer c.cmds.end()
	cmd.Run()
	code = -1
	if cmd.ProcessState != nil {
		code = cmd.ProcessState.ExitCode()
	}
	return o.Bytes(), e.Bytes(), code
}

// compare returns the programs among first..first+n-1 whose output
// segments differ between want and got, or are missing from either.
func compare(want, got map[int]string, first, n int) []int {
	var bad []int
	for k := first; k < first+n; k++ {
		ws, wok := want[k]
		gs, gok := got[k]
		if !wok || !gok || ws != gs {
			bad = append(bad, k)
		}
	}
	return bad
}

// segments splits output into each program's output, keyed by the number
// on the marker line before it. Each segment keeps its text exactly,
// newlines included.
func segments(out []byte) map[int]string {
	seg := map[int]string{}
	cur := -1
	for line := range strings.SplitAfterSeq(string(out), "\n") {
		if rest, ok := strings.CutPrefix(line, progen.Marker); ok {
			if k, err := strconv.Atoi(strings.TrimSuffix(rest, "\n")); err == nil {
				cur = k
				seg[k] = ""
				continue
			}
		}
		if cur >= 0 {
			seg[cur] += line
		}
	}
	return seg
}

// writeBatch writes batch first..first+n-1 to dir, a module of its own:
// go.mod, lib/lib.go and main.go. It returns main.go's source.
func writeBatch(c config, dir string, first, n int) (string, error) {
	src := progen.Batch(c.seed, first, n)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module "+progen.Module+"\n\ngo 1.25\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dir, "lib", "lib.go"), []byte(progen.Lib(c.seed, first, n)), 0o644)
	return src, os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644)
}

// writeAll is -write: each batch's source in a directory of its own under
// c.write, named on standard output, one a line, and nothing built. Other
// tools then build the same programs, such as the gate that emits them for
// another target (scripts/gates.sh).
func writeAll(c config, stdout, stderr io.Writer) int {
	for first := c.start; first < c.start+c.programs; first += c.per {
		dir := filepath.Join(c.write, fmt.Sprintf("b%d", first))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(stderr, "gopatina-difftest:", err)
			return 1
		}
		if _, err := writeBatch(c, dir, first, min(c.per, c.start+c.programs-first)); err != nil {
			fmt.Fprintln(stderr, "gopatina-difftest:", err)
			return 1
		}
		fmt.Fprintln(stdout, dir)
	}
	return 0
}

// firstLine is the first line of standard error, the part of a panic that
// GoPatina reproduces (Go's stack trace after it is not).
func firstLine(b []byte) string {
	line, _, _ := strings.Cut(string(b), "\n")
	return line
}

// keep saves a failing batch's source and outputs under the failures
// directory; nothing once the run is stopped, when a build failed
// because it was stopped.
func keep(c config, first, n int, src string, files map[string][]byte) {
	if c.cmds.halted() {
		return
	}
	dir := filepath.Join(c.failed, fmt.Sprintf("seed%d-b%d", c.seed, first))
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644)
	os.MkdirAll(filepath.Join(dir, "lib"), 0o755)
	os.WriteFile(filepath.Join(dir, "lib", "lib.go"), []byte(progen.Lib(c.seed, first, n)), 0o644)
	for name, data := range files {
		os.WriteFile(filepath.Join(dir, name), data, 0o644)
	}
}

// targetFuses reports whether gc fuses float multiply-adds for the target
// goCmd builds for (go env GOARCH GOAMD64); false when it cannot tell, and
// the run compares with gc's -N -l build, as before.
func targetFuses(goCmd string) bool {
	out, err := exec.Command(goCmd, "env", "GOARCH", "GOAMD64").Output()
	lines := strings.Split(string(out), "\n") // GOAMD64 is an empty line off amd64
	if err != nil || len(lines) < 2 {
		return false
	}
	return fma.Target{GOARCH: strings.TrimSpace(lines[0]), GOAMD64: strings.TrimSpace(lines[1])}.Fuses()
}
