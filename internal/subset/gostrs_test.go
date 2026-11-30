package subset

import (
	"fmt"
	"go/ast"
	"go/types"
	"sort"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// goStrNames lists pkg's GoStr variables as name@line:col, sorted.
func goStrNames(pkg *load.Package) []string {
	var got []string
	for v := range GoStrs(pkg).Vars {
		q := pkg.Fset.Position(v.Pos())
		got = append(got, fmt.Sprintf("%s@%d:%d", v.Name(), q.Line, q.Column))
	}
	sort.Strings(got)
	return got
}

// TestGoStrs checks which strings are GoStrs (RFC 0024, step 1): the
// seeds, what they flow into, and nothing else. A slice of an ASCII string
// stays a String, and so does a parameter only ever passed valid strings.
func TestGoStrs(t *testing.T) {
	src := `package main

import "fmt"

func show(s string) { fmt.Println(len(s)) }

func plain(s string) int { return len(s) }

func main() {
	b := []byte{0xff}
	a := string(b)
	show(a)
	ascii := "abc"
	c := ascii[1:]
	fmt.Println(plain(c), plain("é"))
	w := "é"
	d := w[:1]
	e := d
	var f string
	f = c
	fmt.Println(e, f, len(d))
	for _, r := range []string{"x"} {
		g := r[:0]
		fmt.Println(g)
	}
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	got := strings.Join(goStrNames(pkg), " ")
	want := "a@11:2 d@17:2 e@18:2 g@23:3 s@5:11"
	if got != want {
		t.Errorf("GoStrs = %s, want %s", got, want)
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Errorf("Check: %v", ds)
	}
	p := GoStrs(pkg)
	if p != GoStrs(pkg) {
		t.Error("GoStrs is not computed once")
	}
	for v := range p.Vars {
		if p.Why[v] == nil {
			t.Errorf("%s: no reason recorded", v.Name())
		}
	}
}

// TestGoStrsFromSeeds checks the analysis on every golden program: it is
// deterministic, and a GoStr appears only where a seed reaches. Each
// GoStr's reason is a seed, or a GoStr it was stored from, so that
// following the reasons back always ends at a seed.
func TestGoStrsFromSeeds(t *testing.T) {
	for _, dir := range goldenDirs(t) {
		pkg, err := load.Dir(dir, dir)
		if err != nil {
			t.Fatal(err)
		}
		p := GoStrs(pkg)
		if len(p.Vars) > 0 && len(p.Seeds) == 0 {
			t.Errorf("%s: %d GoStrs and no seed", dir, len(p.Vars))
		}
		for v := range p.Vars {
			seen := map[*types.Var]bool{}
			for w := v; ; {
				e := ast.Unparen(p.Why[w])
				if p.Seeds[e] {
					break
				}
				id, ok := e.(*ast.Ident)
				u, _ := pkg.Info.Uses[id].(*types.Var)
				if !ok || !p.Vars[u] || seen[u] {
					t.Errorf("%s: %s is a GoStr that no seed reaches", dir, v.Name())
					break
				}
				seen[u] = true
				w = u
			}
		}
		// The same program, analyzed again from scratch, has the same
		// GoStrs.
		again, err := load.Dir(dir, dir)
		if err != nil {
			t.Fatal(err)
		}
		if a, b := strings.Join(goStrNames(pkg), " "), strings.Join(goStrNames(again), " "); a != b {
			t.Errorf("%s: GoStrs differ between runs: %s and %s", dir, a, b)
		}
	}
}

// TestGoStrsRejected checks the uses of a string that may not be valid
// UTF-8 that step 1 refuses by name.
func TestGoStrsRejected(t *testing.T) {
	const other = "a string that may not be valid UTF-8 (RFC 0024), used other than stored in a local variable"
	tests := []struct{ name, body, want string }{
		{"concatenated", "s := string(b); fmt.Println(s + \"!\")", "a string that may not be valid UTF-8 concatenated (RFC 0024, step 2)"},
		{"concatenated into", "s := string(b); s += \"!\"", "a string that may not be valid UTF-8 concatenated"},
		{"field", "s := string(b); x := box{s: s}; _ = x", other},
		{"pair from a call", "s, n := pair(); s = string(b); _ = n; fmt.Println(s)", "a string variable defined by a multi-value assignment that also holds bytes"},
		{"var pair", "var s, n = pair(); s = string(b); _ = n; fmt.Println(s)", "a string variable defined by a multi-value declaration that also holds bytes"},
		{"address", "s := \"x\"; p := &s; s = string(b); _ = p", "a string variable defined by a pointer to it that also holds bytes"},
		{"type switch", "var x any = \"a\"; switch s := x.(type) { case string: s = string(b); fmt.Println(s) }", "a string variable defined by a type switch that also holds bytes"},
		{"go", "s := string(b); go take(s)", "passed to a goroutine or a deferred call"},
		{"defer", "s := string(b); defer take(s)", "passed to a goroutine or a deferred call"},
		{"variadic", "s := string(b); many(s)", other},
		{"func value", "s := string(b); f := take; f(s)", other},
		{"other package", "s := string(b); _ = strings.ToUpper(s)", other},
		{"printf", "s := string(b); fmt.Printf(\"%s\", s)", other},
		{"blank", "_ = string(b)", other},
		{"parenthesized", "_ = (string(b))", other},
		{"pair into a field", "var x box; x.s, x.n = string(b), 1", other},
		{"converted", "type name string; s := string(b); _ = name(s)", other},
		{"literal param", "f := func(s string) { s = string(b); fmt.Println(s) }; f(\"x\")", "a parameter of a method or a function literal that takes a string that may not be valid UTF-8"},
		{"method", "var x box; fmt.Println(x.has(string(b)))", "a parameter of a method or a function literal"},
		{"captured", "s := string(b); f := func() int { return len(s) }; _ = f", "captured by a function literal"},
		{"returned", "_ = func() string { return string(b) }", "returned from a function"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\nvar _ = strings.Join\nvar _ = fmt.Sprint\ntype box struct{ s string; n int }\nfunc (box) has(s string) bool { return len(s) > 0 }\nfunc pair() (string, int) { return \"\", 0 }\nfunc take(s string) {}\nfunc many(s ...string) {}\nfunc main() {\n\tb := []byte{0xff}\n\t_ = b\n\t" + tt.body + "\n}\n"
			got := check(t, src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("diagnostics do not contain %q:\n%s", tt.want, got)
			}
		})
	}
}
