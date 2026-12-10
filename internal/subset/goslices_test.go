package subset

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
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

// TestGoSliceTruncates checks that s = s[:0] (or s[0:0]) into a local
// slice seeds nothing: the slice stays a Vec and the reslice is a clear.
// Into a parameter, into a slice that is a GoSlice for another reason, or
// with any other bound, it is a GoSlice's reslice as before.
func TestGoSliceTruncates(t *testing.T) {
	src := `package main

import "fmt"

const zero = 0

func param(p []int) { p = p[:0]; fmt.Println(p) }

func main() {
	a := []int{1}
	a = a[:0]
	b := []int{2}
	b = b[0:zero]
	c := []int{3}
	c = c[:0]
	fmt.Println(cap(c))
	d := []int{4}
	d = d[1:1]
	e := []int{5}
	e = e[:0:0]
	param(nil)
	fmt.Println(a, b, c, d, e)
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	p := GoSlices(pkg)
	var got []string
	for v := range p.Vars {
		got = append(got, v.Name())
	}
	sort.Strings(got)
	if want := "c d e p"; strings.Join(got, " ") != want {
		t.Errorf("GoSlices = %v, want %s", got, want)
	}
	var lines []int
	for x := range p.Truncates {
		lines = append(lines, pkg.Fset.Position(x.Pos()).Line)
	}
	sort.Ints(lines)
	if fmt.Sprint(lines) != "[11 13]" {
		t.Errorf("Truncates at lines %v, want [11 13]", lines)
	}
}

// A program whose only reslice is a truncation has no GoSlice at all.
func TestGoSliceTruncatesOnly(t *testing.T) {
	src := "package main\nimport \"fmt\"\nfunc main() { s := []int{1}; s = s[:0]; s = append(s, 2); fmt.Println(s) }\n"
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	if p := GoSlices(pkg); len(p.Vars) != 0 || len(p.Truncates) != 1 {
		t.Errorf("Vars = %v, Truncates = %v", p.Vars, p.Truncates)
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
		if n := len(GoSlices(pkg).Vars); n > 0 && !strings.HasPrefix(filepath.Base(dir), "goslice") {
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
		{"sliced into an argument", "s := []int{1}; take(s[1:]); _ = cap(s); s = s[0:1:1]; _ = s[0:1:1]", "a slice expression other than s = s[i:j], s = s[i:j:k] and t := s[i:j] (step 3b) of s, " + obs},
		{"view of another", "s := []int{1}; t := []int{2}; s = t[1:]; _ = cap(s); _ = cap(t)", "a slice expression other than s = s[i:j], s = s[i:j:k] and t := s[i:j] (step 3b) of t, " + obs},
		{"three-index", "s := []int{1}; _ = s[0:1:1]; _ = cap(s)", "a slice expression other than s = s[i:j], s = s[i:j:k] and t := s[i:j] (step 3b) of s, " + obs},
		{"append of another", "s := []int{1}; t := []int{2}; s = append(t, 1); _ = cap(s); _ = cap(t)", "an append other than s = append(s, x, ...) of t, " + obs},
		{"nil declared", "var s []int = nil; _ = cap(s)", "a declaration other than var s []T, a literal or make of s, " + obs},
		{"assigned", "s := []int{1}; t := []int{2}; s = t; _ = cap(s); _ = cap(t)", "an assignment other than s = s[i:j], s = append(s, x, ...), s = make(...) and s = []T{...} of s, " + obs},
		{"assigned make", "var s []int; s = make([]int, 2); s = []int{3}; _ = cap(s)", ""},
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

// TestGoSliceViews checks the views of step 2: what a view may do, and
// the uses and changes refused by name, among them decision 3's suite.
func TestGoSliceViews(t *testing.T) {
	escapesAll(t, &goescape.Report{Appends: map[goescape.Pos]bool{}}, nil)
	const obs = "a slice whose capacity or nil-ness the program observes (RFC 0021, step 2), is not supported"
	changed := func(o, v string) string {
		return "a change of " + o + " while " + v + ", a view of its array, is still used (RFC 0021, step 2), is not supported"
	}
	tests := []struct{ name, body, want string }{
		// What a view may do, and changes the liveness rule allows.
		{"reads", "t := s[:1]; u := t[0:2]; fmt.Println(len(t), cap(u), t[0], t == nil, nil != u); for _, x := range t { _ = x }; take(t); two(1, u); take(s); var w []int; x := w[:0]; take(x)", ""},
		{"changed before", "s[0] = 5; t := s[:1]; _ = cap(t)", ""},
		{"changed after", "t := s[:1]; _ = cap(t); s[0] = 5; s = append(s, 1); s[1]++", ""},
		{"declared in the loop", "for i := 0; i < 2; i++ { t := s[:1]; _ = cap(t); s[0] = i }", ""},
		{"loop without the view", "t := s[:1]; _ = cap(t); for i := 0; i < 2; i++ { s[0] = i }", ""},
		// Decision 3: the owner changed while the view is used.
		{"element changed", "t := s[:1]; s[0] = 5; _ = cap(t)", changed("s", "t")},
		{"element incremented", "t := s[:1]; s[0]++; _ = cap(t)", changed("s", "t")},
		{"appended", "t := s[:1]; s = append(s, 1); _ = cap(t)", changed("s", "t")},
		{"resliced", "t := s[:1]; s = s[1:]; _ = cap(t)", changed("s", "t")},
		{"in a loop", "t := s[:1]; for i := 0; i < 2; i++ { _ = cap(t); s[0] = i }", changed("s", "t")},
		{"through a view of a view", "t := s[:2]; u := t[:1]; s[0] = 1; _ = cap(u)", changed("s", "u")},
		{"two views", "t := s[:1]; u := s[:2]; s[0] = 1; _ = cap(t); _ = cap(u)", changed("s", "t")},
		// Decision 3: a view outliving its owner, in a goroutine, in a struct.
		{"returned", "_ = tail()\n}\nfunc tail() []int {\n\ts := []int{1, 2}\n\tt := s[1:]\n\treturn t", "returning a view of an array, which would outlive the array's owner of t, " + obs},
		{"go", "t := s[:1]; go take(t)", "passing a view of an array to a goroutine of t, " + obs},
		{"go literal", "t := s[:1]; go func() { _ = cap(t) }()", "a view of an array used in a goroutine of t, " + obs},
		{"in a struct", "t := s[:1]; _ = struct{ p []int }{t}", "a view of an array in a struct or other composite value of t, " + obs},
		{"in a keyed struct", "t := s[:1]; _ = struct{ p []int }{p: t}", "a view of an array in a struct or other composite value of t, " + obs},
		// The other uses step 2 refuses.
		{"parenthesized", "t := s[:1]; _ = cap((t))", "a parenthesized use of t, " + obs},
		{"append", "t := s[:1]; t = append(t, 1)", "an append to a view of an array (RFC 0021, decision 4) of t, " + obs},
		{"defer", "t := s[:1]; defer take(t)", "passing a view of an array in a defer statement of t, " + obs},
		{"variadic", "t := s[:1]; many(t)\n}\nfunc many(x ...[]int) {", "passing it to a variadic parameter of t, " + obs},
		{"element of a view of a view written", "t := s[:2]; u := t[:1]; u[0] = 1", "a change through a view of a view or of a parameter (step 3 writes through a view of the slice itself) of u, " + obs},
		{"element address", "t := s[:1]; p := &t[0]; _ = p", "the address of an element of a view of an array of t, " + obs},
		{"parameter written", "t := s[:1]; change(t)\n}\nfunc change(x []int) { x[0] = 1", "a change through a parameter that takes views of x, " + obs},
		{"three-index", "t := s[:1]; _ = t[0:1:1]", "a reslice of a view of an array other than u := t[i:j] (step 3b) of t, " + obs},
		{"resliced view", "t := s[:1]; t = t[1:]", "a reslice of a view of an array other than u := t[i:j] (step 3b) of t, " + obs},
		// Step 3: three indexes, and views written through.
		{"three indexes", "s = s[0:2:3]; t := s[0:1:2]; u := t[0:1:1]; fmt.Println(cap(t), cap(u))", ""},
		{"written through", "w := s[1:3]; w[0] = 5; w[1]++; take(w); fmt.Println(w); _ = cap(s)", ""},
		{"written through in a loop", "for i := 0; i < 2; i++ { w := s[1:]; w[0] = i; _ = cap(s) }", ""},
		{"owner used", "w := s[1:3]; w[0] = 5; _ = len(s); w[1] = 6", "a use of s while w, a view of its array written through, is still used (RFC 0021, step 3), is not supported"},
		{"owner used in a loop", "w := s[1:3]; for i := 0; i < 2; i++ { w[0] = i; _ = len(s) }", "a use of s while w, a view of its array written through, is still used (RFC 0021, step 3), is not supported"},
		{"another view", "t := s[:2]; w := s[1:3]; w[0] = 5; _ = cap(t)", "a view of s written through while t, another view of its array, is still used (RFC 0021, step 3), is not supported"},
		{"of a view", "t := s[:3]; w := t[1:]; w[0] = 1", "a change through a view of a view or of a parameter"},
		{"viewed again", "w := s[1:3]; w[0] = 5; u := w[:1]; _ = u", "a view of a view written through (step 3b) of w, " + obs},
		{"assigned", "t := s[:1]; t = s; _ = cap(t)", "an assignment to a view of an array other than t = s[i:j] of the slice it views of t, " + obs},
		// Step 3b.
		{"viewed again", "t := s[:1]; t = s[1:]; fmt.Println(t)", ""},
		{"viewed again from another", "o := []int{1}; t := s[:1]; t = o[:]; _ = cap(o); fmt.Println(t)", "an assignment to a view of an array other than t = s[i:j] of the slice it views of t, " + obs},
		{"var view", "var t []int = s[1:]; fmt.Println(cap(t))", ""},
		{"view of an array", "a := [3]int{1, 2, 3}; t := a[1:]; var u []int = a[:2:3]; fmt.Println(cap(t), cap(u))", ""},
		{"array written through", "a := [3]int{1, 2, 3}; w := a[1:]; w[0] = 5; fmt.Println(a)", ""},
		{"view of a package-level array", "_ = cap(s); t := pa[1:]; fmt.Println(t)\n}\nvar pa = [2]int{1, 2}\nfunc never() {", "a slice expression (s[i:j]) is not supported"},
		{"view of a string", "x := \"abc\"; t := x[1:]; fmt.Println(t)", ""},
		{"view of a field", "type Q struct{ a [2]int }; q := Q{}; t := q.a[:]; fmt.Println(t)", "a slice expression (s[i:j]) is not supported"},
		{"view of an array of structs", "type P struct{ X int }; a := [1]P{{1}}; t := a[:]; fmt.Println(len(t))", "a slice expression (s[i:j]) is not supported"},
		{"array changed", "a := [3]int{1, 2, 3}; t := a[1:]; a[0] = 5; fmt.Println(t)", "a change of a while t, a view of its array, is still used (RFC 0021, step 2)"},
		{"copied into", "t := s[:2]; copy(t, s[1:]); _ = cap(t)", "the copy built-in of other than two slice variables"},
		{"copy into a view", "w := s[:1]; o := []int{9}; copy(w, o); fmt.Println(w, cap(o))", ""},
		{"copy into a parameter", "x := s[:1]; cp(x)\n}\nfunc cp(x []int) { o := []int{1}; copy(x, o); _ = cap(x)", "copying into a parameter that takes views of x, " + obs},
		{"copied", "t := s[:1]; var u []int; u = t; _ = u", "copying a view of an array into another variable of t, " + obs},
		{"literal parameter viewed", "f := func(x []int) { u := x[:1]; _ = cap(u) }; _ = f", "a parameter of a function literal of x, a slice whose capacity or nil-ness the program observes (RFC 0021, step 1)"},
		{"captured", "t := s[:1]; f := func() { _ = cap(t) }; f()", "a view of an array used in a function literal of t, " + obs},
		{"range assigned", "t := s[:1]; for _, t = range [][]int{{1}} {}; _ = cap(t)", "a use of a view of an array other than len, cap, reading an element, range, printing, u := t[i:j], comparing with nil or passing to a parameter of t, " + obs},
		{"as an interface", "t := s[:1]; var x any = t; _ = x", "a use of a view of an array other than len, cap"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport \"fmt\"\nvar _ = fmt.Sprint\nfunc take(x []int) { _ = cap(x) }\nfunc two(n int, x []int) { take(x) }\nfunc main() {\n\ts := []int{1, 2, 3}\n\t_ = cap(s)\n\t" + tt.body + "\n}\n"
			got := check(t, src)
			if tt.want == "" {
				if strings.Contains(got, "RFC 0021, step") {
					t.Errorf("refused:\n%s", got)
				}
				return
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
