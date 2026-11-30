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
			if !reachedBySeed(pkg, p, v) {
				t.Errorf("%s: %s is a GoStr that no seed reaches", dir, v.Name())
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
		{"concatenated into a field", "var x box; x.s += string(b)", other},
		{"pair mixed", "s, n := pair(); s = string(b); _ = n; fmt.Println(s)", "a multi-value call whose string result is stored where a string that may not be valid UTF-8 is not, or the other way"},
		{"errorf", "fmt.Println(fmt.Errorf(\"%s\", string(b)))", other},
		{"printf width", "fmt.Printf(\"%5s\", string(b))", "printed with %5s"},
		{"printf extra", "fmt.Printf(\"%d\", 1, string(b))", other},
		{"function value result", "f := mk; _ = f", "a method, a function literal, a function used as a value or a library's function that returns"},
		{"function value", "f := take; f(\"x\"); take(string(b))", "a parameter of a method, a function literal, a function used as a value"},
		{"field", "s := string(b); x := box{s: s}; _ = x", other},
		{"pair from another package", "s, ok := os.LookupEnv(\"X\"); s = string(b); _ = ok; fmt.Println(s)", "a string variable defined by a multi-value assignment that also holds bytes"},
		{"var pair", "var s, ok = os.LookupEnv(\"X\"); s = string(b); _ = ok; fmt.Println(s)", "a string variable defined by a multi-value declaration that also holds bytes"},
		{"address", "s := \"x\"; p := &s; s = string(b); _ = p", "a string variable defined by a pointer to it that also holds bytes"},
		{"type switch", "var x any = \"a\"; switch s := x.(type) { case string: s = string(b); fmt.Println(s) }", "a string variable defined by a type switch that also holds bytes"},
		{"go", "s := string(b); go take(s)", "passed to a goroutine or a deferred call"},
		{"defer", "s := string(b); defer take(s)", "passed to a goroutine or a deferred call"},
		{"variadic", "s := string(b); many(s)", other},
		{"func value", "s := string(b); f := take; f(s)", other},
		{"other package", "s := string(b); _ = strings.ToUpper(s)", other},
		{"blank", "_ = string(b)", other},
		{"parenthesized", "_ = (string(b))", other},
		{"pair into a field", "var x box; x.s, x.n = string(b), 1", other},
		{"converted", "type name string; s := string(b); _ = name(s)", other},
		{"literal param", "f := func(s string) { s = string(b); fmt.Println(s) }; f(\"x\")", "a parameter of a method, a function literal, a function used as a value or a library's function that takes"},
		{"method", "var x box; fmt.Println(x.has(string(b)))", "a parameter of a method, a function literal"},
		{"captured", "s := string(b); f := func() int { return len(s) }; _ = f", "captured by a function literal"},
		{"returned", "_ = func() string { return string(b) }", "a method, a function literal, a function used as a value or a library's function that returns"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"strings\"\n)\nvar _ = os.Exit\nvar _ = strings.Join\nvar _ = fmt.Sprint\ntype box struct{ s string; n int }\nfunc (box) has(s string) bool { return len(s) > 0 }\nfunc pair() (string, int) { return \"\", 0 }\nfunc mk() string { return string([]byte{0xff}) }\nfunc take(s string) {}\nfunc many(s ...string) {}\nfunc main() {\n\tb := []byte{0xff}\n\t_ = b\n\t" + tt.body + "\n}\n"
			got := check(t, src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("diagnostics do not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

// reachedBySeed follows v's reasons back: each is a seed, or holds one, or
// holds a GoStr variable or a call of a function whose result is one, or
// is a result of a multi-value call. It reports whether a seed ends the
// chain.
func reachedBySeed(pkg *load.Package, p *GoStrPlan, v *types.Var) bool {
	seen := map[*types.Var]bool{}
	for w := v; w != nil && !seen[w]; {
		seen[w] = true
		if r := p.WhyVar[w]; r != nil {
			w = r
			continue
		}
		var next *types.Var
		found := false
		ast.Inspect(p.Why[w], func(n ast.Node) bool {
			e, ok := n.(ast.Expr)
			switch {
			case !ok || found:
			case p.Seeds[e]:
				found = true
			case next == nil:
				if id, ok := e.(*ast.Ident); ok {
					if u, _ := pkg.Info.Uses[id].(*types.Var); p.Vars[u] && !seen[u] {
						next = u
					}
				}
				if c, ok := e.(*ast.CallExpr); ok {
					if sig, ok := pkg.Info.TypeOf(c.Fun).(*types.Signature); ok && sig.Results().Len() == 1 && p.Vars[sig.Results().At(0)] && !seen[sig.Results().At(0)] {
						next = sig.Results().At(0)
					}
				}
			}
			return !found
		})
		if found {
			return true
		}
		w = next
	}
	return false
}
