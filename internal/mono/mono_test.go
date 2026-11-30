package mono

import (
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"sort"
	"strings"
	"testing"
)

// checked parses and type-checks files (name to source) as one package in
// directory /p.
func checked(t *testing.T, files map[string]string) (*token.FileSet, []*ast.File, *types.Info, *types.Package, map[string][]byte) {
	t.Helper()
	fset := token.NewFileSet()
	srcs := map[string][]byte{}
	var names []string
	for n, src := range files {
		names = append(names, n)
		srcs["/p/"+n] = []byte(src)
	}
	sort.Strings(names)
	var fs []*ast.File
	for _, n := range names {
		f, err := parser.ParseFile(fset, "/p/"+n, srcs["/p/"+n], parser.ParseComments|parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}
		fs = append(fs, f)
	}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Instances: map[*ast.Ident]types.Instance{}}
	conf := types.Config{Importer: importer.Default()}
	pkg, err := conf.Check(fs[0].Name.Name, fset, fs, info)
	if err != nil {
		t.Fatal(err)
	}
	return fset, fs, info, pkg, srcs
}

// expand expands files and type-checks the expansion again.
func expand(t *testing.T, files map[string]string, library bool) *Expansion {
	t.Helper()
	fset, fs, info, pkg, srcs := checked(t, files)
	exp, refusals := Expand(fset, fs, info, pkg, srcs, library)
	if len(refusals) > 0 {
		t.Fatalf("refused: %v", refusals)
	}
	if exp == nil {
		return nil
	}
	again := map[string]string{}
	for name, src := range exp.Srcs {
		again[strings.TrimPrefix(name, "/p/")] = string(src)
	}
	checked(t, again) // the expansion type-checks
	return exp
}

func names(exp *Expansion) string {
	var out []string
	for _, in := range exp.Instances {
		out = append(out, in.Of+"="+in.Name)
	}
	return strings.Join(out, " ")
}

func TestNoGenerics(t *testing.T) {
	if exp := expand(t, map[string]string{"a.go": "package main\n\nfunc main() {}\n"}, false); exp != nil {
		t.Errorf("Expand = %v, want nil", exp)
	}
}

// TestNames checks each instance's name, from its type arguments, made
// unique, and cut past maxName with a hash.
func TestNames(t *testing.T) {
	src := `package main

import (
	"fmt"
	"slices"
	"time"
)

type Point struct{ X int }

type Box[T any] struct{ v T }

type Ints = []int

func Id[T any](x T) T { return x }

func Pair[K comparable, V any](k K, v V) V { return v }

func Id_int() {}

func main() {
	var s fmt.Stringer
	var c chan int
	_ = Id(1)
	_ = Id[*Point](nil)
	_ = Id(map[string]int{})
	_ = Id(c)
	_ = Id([2]bool{})
	_ = Id(func() {})
	_ = Id(struct{}{})
	_ = Id(s)
	_ = Id[any](nil)
	_ = Id(time.Second)
	_ = Id(Box[int]{})
	_ = Id(Ints{})
	_ = Pair[string, []int]("a", nil)
	_ = Id(map[string]map[string]map[string]map[string]map[string]map[string]int{})
	_ = Id_int
	_ = Id(2)
	_ = Id[interface{ M() }](nil)
	_ = slices.Index([]int{}, 1)
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	want := "Id[int]=Id_int_2 Id[*Point]=Id_ptr_Point Id[map[string]int]=Id_map_string_int Id[chan int]=Id_chan_int Id[[2]bool]=Id_array2_bool Id[func()]=Id_func Id[struct{}]=Id_struct Id[fmt.Stringer]=Id_fmt_Stringer Id[any]=Id_any Id[time.Duration]=Id_time_Duration Id[Box[int]]=Id_Box_int Box[int]=Box_int Id[Ints]=Id_slice_int Pair[string, []int]=Pair_string_slice_int Id[map[string]map[string]map[string]map[string]map[string]map[string]int]=Id_map_string_map_string_map_string_map_string_map__"
	if got := names(exp); !strings.HasPrefix(got, want) {
		t.Errorf("names =\n%s\nwant a prefix\n%s", got, want)
	}
	last := exp.Instances[14].Name
	if len(last) != maxName {
		t.Errorf("a long name is %q, %d bytes; want %d", last, len(last), maxName)
	}
	inst := string(exp.Srcs[exp.File])
	for _, s := range []string{"import \"fmt\"", "import \"time\"", "// Id[int], written out (RFC 0022).\n//line /p/main.go:15:1\nfunc Id_int_2/*line /p/main.go:15:15*/(x int/*line /p/main.go:15:19*/) int"} {
		if !strings.Contains(inst, s) {
			t.Errorf("the instances file does not contain %q:\n%s", s, inst)
		}
	}
}

// TestNested checks instances made inside instances, each type argument
// written in terms of the outer instance's, and the types that need
// parentheses where a type parameter was.
func TestNested(t *testing.T) {
	src := `package main

type Box[T any] struct{ v T }

func Id[T any](x T) T { return x }

func Two[A, B any](a A, b B) {}

func Wrap[T any](x T) {
	_ = Id[[]T](nil)
	_ = Id[*T](nil)
	_ = Id(map[int]T{})
	_ = Id[chan T](nil)
	_ = Id[[3]T]([3]T{})
	_ = Id[func(T) T](nil)
	_ = Id(struct{ f T }{})
	_ = Id(Box[T]{})
	_ = Id[T](T(x))
	Two[T, int](x, 1)
	var y T = x
	_ = y
}

func main() {
	Wrap[*int](nil)
	Wrap(func() {})
	Wrap(make(chan int))
	Wrap(make(<-chan int))
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	got := names(exp)
	for _, s := range []string{"Wrap[*int]=Wrap_ptr_int", "Id[[]*int]=Id_slice_ptr_int", "Id[**int]=Id_ptr_ptr_int", "Id[map[int]*int]=Id_map_int_ptr_int", "Id[chan *int]=Id_chan_ptr_int", "Id[[3]*int]=Id_array3_ptr_int", "Id[func(*int) *int]=Id_func", "Id[struct{f *int}]=Id_struct", "Id[Box[*int]]=Id_Box_ptr_int", "Two[*int, int]=Two_ptr_int_int", "Wrap[func()]=Wrap_func", "Wrap[chan int]=Wrap_chan_int", "Wrap[<-chan int]=Wrap_chan_int_2"} {
		if !strings.Contains(got, s) {
			t.Errorf("names do not contain %s:\n%s", s, got)
		}
	}
	inst := string(exp.Srcs[exp.File])
	for _, s := range []string{"var y (*int)", "var y (func())", "var y (<-chan int)"} {
		if !strings.Contains(inst, s) {
			t.Errorf("the instances file does not contain %q", s)
		}
	}
}

// TestIdentities checks that a constant converted to a type parameter is
// an identity call, one function per type parameter and type.
func TestIdentities(t *testing.T) {
	src := `package main

func A[T ~int8 | ~int](x T) T { return x + T(100) }

func B[T ~int8](x T) T { return T(1) * x }

func main() {
	_ = A[int8](1)
	_ = B[int8](1)
	_ = A(2)
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	inst := string(exp.Srcs[exp.File])
	if strings.Count(inst, "func t_int8(x int8) int8 { return x }") != 1 || !strings.Contains(inst, "func t_int(x int) int { return x }") || !strings.Contains(inst, "x + t_int8/*line /p/main.go:3:45*/(100)") {
		t.Errorf("the instances file:\n%s", inst)
	}
	if !exp.Identities["t_int8"] || !exp.Identities["t_int"] || len(exp.Identities) != 2 {
		t.Errorf("Identities = %v", exp.Identities)
	}
}

// TestBlanked checks what is blanked out where it was: generic functions
// and types nothing instantiates, their methods, constraints only they
// use (also through another), and the imports only they use.
func TestBlanked(t *testing.T) {
	a := `package main

import (
	"cmp"
	"fmt"
	str "strings"
)

import "errors"

type Integer interface{ ~int | ~int64 }

type Number interface{ Integer | ~float64 }

type Kept interface{ ~int }

type List[T Kept] struct{ v T }

func (l *List[T]) Get() T { return l.v }

func Upper[T ~string](x T) string { return str.ToUpper(string(x)) }

type Unused[T any] struct{ v T }

func (u Unused[T]) Get() T { return u.v }

func Max[T cmp.Ordered](a, b T) T {
	if a > b {
		return a
	}
	return b
}

func Sum[T Number](xs []T) T {
	var s T
	for _, x := range xs {
		s += x
	}
	_ = str.ToUpper
	_ = errors.New
	return s
}

var _ List[int]

func main() { fmt.Println(Max(1, 2), Upper("a")) }
`
	b := `package main

func Never[T any](x T) T { return x }
`
	exp := expand(t, map[string]string{"a.go": a, "b.go": b, "c.go": "package main\n\nvar z = 1\n"}, false)
	inst := string(exp.Srcs[exp.File])
	for _, want := range []string{"import str \"strings\"", "type List_int/*line", "func (l *List_int/*line"} {
		if !strings.Contains(inst, want) {
			t.Errorf("the instances file does not contain %q:\n%s", want, inst)
		}
	}
	got := string(exp.Srcs["/p/a.go"])
	for _, gone := range []string{"\"cmp\"", "str \"strings\"", "\"errors\"", "type Integer", "type Number", "type Unused", "func (u Unused", "func Max", "func Sum", "type Kept", "type List", "func (l *List[T]) Get()"} {
		if strings.Contains(got, gone) {
			t.Errorf("a.go still has %s:\n%s", gone, got)
		}
	}
	for _, kept := range []string{"\"fmt\"", "Max_int/*line /p/a.go:46:30*/(1, 2)", "var _ List_int/*line"} {
		if !strings.Contains(got, kept) {
			t.Errorf("a.go lost %s:\n%s", kept, got)
		}
	}
	if strings.Count(got, "\n") != strings.Count(a, "\n") {
		t.Error("blanking changed the lines of a.go")
	}
	if strings.Contains(string(exp.Srcs["/p/b.go"]), "Never") {
		t.Error("b.go still has Never")
	}
}

// TestLibrary checks that a library keeps its exported generic functions
// (decision 6) and the generic functions they use, while still writing
// out the instances its own code uses.
func TestLibrary(t *testing.T) {
	src := `package lib

func Map[T any](xs []T) []T { return keep(xs) }

func keep[T any](xs []T) []T { return xs }

func Ints() []int { return keep([]int{1}) }
`
	exp := expand(t, map[string]string{"lib.go": src}, true)
	got := string(exp.Srcs["/p/lib.go"])
	if !strings.Contains(got, "func Map[T any]") || !strings.Contains(got, "func keep[T any]") || names(exp) != "keep[int]=keep_int" {
		t.Errorf("lib.go:\n%s\nnames: %s", got, names(exp))
	}
}

// TestRefused checks the instantiations Expand refuses.
func TestRefused(t *testing.T) {
	tests := []struct{ name, src, want string }{
		{"local type", "package main\nfunc Id[T any](x T) T { return x }\nfunc main() {\n\ttype l struct{}\n\t_ = Id(l{})\n}\n", "a type argument declared inside a function, l (RFC 0022)"},
		{"inner local type", "package main\nfunc Id[T any](x T) T { return x }\nfunc W[T any](x T) { _ = Id(x) }\nfunc main() {\n\ttype l struct{}\n\tW(l{})\n}\n", "a type argument declared inside a function, l (RFC 0022)"},
		{"explicit nested refusal", "package main\nfunc Id[T any](x T) T { return x }\nfunc W[T any](x T) { type l struct{}; _ = Id[l](l{}) }\nfunc main() { W(1) }\n", "a type argument declared inside a function, l (RFC 0022)"},
		{"nested refusal", "package main\nfunc Id[T any](x T) T { return x }\nfunc W[T any](x T) { _ = Id(func() T { type l struct{}; _ = Id(l{}); return x }) }\nfunc main() { W(1) }\n", "a type argument declared inside a function, l (RFC 0022)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fset, fs, info, pkg, srcs := checked(t, map[string]string{"main.go": tt.src})
			_, refusals := Expand(fset, fs, info, pkg, srcs, false)
			if len(refusals) == 0 || refusals[0].What != tt.want {
				t.Errorf("refusals = %v, want %q", refusals, tt.want)
			}
		})
	}
}

// TestUnexportedOfAnother checks that a type argument of an unexported
// type of another package is refused: the instance could not name it.
func TestUnexportedOfAnother(t *testing.T) {
	x := &expander{tpkg: types.NewPackage("p", "p")}
	other := types.NewPackage("q", "q")
	tn := types.NewTypeName(token.NoPos, other, "hidden", nil)
	named := types.NewNamed(tn, types.Typ[types.Int], nil)
	other.Scope().Insert(tn)
	if got := x.unwritable(types.NewSlice(named)); got != "of an unexported type of another package, hidden" {
		t.Errorf("unwritable = %q", got)
	}
	alias := types.NewAlias(types.NewTypeName(token.NoPos, x.tpkg, "A", nil), types.Typ[types.Int])
	x.tpkg.Scope().Insert(alias.Obj())
	if got := x.unwritable(alias); got != "" {
		t.Errorf("unwritable(alias) = %q", got)
	}
}

// TestBudget checks the instance budget.
func TestBudget(t *testing.T) {
	var b strings.Builder
	b.WriteString("package main\nfunc Id[T any](x T) T { return x }\nfunc main() {\n")
	for i := range Budget + 1 {
		fmt.Fprintf(&b, "\t_ = Id([%d]int{})\n", i)
	}
	b.WriteString("}\n")
	fset, fs, info, pkg, srcs := checked(t, map[string]string{"main.go": b.String()})
	_, refusals := Expand(fset, fs, info, pkg, srcs, false)
	if len(refusals) != 1 || !strings.Contains(refusals[0].What, "more than 512 instances") {
		t.Errorf("refusals = %v", refusals)
	}
}
