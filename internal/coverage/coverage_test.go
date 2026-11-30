package coverage

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/diag"
	"github.com/pigfox/gopatina/internal/load"
	"github.com/pigfox/gopatina/internal/subset"
)

func TestFeature(t *testing.T) {
	for msg, want := range map[string]string{
		"package lib: only package main is supported in patina mode yet (libraries are planned)": "package-main rule",
		"package main has no func main()": "package-main rule",
		"the go statement (goroutines are planned, RFC 0002) is not supported in patina mode yet":                                         "goroutines and channels",
		"make of chan int is not supported in patina mode yet":                                                                            "goroutines and channels",
		"a map type is not supported in patina mode yet":                                                                                  "maps",
		"an interface type is not supported in patina mode yet":                                                                           "interfaces",
		"type any is not supported in patina mode yet":                                                                                    "interfaces",
		"converting a pointer to an interface (pointers as dynamic types come with the pointers RFC) is not supported in patina mode yet": "pointers",
		"an interface with a type set (a generic constraint) is not supported in patina mode yet":                                         "generics",
		"an interface method with a slice parameter is not supported in patina mode yet":                                                  "interfaces",
		"an interface value printed with fmt.Print (use fmt.Println or Printf) is not supported in patina mode yet":                       "interfaces",
		"a switch on an interface value (use a type switch) is not supported in patina mode yet":                                          "interfaces",
		"a function literal (closure) is not supported in patina mode yet":                                                                "closures and function values",
		"range over a function (Go 1.23) is not supported in patina mode yet":                                                             "closures and function values",
		"a generic function (Go 1.18) is not supported in patina mode yet":                                                                "generics",
		"defer is not supported in patina mode yet":                                                                                       "defer",
		"a package-level variable is not supported in patina mode yet":                                                                    "package-level variables",
		"package sync is not supported in patina mode yet":                                                                                "imports of other packages",
		"strconv.Itoa is not supported in patina mode yet":                                                                                "standard library (calls and variables)",
		"unicode/utf8.RuneLen is not supported in patina mode yet":                                                                        "standard library (calls and variables)",
		"github.com/x/y.F is not supported in patina mode yet":                                                                            "calls into other modules",
		"type uint64 is not supported in patina mode yet":                                                                                 "other integer and float types",
		"type []float32 is not supported in patina mode yet":                                                                              "other integer and float types",
		"type io.Reader is not supported in patina mode yet":                                                                              "provided package: io",
		"a pointer to a pointer is not supported in patina mode yet":                                                                      "pointers",
		"a slice expression (s[i:j]) is not supported in patina mode yet":                                                                 "slicing",
		"an array type is not supported in patina mode yet":                                                                               "arrays",
		"range over [256]byte is not supported in patina mode yet":                                                                        "arrays",
		"an embedded field is not supported in patina mode yet":                                                                           "embedded and promoted fields",
		"the <- operator is not supported in patina mode yet":                                                                             "goroutines and channels",
		"vendor/golang.org/x/net/http/httpguts.HeaderValuesContainsToken is not supported in patina mode yet":                             "standard library (calls and variables)",
		"crypto/internal/entropy/v1.0.0.Seed is not supported in patina mode yet":                                                         "standard library (calls and variables)",
		"the format % 7d with a value of type int is not supported in patina mode yet":                                                    FmtVerbs,
		"the format % x with a value of type [4]byte is not supported in patina mode yet":                                                 FmtVerbs,
		"type Timestamp: a struct type from another package is not supported in patina mode yet":                                          "types from other packages",
		"type Code: type uint32 is not supported in patina mode yet":                                                                      "other integer and float types",
		"type sysConn: an alias of type syscall.Conn is not supported in patina mode yet":                                                 "types from other packages",
		"type Set: a map type is not supported in patina mode yet":                                                                        "maps",
		"type H: an alias of a function type is not supported in patina mode yet":                                                         "closures and function values",
		"a channel receive as a statement is not supported in patina mode yet":                                                            "goroutines and channels",
		"range over a map (google.golang.org/grpc/metadata.MD) is not supported in patina mode yet":                                       "maps",
		"range over an array ([4]byte) is not supported in patina mode yet":                                                               "arrays",
		"range over a pointer to an array (*[4]byte) is not supported in patina mode yet":                                                 "arrays",
		"a type assertion in an assignment target is not supported in patina mode yet":                                                    "interfaces",
		"this assignment target is not supported in patina mode yet":                                                                      "statement forms",
		"a range loop that assigns to existing variables (use :=) is not supported in patina mode yet":                                    "statement forms",
		"type unsafe.Pointer is not supported in patina mode yet":                                                                         Excluded,
		"printing a value whose String method may panic is not supported in patina mode yet":                                              FmtMayPanic,
		"printing a slice of a type with a String or Error method is not supported in patina mode yet":                                    FmtVerbs,
		"the format %#v with a value of type string is not supported in patina mode yet":                                                  FmtVerbs,
		"the format %#v with a value of type []interface {} is not supported in patina mode yet":                                          FmtVerbs,
		"the format %016x with a value of type uint64 is not supported in patina mode yet":                                                FmtVerbs,
		"the format %s with a value of type []byte is not supported in patina mode yet":                                                   FmtVerbs,
		"the format %+v with a value of type *main.CommonTlsContext is not supported in patina mode yet":                                  FmtVerbs,
		"printing a value of type main.Point is not supported in patina mode yet":                                                         FmtVerbs,
		"printing a value of type interface {} is not supported in patina mode yet":                                                       "interfaces",
		"the format %v with a value of type any is not supported in patina mode yet":                                                      "interfaces",
		"the format %s with a value of type []any is not supported in patina mode yet":                                                    "interfaces",
		"the format %s with a value of type time.Duration is not supported in patina mode yet":                                            "provided package: time",
		"the format %s with a value of type *net/http.pattern is not supported in patina mode yet":                                        "types from other packages",
		"printing a value of type []*github.com/x/y.ValueType is not supported in patina mode yet":                                        "types from other packages",
		"the format %v with a value of type main.Op is not supported in patina mode yet":                                                  FmtVerbs,
		"type Kind: a named type that is not a struct is not supported in patina mode yet":                                                "named non-struct types",
		"a type alias is not supported in patina mode yet":                                                                                "type aliases",
		"a struct field of type error is not supported in patina mode yet":                                                                "struct fields of type error",
		"an anonymous struct type is not supported in patina mode yet":                                                                    "anonymous structs and local types",
		"reflect.ValueOf is not supported in patina mode yet":                                                                             Excluded,
		"package unsafe is not supported in patina mode yet":                                                                              Excluded,
		"the error from f is not checked right after the call":                                                                            "error handling patterns",
		"a variadic function is not supported in patina mode yet":                                                                         "variadic functions",
		"fallthrough is not supported in patina mode yet":                                                                                 "labels, goto and fallthrough",
		"the copy built-in is not supported in patina mode yet":                                                                           "built-ins",
		"converting an integer to a string is not supported in patina mode yet":                                                           "strings and formatting",
		"a shift by a non-constant count is not supported in patina mode yet":                                                             "shifts by a variable count",
		"func init is not supported in patina mode yet":                                                                                   "functions without a body (assembly)",
		"this expression statement is not supported in patina mode yet":                                                                   "statement forms",
	} {
		if got := Feature(msg); got != want {
			t.Errorf("Feature(%q) = %q, want %q", msg, got, want)
		}
	}
}

func TestGenerated(t *testing.T) {
	if !Generated([]byte("// Code generated by stringer. DO NOT EDIT.\n\npackage x\n")) {
		t.Error("generated file not recognised")
	}
	if Generated([]byte("package x\n\n// Code generated by stringer. DO NOT EDIT.\n")) {
		t.Error("a marker after the package clause does not count")
	}
}

const src = `package main

import "fmt"

var counter int

type plain struct{ n int }

type withMap struct{ m map[float64]int }

type gen[P any] struct{ v P }

type gen2[P, Q any] struct {
	p P
	q Q
}

// Instantiated, so each instance is a type of its own with its methods
// written out (RFC 0022, step 2), measured as such; a generic type nothing
// instantiates gives no Rust.
var (
	_ gen[int]
	_ gen2[int, string]
)

func ok(a int) int { return a + 1 }

func usesMap() int {
	m := map[string]int{}
	return len(m)
}

func usesBadType(w withMap) int { return 1 }

func callsBad() int { return usesMap() }

func usesVar() int { return counter }

func (p plain) Get() int { return p.n }

func (p *withMap) Size() int { return 0 }

func callsMethod(p plain) int { return p.Get() }

func callsBadMethod(w *withMap) int { return w.Size() }

func (g gen[P]) Val() P { return g.v }

func (g gen2[P, Q]) First() P { return g.p }

func (p (plain)) Paren() int { return 0 }

func prints() { fmt.Println("hi") }
`

func measure(t *testing.T, source string) Package {
	t.Helper()
	pkg, err := load.Source("/m", "a.go", source, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	return Measure(pkg, "example.com/m", "example.com/m", subset.Check(pkg))
}

// TestMeasureLibraryGenerics checks the methods of a library's exported
// generic types, which stay generic (RFC 0022, decision 6) and are
// refused, named after their types.
func TestMeasureLibraryGenerics(t *testing.T) {
	p := measure(t, "package lib\n\ntype G[T any] struct{ v T }\n\nfunc (g G[T]) V() T { return g.v }\n\ntype H[A, B any] struct{}\n\nfunc (h *H[A, B]) W() {}\n")
	got := map[string]Func{}
	for _, f := range p.Funcs {
		got[f.Name] = f
	}
	for _, name := range []string{"G.V", "H.W"} {
		if f, ok := got[name]; !ok || f.Accepted || !strings.Contains(strings.Join(f.Features, ","), "generics") {
			t.Errorf("%s: %+v (in %v)", name, f, p.Funcs)
		}
	}
}

func TestMeasure(t *testing.T) {
	p := measure(t, src)
	got := map[string]Func{}
	for _, f := range p.Funcs {
		got[f.Name] = f
	}
	for name, want := range map[string]struct {
		ok       bool
		features string
	}{
		"ok":                    {true, ""},
		"usesMap":               {true, ""}, // RFC 0019
		"usesBadType":           {false, "maps"},
		"callsBad":              {true, ""},
		"usesVar":               {true, ""}, // RFC 0010
		"plain.Get":             {true, ""},
		"withMap.Size":          {false, "maps"},
		"callsMethod":           {true, ""},
		"callsBadMethod":        {false, "maps"},
		"gen_int.Val":           {true, ""},
		"gen2_int_string.First": {true, ""},
		"Paren":                 {true, ""},
		"prints":                {true, ""},
	} {
		f, ok := got[name]
		if !ok {
			t.Errorf("no function %s in %v", name, p.Funcs)
			continue
		}
		if f.Accepted != want.ok || !strings.Contains(strings.Join(f.Features, ","), want.features) {
			t.Errorf("%s: accepted %t features %v, want %t %q", name, f.Accepted, f.Features, want.ok, want.features)
		}
	}
	if got["ok"].Lines != 1 || got["usesMap"].Lines != 4 || got["ok"].File != "a.go" {
		t.Errorf("lines or file: %+v %+v", got["ok"], got["usesMap"])
	}
	if p.Accepted || p.Files != 1 || p.FilesOK != 0 || p.Generated != 0 {
		t.Errorf("package %+v", p)
	}
}

func TestMeasureAcceptedAndGenerated(t *testing.T) {
	p := measure(t, "package lib\n\nfunc a() int { return 1 }\n")
	if !p.Accepted || p.FilesOK != 1 || len(p.Funcs) != 1 || !p.Funcs[0].Accepted {
		t.Errorf("clean package %+v", p)
	}
	pkg, err := load.Source("/m", "a.go", "// Code generated by x. DO NOT EDIT.\n\npackage lib\n\nfunc a() int { return 1 }\n", "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	g := Measure(pkg, "m", "m", nil)
	if g.Generated != 1 || g.Files != 0 || len(g.Funcs) != 0 {
		t.Errorf("generated package %+v", g)
	}
}

func TestMeasureFileLevelAndUnclassified(t *testing.T) {
	pkg, err := load.Source("/m", "a.go", "package lib\n\nimport \"sync\"\n\nvar _ sync.Mutex\n\nfunc a() int { return 1 }\n", "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pos := pkg.Fset.Position(pkg.Files[0].Imports[0].Pos())
	diags := []diag.Diagnostic{
		{Pos: pos, Msg: "package sync is not supported in patina mode yet"},
		{Pos: pos, Msg: "something new"},
	}
	p := Measure(pkg, "m", "m", diags)
	if p.Accepted || p.FilesOK != 0 || p.Unclassified["something new"] != 1 || !p.Funcs[0].Accepted {
		t.Errorf("file-level diagnostics: %+v", p)
	}
	_ = ast.File{}
	_ = token.NoPos
}

func pkgs() []Package {
	f := func(ok bool, lines int, feats ...string) Func {
		return Func{Name: "f", Lines: lines, Accepted: ok, Features: feats}
	}
	return []Package{
		{Path: "a", Module: "std", Files: 2, FilesOK: 1, Accepted: false, Funcs: []Func{f(true, 3), f(false, 5, "maps"), f(false, 2, "maps", "defer")}},
		{Path: "b", Module: "std", Files: 1, FilesOK: 1, Accepted: true, Funcs: []Func{f(true, 4)}},
		{Path: "c", Module: "x.org/m", Files: 1, Accepted: false, Funcs: []Func{f(false, 7, "defer"), f(false, 1, "generics", "maps")}},
		{Path: "d", Module: "y.org/n", Files: 1, Accepted: false, Funcs: []Func{f(false, 1, "generics", "interfaces")}},
		{Path: "e", Module: "y.org/n", Files: 1, Accepted: false, Funcs: []Func{{Name: "u", Lines: 9, Excluded: true, Features: []string{Excluded}}}},
	}
}

func TestSummarize(t *testing.T) {
	s := Summarize(pkgs(), 200, 1)
	a := s.All
	if a.Excluded != 1 || a.Packages != 5 || a.Functions.Num != 2 || a.Functions.Den != 7 || a.Lines.Num != 7 || a.Lines.Den != 23 {
		t.Errorf("all: %+v", a)
	}
	if a.Files.Num != 2 || a.Files.Den != 6 || a.PackagesWhole.Num != 1 {
		t.Errorf("files or packages: %+v %+v", a.Files, a.PackagesWhole)
	}
	if !(a.Functions.Low <= a.Functions.Value && a.Functions.Value <= a.Functions.High) {
		t.Errorf("interval %+v", a.Functions)
	}
	if a.Reasons[0].Feature != "maps" || a.Reasons[0].In != 3 || a.Reasons[0].Only != 1 {
		t.Errorf("reasons %+v", a.Reasons)
	}
	// defer alone unlocks one, maps alone one; ties keep the most-needed
	// first, so maps, then defer, then generics (none alone), then
	// interfaces.
	var order []string
	for _, st := range a.Roadmap {
		order = append(order, st.Feature)
	}
	if strings.Join(order, ",") != "maps,defer,generics,interfaces" || a.Roadmap[len(a.Roadmap)-1].Rate != 1 {
		t.Errorf("roadmap %+v", a.Roadmap)
	}
	if s.Std.Packages != 2 || s.ThirdParty.Packages != 3 || s.Modules["std"] != 0.5 {
		t.Errorf("groups %+v %+v %v", s.Std, s.ThirdParty, s.Modules)
	}
	if !(a.LeaveOneOutLow <= a.Functions.Value && a.Functions.Value <= a.LeaveOneOutHigh) || a.LeaveOneOutLow == a.LeaveOneOutHigh {
		t.Errorf("leave one out %v %v", a.LeaveOneOutLow, a.LeaveOneOutHigh)
	}
	// One module only: leave-one-out is the value itself.
	if g := s.Std; g.LeaveOneOutLow != g.Functions.Value || g.LeaveOneOutHigh != g.Functions.Value {
		t.Errorf("std leave one out %+v", g)
	}
}

func TestSummarizeEdges(t *testing.T) {
	s := Summarize(nil, 10, 1)
	if s.All.Functions.Value != 0 || s.All.Functions.Low != 0 || len(s.All.Roadmap) != 0 {
		t.Errorf("empty %+v", s.All)
	}
	if r := Summarize(pkgs(), 0, 1).All.Functions; r.Low != 0 || r.High != 0 || r.Den != 7 {
		t.Errorf("no bootstrap draws: %+v", r)
	}
	odd := []Package{{Path: "z", Module: "std", Funcs: []Func{{Name: "f", Accepted: false}}}}
	if r := Summarize(odd, 10, 1).All.Roadmap; len(r) != 0 {
		t.Errorf("a rejected function without features: roadmap %+v", r)
	}
}

func TestOrigin(t *testing.T) {
	for _, tc := range []struct{ msg, module, want string }{
		{"type example.com/m/sub.T is not supported in patina mode yet", "example.com/m", "same module"},
		{"type *example.com/m.T is not supported in patina mode yet", "example.com/m", "same module"},
		{"type []strings.Builder is not supported in patina mode yet", "example.com/m", "standard library"},
		{"type time.Duration is not supported in patina mode yet", "std", "standard library"},
		{"type google.golang.org/grpc/metadata.MD is not supported in patina mode yet", "example.com/m", "other modules"},
		{"type example.com/mother.T is not supported in patina mode yet", "example.com/m", "other modules"},
		{"type Timestamp: a struct type from another package is not supported in patina mode yet", "example.com/m", "unknown"},
	} {
		if got := origin(tc.msg, tc.module); got != tc.want {
			t.Errorf("origin(%q, %q) = %q, want %q", tc.msg, tc.module, got, tc.want)
		}
	}
}

func TestMessages(t *testing.T) {
	foreign := "type math/big.Int is not supported in patina mode yet"
	pkgs := []Package{
		{Module: "a.org/m", Messages: map[string]int{foreign: 2, "a map type is not supported in patina mode yet": 1}},
		{Module: "b.org/n", Messages: map[string]int{foreign: 1, "a map type is not supported in patina mode yet": 3, "range over a map (M) is not supported in patina mode yet": 3, "range over a map (N) is not supported in patina mode yet": 3}},
	}
	top, origins := messages(pkgs)
	if got := top["maps"]; len(got) != 3 || got[0].Count != 4 || got[1].Message != "range over a map (M) is not supported in patina mode yet" {
		t.Errorf("top maps = %v", got)
	}
	if got := top["types from other packages"]; len(got) != 1 || got[0].Count != 3 {
		t.Errorf("top foreign = %v", got)
	}
	if origins["standard library"] != 3 {
		t.Errorf("origins = %v", origins)
	}
	many := map[string]int{}
	for i := range topPerFeature + 5 {
		many[fmt.Sprintf("a map type %d is not supported in patina mode yet", i)] = i
	}
	if top, _ := messages([]Package{{Messages: many}}); len(top["maps"]) != topPerFeature {
		t.Errorf("kept %d messages", len(top["maps"]))
	}
	s := Summarize(pkgs, 1, 1)
	if s.ForeignTypes["standard library"] != 3 || len(s.TopMessages["maps"]) != 3 {
		t.Errorf("Summarize: %v %v", s.ForeignTypes, s.TopMessages)
	}
}

// twoPackages type-checks package b and then package a, which imports b
// and c, from source, as the measurement sees a program's packages.
func twoPackages(t *testing.T, bSrc, cSrc, aSrc string) (a, b *load.Package) {
	t.Helper()
	fset := token.NewFileSet()
	checked := map[string]*types.Package{}
	one := func(path, src string) *load.Package {
		f, err := parser.ParseFile(fset, path+".go", src, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}}
		conf := types.Config{Importer: importerFunc(func(p string) (*types.Package, error) { return checked[p], nil })}
		tp, err := conf.Check(path, fset, []*ast.File{f}, info)
		if err != nil {
			t.Fatal(err)
		}
		checked[path] = tp
		pkg := &load.Package{Name: tp.Name(), Fset: fset, Files: []*ast.File{f}, Types: tp, Info: info, Src: map[string][]byte{path + ".go": []byte(src)}}
		pkg.Local = map[*types.Package]bool{tp: true}
		for _, imp := range tp.Imports() {
			pkg.Local[imp] = true
		}
		return pkg
	}
	b = one("example.com/b", bSrc)
	one("example.com/c", cSrc)
	a = one("example.com/a", aSrc)
	return a, b
}

type importerFunc func(string) (*types.Package, error)

func (f importerFunc) Import(p string) (*types.Package, error) { return f(p) }

func TestResolve(t *testing.T) {
	a, b := twoPackages(t,
		"package b\n\ntype T int\n\nfunc (t T) M() int { return 1 }\n\nfunc G() int { return 1 }\n\nfunc Bad() int { return 2 }\n\nvar V = 1\n\ntype S struct{ F int }\n",
		"package c\n\nfunc X() int { return 3 }\n",
		"package a\n\nimport (\n\t\"example.com/b\"\n\t\"example.com/c\"\n)\n\nfunc F() int { return b.G() + b.T(1).M() + b.S{}.F }\n\nfunc H() int { return b.Bad() }\n\nfunc U() int { return c.X() }\n\nfunc W() int { return b.V }\n")
	bad := diag.Diagnostic{Pos: b.Fset.Position(b.Files[0].Decls[3].Pos()), Msg: "a map type is not supported in patina mode yet"}
	pkgs := []Package{
		Measure(b, "example.com/b", "example.com/m", []diag.Diagnostic{bad}),
		Measure(a, "example.com/a", "example.com/m", nil),
	}
	Resolve(pkgs)
	got := map[string]string{}
	for _, p := range pkgs {
		for _, f := range p.Funcs {
			got[p.Path+"."+f.Name] = fmt.Sprint(f.Accepted, f.Features)
		}
	}
	for name, want := range map[string]string{
		"example.com/a.F":   "true []",
		"example.com/a.H":   "false [maps]",
		"example.com/a.U":   "false [" + Outside + "]",
		"example.com/a.W":   "true []",
		"example.com/b.Bad": "false [maps]",
		"example.com/b.T.M": "true []",
	} {
		if got[name] != want {
			t.Errorf("%s = %s, want %s", name, got[name], want)
		}
	}
	if pkgs[0].Accepted || pkgs[1].Accepted {
		t.Errorf("packages accepted: %v %v", pkgs[0].Accepted, pkgs[1].Accepted)
	}
}

// TestExclusionScope checks that reflect or unsafe excludes a function only
// when it, or code of its own package, uses them: through another package,
// of its module or not, it is a feature to implement, ViaDeps.
func TestExclusionScope(t *testing.T) {
	for _, tc := range []struct {
		bModule  string
		excluded bool
	}{
		{"std", false},
		{"example.com/m", false},
	} {
		a, b := twoPackages(t,
			"package b\n\nfunc R() int { return 1 }\n",
			"package c\n",
			"package a\n\nimport \"example.com/b\"\n\nfunc F() int { return b.R() }\n")
		uses := diag.Diagnostic{Pos: b.Fset.Position(b.Files[0].Decls[0].Pos()), Msg: "reflect.ValueOf is not supported in patina mode yet"}
		pkgs := []Package{
			Measure(b, "example.com/b", tc.bModule, []diag.Diagnostic{uses}),
			Measure(a, "example.com/a", "example.com/m", nil),
		}
		Resolve(pkgs)
		f := pkgs[1].Funcs[0]
		if f.Excluded != tc.excluded || f.Accepted {
			t.Errorf("b in %s: a.F excluded %v, accepted %v, features %v", tc.bModule, f.Excluded, f.Accepted, f.Features)
		}
		if !tc.excluded && (len(f.Features) != 1 || f.Features[0] != ViaDeps) {
			t.Errorf("b in std: a.F features %v", f.Features)
		}
		s := Summarize(pkgs, 1, 1)
		wantVia := 0
		if !tc.excluded {
			wantVia = 1
		}
		if s.ThirdParty.ViaDeps != wantVia {
			t.Errorf("b in %s: via dependencies %d, want %d", tc.bModule, s.ThirdParty.ViaDeps, wantVia)
		}
	}
}

// TestExclusionSamePackage checks that a function reaching reflect through
// its own package is excluded.
func TestAssembly(t *testing.T) {
	a, b := twoPackages(t,
		"package b\n\nfunc Sqrt(x float64) float64\n\nfunc Abs(x float64) float64\n\nfunc Both(x float64) float64 { return Sqrt(x) + Abs(x) }\n",
		"package c\n",
		"package a\n\nimport \"example.com/b\"\n\nfunc F() float64 { return b.Sqrt(2) }\n\nfunc G() float64 { return b.Both(2) }\n\nfunc H() float64 { return b.Sqrt(1) }\n")
	asm := func(n int) diag.Diagnostic {
		fd := b.Files[0].Decls[n].(*ast.FuncDecl)
		return diag.Diagnostic{Pos: b.Fset.Position(fd.Pos()), Msg: "a function declared without a body (assembly): example.com/b." + fd.Name.Name + " is not supported in patina mode yet"}
	}
	if Feature(asm(0).Msg) != Assembly || Feature("a function declared without a body (assembly): runtime.chansend is not supported in patina mode yet") != Assembly {
		t.Error("Feature of the assembly message")
	}
	hMap := diag.Diagnostic{Pos: a.Fset.Position(a.Files[0].Decls[3].Pos()), Msg: "a map type is not supported in patina mode yet"}
	pkgs := []Package{
		Measure(b, "example.com/b", "std", []diag.Diagnostic{asm(0), asm(1)}),
		Measure(a, "example.com/a", "example.com/m", []diag.Diagnostic{hMap}),
	}
	Resolve(pkgs)
	got := fmt.Sprint(Summarize(pkgs, 1, 1).AssemblyNeeded)
	// Sqrt: itself, Both, F, G and H reach it; itself and F have nothing
	// else in the way (H also has a map). Abs: itself, Both and G.
	if want := "[{example.com/b.Sqrt 5 2} {example.com/b.Abs 3 1}]"; got != want {
		t.Errorf("AssemblyNeeded = %s, want %s", got, want)
	}
	many := []Package{{}}
	for i := range assemblyTop + 3 {
		many[0].Funcs = append(many[0].Funcs, Func{Assembly: []string{fmt.Sprint(i)}})
	}
	if n := len(assemblyNeeded(many)); n != assemblyTop {
		t.Errorf("kept %d", n)
	}
}

func TestExclusionSamePackage(t *testing.T) {
	a, _ := twoPackages(t, "package b\n", "package c\n",
		"package a\n\nfunc R() int { return 1 }\n\nfunc F() int { return R() }\n")
	uses := diag.Diagnostic{Pos: a.Fset.Position(a.Files[0].Decls[0].Pos()), Msg: "reflect.ValueOf is not supported in patina mode yet"}
	pkgs := []Package{Measure(a, "example.com/a", "example.com/m", []diag.Diagnostic{uses})}
	Resolve(pkgs)
	for _, f := range pkgs[0].Funcs {
		if !f.Excluded {
			t.Errorf("%s is not excluded: %v", f.Name, f.Features)
		}
	}
	if s := Summarize(pkgs, 1, 1); s.ThirdParty.Excluded != 2 || s.ThirdParty.ViaDeps != 0 {
		t.Errorf("excluded %d, via dependencies %d", s.ThirdParty.Excluded, s.ThirdParty.ViaDeps)
	}
}

func TestProvidedPackages(t *testing.T) {
	for msg, want := range map[string]string{
		"sync.WaitGroup is not supported in patina mode yet":                         "provided package: sync",
		"internal/bytealg.IndexByteString is not supported in patina mode yet":       "provided package: internal/bytealg",
		"printing a value of type time.Duration is not supported in patina mode yet": "provided package: time",
		"type *sync.Mutex is not supported in patina mode yet":                       "provided package: sync",
		"strconv.Itoa is not supported in patina mode yet":                           "standard library (calls and variables)",
	} {
		if got := Feature(msg); got != want {
			t.Errorf("Feature(%q) = %q, want %q", msg, got, want)
		}
	}
	pkgs := []Package{
		{Module: "std", Provided: true, Funcs: []Func{{Name: "Lock", Features: []string{Assembly}, Assembly: []string{"sync.x"}}, {Name: "Unlock", Accepted: true}}},
		{Module: "std", Funcs: []Func{{Name: "Itoa", Accepted: true}}},
	}
	s := Summarize(pkgs, 1, 1)
	if s.Std.Provided != 2 || s.Std.Functions.Den != 1 || len(s.Std.Reasons) != 0 || len(s.AssemblyNeeded) != 0 {
		t.Errorf("provided %d, functions %v, reasons %v, assembly %v", s.Std.Provided, s.Std.Functions, s.Std.Reasons, s.AssemblyNeeded)
	}
}
