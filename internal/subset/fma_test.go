package subset

import (
	"errors"
	"go/ast"
	"go/types"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/diag"
	"github.com/pigfox/gopatina/internal/fma"
	"github.com/pigfox/gopatina/internal/load"
)

var (
	arm64 = fma.Target{GoVersion: "go1.27.1", GOOS: "linux", GOARCH: "arm64"}
	v3    = fma.Target{GoVersion: "go1.27.1", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}
)

// at returns the position of the n-th occurrence (from 0) of op on the
// line containing marker, as gc reports a fused site.
func at(t *testing.T, src, marker, op string, n int) fma.Pos {
	t.Helper()
	for i, line := range strings.Split(src, "\n") {
		if !strings.Contains(line, marker) {
			continue
		}
		col := -1
		for k, rest := 0, line; k <= n; k++ {
			j := strings.Index(rest, op)
			if j < 0 {
				t.Fatalf("%q not in %q", op, line)
			}
			col += j + 1
			rest = rest[j+1:]
		}
		return fma.Pos{File: "/p/main.go", Line: i + 1, Col: col + 1}
	}
	t.Fatalf("no line with %q", marker)
	return fma.Pos{}
}

// fused checks src with gc's report sites for target, and returns the
// package and the diagnostics.
func fused(t *testing.T, src string, target fma.Target, sites ...fma.Site) (*load.Package, string) {
	t.Helper()
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pkg.Fused = &fma.Sites{Target: target, List: sites}
	ds := Check(pkg)
	if len(ds) == 0 {
		return pkg, ""
	}
	return pkg, (&diag.Error{Dir: "/p", Diags: ds}).Error()
}

const fmaSrc = `package main

import "fmt"

func f(a, b, c, d float64) float64 {
	x := a*b + c       // add
	y := a*b + c*d     // two
	w := c - a*b       // sub
	v := a*b - c       // msub
	u := a/4 + c       // div
	s := a*2 + c       // double
	r := (a * 0.5) + c // half
	n := 1 + 2
	return x + y + w + v + u + s + r + float64(n)
}

func main() { fmt.Println(f(1, 2, 3, 4)) }
`

// mulText renders a fusion's multiply as source.
func mulText(f fma.Fusion) string {
	x, _ := f.Mul.X.(*ast.Ident)
	y, ok := f.Mul.Y.(*ast.Ident)
	if !ok {
		return x.Name + "*k"
	}
	return x.Name + "*" + y.Name
}

func TestFusionForms(t *testing.T) {
	site := func(marker, op string, n int) fma.Site { return fma.Site{Pos: at(t, fmaSrc, marker, op, n)} }
	pkg, errs := fused(t, fmaSrc, arm64,
		site("// add", "+", 0), site("// two", "+", 0), site("// sub", "-", 0), site("// msub", "-", 0), site("// half", "+", 0))
	if errs != "" {
		t.Fatal(errs)
	}
	got := map[string]string{}
	for e, f := range pkg.Fusions {
		got[pkg.Fset.Position(e.OpPos).String()] = mulText(f) + " " + map[fma.Form]string{fma.Add: "add", fma.SubMul: "a-xy", fma.MulSub: "xy-a"}[f.Form]
	}
	want := map[string]string{
		"/p/main.go:6:11":  "a*b add",
		"/p/main.go:7:11":  "c*d add", // arm64 tries the left operand as the addend first
		"/p/main.go:8:9":   "a*b a-xy",
		"/p/main.go:9:11":  "a*b xy-a",
		"/p/main.go:12:17": "a*k add",
	}
	if len(got) != len(want) {
		t.Errorf("fusions %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q (all %v)", k, got[k], v, got)
		}
	}
	// amd64 tries the left operand as the multiply first.
	pkg, errs = fused(t, fmaSrc, v3, site("// two", "+", 0))
	for _, f := range pkg.Fusions {
		if errs != "" || mulText(f) != "a*b" {
			t.Errorf("v3: %s %s", mulText(f), errs)
		}
	}
}

// TestFusionAMD64Sub follows go1.28's AMD64.rules: SUBSD (MULSD x y) z
// (x*y - z) before SUBSD x (MULSD y z) (x - y*z), so a difference of two
// multiplies takes the left one as the multiply, unlike arm64.
func TestFusionAMD64Sub(t *testing.T) {
	src := `package main

import "fmt"

func f(a, b, c, d float64) float64 {
	w := c - a*b   // sub
	v := a*b - c   // msub
	q := a*b - c*d // two
	p := a * b
	o := c - p // local
	return w + v + q + o
}

func main() { fmt.Println(f(1, 2, 3, 4)) }
`
	v28 := fma.Target{GoVersion: "go1.28rc1", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}
	site := func(marker string) fma.Site { return fma.Site{Pos: at(t, src, marker, "-", 0)} }
	pkg, errs := fused(t, src, v28, site("// sub"), site("// msub"), site("// two"), site("// local"))
	if errs != "" {
		t.Fatal(errs)
	}
	got := map[int]string{}
	for e, f := range pkg.Fusions {
		got[pkg.Fset.Position(e.OpPos).Line] = mulText(f) + " " + map[fma.Form]string{fma.Add: "add", fma.SubMul: "a-xy", fma.MulSub: "xy-a"}[f.Form]
	}
	want := map[int]string{6: "a*b a-xy", 7: "a*b xy-a", 8: "a*b xy-a", 10: "a*b a-xy"}
	if len(got) != len(want) {
		t.Errorf("fusions %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("line %d: %q, want %q (all %v)", k, got[k], v, got)
		}
	}
}

func TestFusionRefused(t *testing.T) {
	site := func(marker, op string, n int) fma.Site { return fma.Site{Pos: at(t, fmaSrc, marker, op, n)} }
	for name, c := range map[string]struct {
		target fma.Target
		site   fma.Site
		want   string
	}{
		"divide":    {arm64, site("// div", "+", 0), "a float + that gc fuses with a multiply for go1.27.1 linux/arm64, whose multiply is not one of its operands, is not supported"},
		"double":    {arm64, site("// double", "+", 0), "whose multiply is not one of its operands"},
		"inlined":   {arm64, fma.Site{Pos: at(t, fmaSrc, "// add", "+", 0), Inlined: []fma.Pos{{File: "/p/main.go", Line: 17, Col: 28}}}, "a float multiply-add gc fuses for go1.27.1 linux/arm64 where it inlines this function (at /p/main.go:17:28) is not supported"},
		"not an op": {arm64, fma.Site{Pos: fma.Pos{File: "/p/main.go", Line: 6, Col: 2}}, "an operation gc fuses into a float multiply-add here for go1.27.1 linux/arm64, which is not a float + or -, is not supported"},
		"v3 divide": {v3, site("// div", "+", 0), "a float + that gc fuses with a multiply for go1.27.1 linux/amd64 GOAMD64=v3, whose multiply is not one of its operands"},
	} {
		if _, errs := fused(t, fmaSrc, c.target, c.site); !strings.Contains(errs, c.want) {
			t.Errorf("%s: %s", name, errs)
		}
	}
	// A site in code GoPatina does not write is not the program's.
	if _, errs := fused(t, fmaSrc, arm64, fma.Site{Pos: fma.Pos{File: "/usr/local/go/src/math/sin.go", Line: 1, Col: 1}}); errs != "" {
		t.Errorf("outside: %s", errs)
	}
	src32 := "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float32) float32 { return a*b + c } // f32\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
	if pkg, errs := fused(t, src32, arm64, fma.Site{Pos: at(t, src32, "// f32", "+", 0)}); errs != "" || len(pkg.Fusions) != 1 {
		t.Errorf("float32: %s", errs) // fused as float64 is
	}
}

// TestFusionUnknown checks that, when gc's report is not available on a
// target that fuses, every float + and - is refused, and nothing else.
func TestFusionUnknown(t *testing.T) {
	pkg, err := load.Source("/p", "main.go", fmaSrc, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pkg.FusedErr = errors.New("the report is missing")
	ds := Check(pkg)
	n := 0
	for _, d := range ds {
		if strings.Contains(d.Msg, "which gc may fuse with a multiply for this target, while the report is missing") {
			n++
		}
	}
	// 7 statements of one + or -, the return's seven +, and float64(n)'s:
	// every float + and -, not 1 + 2.
	if n != 14 || len(ds) != n {
		t.Errorf("%d of %d: %v", n, len(ds), ds)
	}
	// A target that never fuses: nothing to match.
	pkg, _ = load.Source("/p", "main.go", fmaSrc, "go1.25")
	if ds := Check(pkg); len(ds) != 0 || pkg.Fusions != nil {
		t.Errorf("no fusion: %v %v", ds, pkg.Fusions)
	}
	_ = types.Float64
}

// TestFusionLocal checks a product held in a local assigned it once,
// which gc fuses with a later add: accepted, its multiply kept; and every
// other way of setting the local refused, since gc's value at the add
// may then not be that multiply.
func TestFusionLocal(t *testing.T) {
	const ok = "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float64) float64 {\n\tp := a * b\n\treturn p + c // site\n}\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
	pkg, errs := fused(t, ok, arm64, fma.Site{Pos: at(t, ok, "// site", "+", 0)})
	if errs != "" || len(pkg.Kept) != 1 || len(pkg.Fusions) != 1 {
		t.Errorf("accepted: %s %v %v", errs, pkg.Kept, pkg.Fusions)
	}
	for name, body := range map[string]string{
		"set twice": "p := a * b\n\tp = c\n\treturn p + c // site",
		"address":   "p := a * b\n\tq := &p\n\t_ = q\n\treturn p + c // site",
		"if init":   "if p := a * b; c > 0 {\n\t\treturn p + c // site\n\t}\n\treturn 0",
		"not a mul": "p := a + b\n\treturn p + c // site",
		"inc":       "p := a * b\n\tp++\n\treturn p + c // site",
		"var":       "var p float64\n\tp = a * b\n\treturn p + c // site",
		"range":     "p := a * b\n\tfor _, p = range []float64{} {\n\t}\n\treturn p + c // site",
		"closure":   "p := a * b\n\tg := func() { _ = p }\n\t_ = g\n\treturn p + c // site",
	} {
		src := "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float64) float64 {\n\t" + body + "\n}\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
		if _, errs := fused(t, src, arm64, fma.Site{Pos: at(t, src, "// site", "+", 0)}); !strings.Contains(errs, "whose multiply is not one of its operands") {
			t.Errorf("%s: %s", name, errs)
		}
	}
	// A closure in the function that does not name the local: accepted.
	srcLit := "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float64) float64 {\n\tp := a * b\n\tg := func() float64 { return c }\n\treturn p + g() // site\n}\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
	if pkg, errs := fused(t, srcLit, arm64, fma.Site{Pos: at(t, srcLit, "// site", "+", 0)}); errs != "" || len(pkg.Fusions) != 1 {
		t.Errorf("closure that does not capture: %s %v", errs, pkg.Fusions)
	}
	// In a case of a switch: accepted.
	src0 := "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float64) float64 {\n\tswitch {\n\tcase c > 0:\n\t\tp := a * b\n\t\treturn p + c // site\n\t}\n\treturn 0\n}\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
	if _, errs := fused(t, src0, arm64, fma.Site{Pos: at(t, src0, "// site", "+", 0)}); errs != "" {
		t.Errorf("case: %s", errs)
	}
	// var p = a * b, once: accepted.
	src := "package main\n\nimport \"fmt\"\n\nfunc f(a, b, c float64) float64 {\n\tvar p = a * b\n\treturn c - p // site\n}\n\nfunc main() { fmt.Println(f(1, 2, 3)) }\n"
	if _, errs := fused(t, src, arm64, fma.Site{Pos: at(t, src, "// site", "-", 0)}); errs != "" {
		t.Errorf("var: %s", errs)
	}
	// A package-level variable is not a local.
	src = "package main\n\nimport \"fmt\"\n\nvar g = 2.0 * 3.0\n\nfunc f(c float64) float64 {\n\treturn g + c // site\n}\n\nfunc main() { fmt.Println(f(1)) }\n"
	if _, errs := fused(t, src, arm64, fma.Site{Pos: at(t, src, "// site", "+", 0)}); !strings.Contains(errs, "whose multiply is not one of its operands") {
		t.Errorf("global: %s", errs)
	}
}

// TestFusionOpAssign checks float x += y and x -= y at a site gc fuses
// (issue #223): matched as x + y and x - y at the operator; a target with
// a call is not, and stays refused; a product held in a local is fused as
// for a binary expression.
func TestFusionOpAssign(t *testing.T) {
	src := "package main\n\nimport \"fmt\"\n\nfunc g() int { return 0 }\n\nfunc f(a, b float64, xs []float64) float64 {\n\tx := 1.0\n\tx += a * b // pa\n\tx -= a * b // ps\n\txs[0] += a * b // pi\n\tp := a * b\n\tx += p // pl\n\txs[g()] += a * b // pc\n\tn := 1\n\tn += 2\n\tx *= 2\n\treturn x + float64(n)\n}\n\nfunc main() { fmt.Println(f(1, 2, []float64{3})) }\n"
	site := func(marker, op string) fma.Site { return fma.Site{Pos: at(t, src, marker, op, 0)} }
	pkg, errs := fused(t, src, arm64, site("// pa", "+="), site("// ps", "-="), site("// pi", "+="), site("// pl", "+="))
	if errs != "" || len(pkg.Fusions) != 4 || len(pkg.Kept) != 1 {
		t.Errorf("accepted: %s %v %v", errs, pkg.Fusions, pkg.Kept)
	}
	if _, errs := fused(t, src, arm64, site("// pc", "+=")); !strings.Contains(errs, "which is not a float + or -, is not supported") {
		t.Errorf("a call in the target: %s", errs)
	}
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pkg.FusedErr = errors.New("the report is missing")
	n := 0
	for _, d := range Check(pkg) {
		if strings.Contains(d.Msg, "a float +, which gc may fuse") || strings.Contains(d.Msg, "a float -, which gc may fuse") {
			n++
		}
	}
	if n != 5 { // four op-assigns (not the one with a call), and the return's +
		t.Errorf("unknown report: %d refused", n)
	}
}

// uintSrc converts floats to unsigned integers in every shape issue #285
// touches: a local holding a multiply, a slice element, a multiply itself
// and a nested one (go1.28 fuses their x - 2^63 on amd64 v3), and the
// conversions it never fuses: to uint32, of a sum, of an int, and of a
// constant.
const uintSrc = `package main

import "fmt"

type N uint64

func f(a, b float64, g float32, xs []float64, k int) {
	p := a * b
	q := g * 3
	u1 := uint64(p)          // local
	u2 := uint(xs[0])        // index
	u3 := uint64(a * b)      // direct
	u4 := N(q)               // named
	u5 := uint32(p)          // u32
	u6 := uint64(a + b)      // sum
	u7 := uint64(k)          // int
	u8 := uint64(1e19)       // const
	u9 := uint64(float64(uint64(a * b))) // nested
	fmt.Println(u1, u2, u3, u4, u5, u6, u7, u8, u9)
}

func main() { f(1, 2, 3, []float64{4}, 5) }
`

// TestFusionUintConversion checks that a float conversion to a 64-bit
// unsigned integer gc reports fused (go1.28, amd64 v3) is refused at the
// conversion, naming it and the target, and that every other conversion
// still compiles, as all of them do where gc fuses none (go1.27).
func TestFusionUintConversion(t *testing.T) {
	v28 := fma.Target{GoVersion: "go1.28rc1", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}
	v27 := fma.Target{GoVersion: "go1.27.5", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}
	site := func(marker, op string, n int) fma.Site { return fma.Site{Pos: at(t, uintSrc, marker, op, n)} }
	if _, errs := fused(t, uintSrc, v27); errs != "" {
		t.Fatalf("go1.27, nothing fused: %s", errs)
	}
	if _, errs := fused(t, uintSrc, v28); errs != "" {
		t.Fatalf("go1.28, nothing reported: %s", errs)
	}
	_, errs := fused(t, uintSrc, v28,
		site("// local", "p)", 0), site("// index", "[", 0), site("// direct", "*", 0),
		site("// named", "q)", 0), site("// nested", "*", 0))
	for _, want := range []string{
		"main.go:10:8: a conversion of a float to a 64-bit unsigned integer, uint64(p), whose x - 2^63 gc fuses with a multiply for go1.28rc1 linux/amd64 GOAMD64=v3 (issue #285), is not supported in patina mode yet",
		"main.go:11:8: a conversion of a float to a 64-bit unsigned integer, uint(xs[0]),",
		"main.go:12:8: a conversion of a float to a 64-bit unsigned integer, uint64(a * b),",
		"main.go:13:8: a conversion of a float to a 64-bit unsigned integer, N(q),",
		"main.go:18:23: a conversion of a float to a 64-bit unsigned integer, uint64(a * b),", // the inner one
	} {
		if !strings.Contains(errs, want) {
			t.Errorf("missing %q in:\n%s", want, errs)
		}
	}
	if n := strings.Count(errs, "is not supported"); n != 5 {
		t.Errorf("%d refusals, want 5:\n%s", n, errs)
	}
	// A report at a conversion that is not to a 64-bit unsigned integer is
	// not one of these: it stays the generic refusal.
	if _, errs := fused(t, uintSrc, v28, site("// u32", "p)", 0)); !strings.Contains(errs, "which is not a float + or -") {
		t.Errorf("u32: %s", errs)
	}
}

// TestFusionUnknownUintConversion checks the conversions refused when gc's
// report is not available: on go1.28 amd64 v3, and when the target is not
// known, every float conversion to a 64-bit unsigned integer that is not a
// constant; on go1.27 and on arm64, none.
func TestFusionUnknownUintConversion(t *testing.T) {
	src := uintSrc
	count := func(target fma.Target) int {
		pkg, err := load.Source("/p", "main.go", src, "go1.25")
		if err != nil {
			t.Fatal(err)
		}
		pkg.Target = target
		pkg.FusedErr = errors.New("the report is missing")
		c := &checker{pkg: pkg}
		c.checkFusion()
		n := 0
		for _, d := range c.diags {
			if strings.Contains(d.Msg, "whose x - 2^63 gc may fuse with a multiply for this target (issue #285), while the report is missing") {
				n++
			}
		}
		return n
	}
	// u1, u2, u3, u4, u6 and the two of u9: not u5, u7 or u8.
	if n := count(fma.Target{GoVersion: "go1.28rc1", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}); n != 7 {
		t.Errorf("go1.28: %d", n)
	}
	if n := count(fma.Target{}); n != 7 {
		t.Errorf("unknown target: %d", n)
	}
	if n := count(fma.Target{GoVersion: "go1.27.5", GOOS: "linux", GOARCH: "amd64", GOAMD64: "v3"}); n != 0 {
		t.Errorf("go1.27: %d", n)
	}
	if n := count(fma.Target{GoVersion: "go1.28rc1", GOOS: "linux", GOARCH: "arm64"}); n != 0 {
		t.Errorf("arm64: %d", n)
	}
}
