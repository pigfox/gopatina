package subset

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/goescape"
	"github.com/pigfox/gopatina/internal/load"
)

// escapesAll replaces the escape query for a test: every append at the
// given lines of main.go grows on the heap.
func escapesAll(t *testing.T, report *goescape.Report, err error) {
	t.Helper()
	saved := findEscapes
	findEscapes = func(string, []string, string) (*goescape.Report, error) { return report, err }
	t.Cleanup(func() { findEscapes = saved })
}

// TestGoSlices checks which slices are GoSlices (RFC 0021, step 1): the
// seeds and the joins of calls, and nothing else.
func TestGoSlices(t *testing.T) {
	src := `package main

import "fmt"

func show(s []int) { fmt.Println(len(s), cap(s), s) }

func plain(s []int) int { return len(s) }

func main() {
	var a []int
	show(a)
	b := []int{1, 2}
	fmt.Println(b == nil)
	c := []int{1, 2, 3}
	c = c[1:]
	d := []int{4}
	fmt.Println(plain(d), d)
	for i := range d {
		d[i]++
	}
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for v := range GoSlices(pkg).Vars {
		q := pkg.Fset.Position(v.Pos())
		got = append(got, fmt.Sprintf("%s@%d:%d", v.Name(), q.Line, q.Column))
	}
	want := map[string]bool{"s@5:11": true, "a@10:6": true, "b@12:2": true, "c@14:2": true}
	if len(got) != len(want) {
		t.Fatalf("GoSlices = %v", got)
	}
	for _, g := range got {
		if !want[g] {
			t.Errorf("unexpected GoSlice %s", g)
		}
	}
	if NeedsEscapes(pkg) {
		t.Error("NeedsEscapes with no append")
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Errorf("Check: %v", ds)
	}
}

// TestGoSlicesSelective checks decision 1's condition: a program that
// never observes a slice's capacity or nil-ness has no GoSlice, so its
// Rust is what it was before RFC 0021 (TestGolden holds each golden
// crate byte for byte).
func TestGoSlicesSelective(t *testing.T) {
	for _, dir := range goldenDirs(t) {
		pkg, err := load.Dir(dir, dir)
		if err != nil {
			t.Fatal(err)
		}
		if n := len(GoSlices(pkg).Vars); n > 0 && !strings.HasSuffix(dir, "/goslices") {
			t.Errorf("%s: %d GoSlices", dir, n)
		}
	}
}

var updateEscapes = flag.Bool("update-gc-escapes", false, "rewrite testdata/golden/*/"+goescape.RecordName)

// TestGoSliceRecords checks that each golden program with an append into
// a GoSlice carries a record of the pinned gc's escape analysis, so that
// a Go release other than the pinned one translates it the same way, and
// with the pinned gc installed, that the record is its report.
func TestGoSliceRecords(t *testing.T) {
	out, _ := exec.Command(goCommand, "env", "GOVERSION").Output()
	pinned := strings.TrimSpace(string(out)) == goescape.Pinned
	for _, dir := range goldenDirs(t) {
		pkg, err := load.Dir(dir, dir)
		if err != nil {
			t.Fatal(err)
		}
		file := filepath.Join(dir, goescape.RecordName)
		have, haveErr := os.ReadFile(file)
		if !NeedsEscapes(pkg) {
			if haveErr == nil {
				t.Errorf("%s: a record, and no append that needs it", file)
			}
			continue
		}
		if !pinned {
			if haveErr != nil {
				t.Errorf("%s: no record (run go test with GOTOOLCHAIN=%s -update-gc-escapes)", dir, goescape.Pinned)
			}
			continue
		}
		r, err := goescape.Find(goCommand, os.Environ(), dir)
		if err != nil {
			t.Fatal(err)
		}
		sum, _ := goescape.Sources(dir)
		want := goescape.Format(sum, r)
		if *updateEscapes {
			if err := os.WriteFile(file, want, 0o644); err != nil {
				t.Fatal(err)
			}
		} else if string(have) != string(want) {
			t.Errorf("%s is not gc's report (run with -update-gc-escapes):\n%s", file, want)
		}
	}
}

func TestGoSlicesRejected(t *testing.T) {
	escapesAll(t, &goescape.Report{Appends: map[goescape.Pos]bool{}}, nil)
	const obs = "a slice whose capacity or nil-ness the program observes (RFC 0021, step 1), is not supported"
	tests := []struct{ name, body, want string }{
		{"elements", "var s [][]int; _ = cap(s)", "a slice of elements other than numbers, booleans and strings of s, " + obs},
		{"literal param", "f := func(s []int) int { return cap(s) }; _ = f", "a parameter of a function literal of s, " + obs},
		{"captured", "var s []int; f := func() { _ = cap(s) }; f()", "a use inside a function literal of s, " + obs},
		{"from a call", "s := r(); _ = cap(s)", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"var from a call", "var s = r(); _ = cap(s)", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"var from a pair", "var s, n = r2(); _ = cap(s); _ = n", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"define from a pair", "s, n := r2(); _ = cap(s); _ = n", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"range value", "for _, s := range [][]int{{1}} { _ = cap(s) }", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"parenthesized", "var s []int; _ = cap((s))", "a parenthesized use of s, " + obs},
		{"append spread", "var s []int; s = append(s, s...); _ = cap(s)", "an append of a slice's elements (s = append(s, t...)) of s, " + obs},
		{"append to another", "var s []int; t := append(s, 1); _ = cap(s); _ = t", "an append other than s = append(s, x, ...) of s, " + obs},
		{"append printed", "var s []int; fmt.Println(append(s, 1)); _ = cap(s)", "an append other than s = append(s, x, ...) of s, " + obs},
		{"go", "var s []int; go take(s); _ = cap(s)", "passing it in a go or defer statement of s, " + obs},
		{"defer", "var s []int; defer take(s); _ = cap(s)", "passing it in a go or defer statement of s, " + obs},
		{"variadic", "var s []int; many(s); _ = cap(s)", "passing it to a variadic parameter of s, " + obs},
		{"func value", "var s []int; f := func(x []int) {}; f(s); _ = cap(s)", "a use other than len, cap, indexing, range, printing, s = s[i:j], s = append(s, x, ...), comparing with nil or passing to a parameter of s, " + obs},
		{"other package", "var s []string; _ = cap(s); _ = strings.Join(s, \",\")", "a use other than len, cap"},
		{"fmt scan", "var s []int; _ = cap(s); fmt.Sscan(\"1\", s)", "a use other than len, cap"},
		{"range assigned", "var s []int; _ = cap(s); for _, s = range [][]int{{1}} {}", "a use other than len, cap"},
		{"returned", "var s []int; _ = cap(s); _ = func() []int { return nil }; ret(s)", ""},
		{"view", "s := []int{1}; t := s[1:]; _ = cap(s); _ = t", "a slice expression other than s = s[i:j] (a view of the array, step 2) of s, " + obs},
		{"view of another", "s := []int{1}; t := []int{2}; s = t[1:]; _ = cap(s); _ = cap(t)", "a slice expression other than s = s[i:j] (a view of the array, step 2) of t, " + obs},
		{"three-index", "s := []int{1}; s = s[0:1:1]; _ = cap(s)", "a three-index slice (step 3) of s, " + obs},
		{"append of another", "s := []int{1}; t := []int{2}; s = append(t, 1); _ = cap(s); _ = cap(t)", "an append other than s = append(s, x, ...) of t, " + obs},
		{"nil declared", "var s []int = nil; _ = cap(s)", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"assigned", "s := []int{1}; t := []int{2}; s = t; _ = cap(s); _ = cap(t)", "an assignment other than s = s[i:j] and s = append(s, x, ...) of s, " + obs},
		{"assigned from", "s := []int{1}; t := []int{2}; t = s; _ = cap(s); _ = cap(t)", "a use other than len, cap"},
		{"stack", "var s []int; s = append(s, 1); println(cap(s))", "an append to a slice whose capacity the program observes and that gc keeps on the stack, where the capacity follows gc's stack buffers (RFC 0021, decision 6), is not supported"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\nvar _ = strings.Join\nvar _ = fmt.Sprint\nfunc r() []int { return nil }\nfunc r2() ([]int, int) { return nil, 0 }\nfunc take(s []int) {}\nfunc many(s ...[]int) {}\nfunc ret(s []int) []int { _ = cap(s); return s }\nfunc main() {\n\t" + tt.body + "\n}\n"
			got := check(t, src)
			if tt.want == "" {
				tt.want = "a use other than len, cap, indexing, range, printing, s = s[i:j], s = append(s, x, ...), comparing with nil or passing to a parameter of s, " + obs
			}
			if !strings.Contains(got, tt.want) {
				t.Errorf("diagnostics do not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

func TestGoSlicesLibrary(t *testing.T) {
	got := check(t, "package lib\n\nfunc F(s []int) int { return cap(s) }\n\nfunc g(s []int) int { return cap(s) }\n\nfunc H() int {\n\tvar s []int\n\treturn cap(s)\n}\n")
	if want := "a parameter of an exported function of a library of s, a slice whose capacity"; !strings.Contains(got, want) || strings.Count(got, "a parameter of") != 1 {
		t.Errorf("diagnostics do not contain %q once:\n%s", want, got)
	}
}

// TestGoSlicesEscapes checks the appends into a GoSlice against gc's
// escape analysis: refused when it is unavailable, translated when gc
// grows the slice on the heap.
func TestGoSlicesEscapes(t *testing.T) {
	src := "package main\nimport \"fmt\"\nfunc main() {\n\tvar s []int\n\ts = append(s, 1)\n\tfmt.Println(cap(s), s)\n}\n"
	escapesAll(t, nil, errors.New("no go command"))
	if got := check(t, src); !strings.Contains(got, "an append to a slice whose capacity the program observes, while no go command (install Go "+goescape.Pinned) {
		t.Errorf("without gc:\n%s", got)
	}
	escapesAll(t, &goescape.Report{Appends: map[goescape.Pos]bool{{File: "main.go", Line: 5, Col: 12}: true}}, nil)
	if got := check(t, src); got != "" {
		t.Errorf("with gc:\n%s", got)
	}
	// A caller that asked already is not asked again.
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pkg.EscapesErr = errors.New("asked")
	if ds := Check(pkg); len(ds) != 1 || !strings.Contains(ds[0].Msg, "while asked") {
		t.Errorf("Check = %v", ds)
	}
}

// goldenDirs returns the program directories under testdata/golden.
func goldenDirs(t *testing.T) []string {
	_, file, _, _ := runtime.Caller(0)
	dirs, err := filepath.Glob(filepath.Join(filepath.Dir(file), "..", "..", "testdata", "golden", "*"))
	if err != nil || len(dirs) == 0 {
		t.Fatalf("no golden programs: %v", err)
	}
	return dirs
}
