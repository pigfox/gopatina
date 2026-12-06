package subset

import (
	"go/types"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestGoStrElements checks which containers' elements and keys are GoStrs
// (RFC 0024, the containers' second run): those a GoStr is stored in, by
// any of the ways a store is made, through any type with the same
// underlying type; and that a variable a range or a lookup defines from
// one is a GoStr, while elements only ever given valid strings stay
// Strings.
func TestGoStrElements(t *testing.T) {
	src := `package main

import "fmt"

type names []string

func main() {
	b := []byte{0xff}
	var xs names
	xs = append(xs, "a")
	ys := []string(xs)
	ys[0] = string(b)
	var arr [2]string
	p := &arr
	p[1] = string(b)
	keys := map[string]int{}
	keys[string(b)]++
	vals := map[int]string{1: string(b)}
	both := map[string]string{"k": "v"}
	plain := []int{1}
	lit := [][]string{{string(b)}}
	valid := map[string]bool{"x": true}
	for i, x := range xs {
		fmt.Println(i, x)
	}
	for k, n := range keys {
		fmt.Println(k, n)
	}
	v, ok := vals[1]
	fmt.Println(v, ok, both, plain, len(lit), valid, arr[0])
	delete(valid, "x")
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	p := GoStrs(pkg)
	want := map[string][2]bool{
		"[]string":          {true, false},
		"[2]string":         {true, false},
		"map[string]int":    {false, true},
		"map[int]string":    {true, false},
		"map[string]string": {false, false},
		"[][]string":        {false, false}, // its elements are []string, above
		"map[string]bool":   {false, false},
		"[]int":             {false, false},
	}
	for _, name := range []string{"xs", "ys", "arr", "p", "keys", "vals", "both", "lit", "valid", "plain"} {
		obj := lookupLocal(t, pkg, name)
		e, k := p.Container(obj.Type())
		w := want[types.TypeString(derefArray(obj.Type()).Underlying(), nil)]
		if e != w[0] || k != w[1] {
			t.Errorf("%s %s: Container = %v, %v, want %v, %v", name, obj.Type(), e, k, w[0], w[1])
		}
	}
	if got, want := strings.Join(goStrNames(pkg), " "), "k@26:6 v@29:2 x@23:9"; got != want {
		t.Errorf("GoStrs = %s, want %s", got, want)
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Errorf("Check: %v", ds)
	}
	for _, c := range p.Containers {
		if c.Elem && c.ElemWhy == nil || c.Key && c.KeyWhy == nil {
			t.Errorf("%s: no reason recorded", c.Type)
		}
	}
	if e, k := p.Container(types.Typ[types.Int]); e || k {
		t.Error("int is a container")
	}
}

// lookupLocal finds main's local variable name.
func lookupLocal(t *testing.T, pkg *load.Package, name string) *types.Var {
	t.Helper()
	for id, obj := range pkg.Info.Defs {
		if v, ok := obj.(*types.Var); ok && id.Name == name && !v.IsField() {
			return v
		}
	}
	t.Fatalf("no variable %s", name)
	return nil
}

// TestGoStrElementsValid checks that a container is never trusted to hold
// only ASCII: one may be made where no store is seen (strings.Split), so
// a slice of an element may cut a UTF-8 sequence.
func TestGoStrElementsValid(t *testing.T) {
	src := "package main\n\nimport (\n\t\"fmt\"\n\t\"strings\"\n)\n\nfunc main() {\n\txs := []string{\"a\"}\n\tys := strings.Split(\"é,b\", \",\")\n\tw := ys[0][:1]\n\tfmt.Println(xs, w)\n}\n"
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(goStrNames(pkg), " "); got != "w@11:2" {
		t.Errorf("GoStrs = %s, want w@11:2", got)
	}
}

// TestGoStrContainersRejected checks the uses of a GoStr container the
// second run refuses by name.
func TestGoStrContainersRejected(t *testing.T) {
	tests := []struct{ name, body, want string }{
		{"element pointer", "xs := []string{string(b)}; q := &xs[0]; _ = q", containerPtr},
		{"elements printed", "fmt.Println([]string{string(b)})", "(in an element or a map key) made an interface value"},
		{"keys printed", "fmt.Println(map[string]int{string(b): 1})", "(in an element or a map key) made an interface value"},
		{"array of structs printed", "fmt.Println([1]shelf{{xs: []string{string(b)}}})", "(in an element or a map key) made an interface value"},
		{"channel printed", "ch := make(chan []string, 1); ch <- []string{string(b)}; fmt.Println(ch)", "(in an element or a map key) made an interface value"},
		{"joined, parenthesized", "_ = strings.Join(([]string{string(b)}), \",\")", containerOut},
		{"another package's type in a struct", "type wrap struct{ s sort.StringSlice }; w := wrap{s: sort.StringSlice{string(b)}}; _ = w", containerType},
		{"another package's type in an array", "_ = [1]sort.StringSlice{{string(b)}}", containerType},
		{"elements in a struct printed", "fmt.Println(shelf{xs: []string{string(b)}})", "(in an element or a map key) made an interface value"},
		{"joined", "_ = strings.Join([]string{string(b)}, \",\")", containerOut},
		{"split", "xs := strings.Split(\"a,b\", \",\"); xs[0] = string(b)", containerOut},
		{"another package's variable", "xs := os.Args; xs[0] = string(b)", containerOut},
		{"changed global", "names = append(names, string(b))", "a package-level variable of type []string that the program changes"},
		{"go", "xs := []string{string(b)}; go keep(xs)", containerGo},
		{"defer", "xs := []string{string(b)}; defer keep(xs)", containerGo},
		{"asserted", "var x any = 1; xs := x.([]string); xs = append(xs, string(b))", containerAssert},
		{"asserted with ok", "var x any = 1; xs, _ := x.([]string); xs = append(xs, string(b))", containerAssert},
		{"type switch", "var x any = 1; switch v := x.(type) { case []string: v = append(v, string(b)); _ = v }", containerAssert},
		{"guarded", "var l locked; l.mu.Lock(); l.xs = append(l.xs, string(b)); l.mu.Unlock()", containerGuard},
		{"another package's type", "xs := sort.StringSlice{string(b)}; _ = xs", containerType},
		{"range mismatch", "for _, s := range []string{\"a\"} { s = string(b); fmt.Println(s) }", containerBind},
		{"range into an element mismatch", "var arr [1]string; arr[0] = string(b); for _, arr[0] = range []string{\"a\"} {}", containerBind},
		{"lookup mismatch", "m := map[int]string{}; v, ok := m[1]; v = string(b); _ = ok; fmt.Println(v)", containerBind},
		{"multi-value into an element", "xs := []string{string(b)}; var n int; xs[0], n = pair(); _ = n", "a multi-value call whose string result is stored where"},
		{"multi-value from another package into an element", "xs := []string{string(b)}; var ok bool; xs[0], ok = os.LookupEnv(\"X\"); _ = ok", "stored by a multi-value assignment"},
		{"map value +=", "m := map[int]string{}; m[1] += string(b)", containerMapCat},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := "package main\nimport (\n\t\"fmt\"\n\t\"os\"\n\t\"sort\"\n\t\"strings\"\n\t\"sync\"\n)\nvar _ = os.Exit\nvar _ = strings.Join\nvar _ = fmt.Sprint\nvar _ = sort.Strings\nvar names []string\ntype shelf struct{ xs []string }\ntype locked struct{ mu sync.Mutex; xs []string }\nfunc keep(xs []string) {}\nfunc pair() (string, int) { return \"\", 0 }\nfunc main() {\n\tb := []byte{0xff}\n\t_ = b\n\t" + tt.body + "\n}\n"
			got := check(t, src)
			if !strings.Contains(got, tt.want) {
				t.Errorf("diagnostics do not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

// TestGoStrContainersSupported checks uses of a GoStr container that stay
// in the package's own code: passed to its functions, methods and function
// values, converted to a type with the same underlying type, compared and
// measured; and generic code
// of the package, whose instances are its own functions and types (the
// loader makes them).
func TestGoStrContainersSupported(t *testing.T) {
	src := `package main

import "fmt"

type names []string

type stack[T any] []T

func first[T any](xs []T) T { return xs[0] }

type ring struct {
	next *ring
	xs   []string
}

func (n names) size() int { return len(n) }

func count(xs []string) int { return len(xs) }

func bpair() (string, int) { return string([]byte{0xff}), 0 }

func main() {
	b := []byte{0xff}
	xs := names{string(b)}
	r := &ring{xs: xs}
	r.next = r
	var arr, brr [1]string
	arr[0] = string(b)
	fmt.Println(xs.size(), count(xs), (count)([]string(xs)), arr == brr, len(r.next.xs))
	m := map[string]string{string(b): string(b)}
	for k, v := range m {
		fmt.Println(k, v, m[k])
	}
	delete(m, string(b))
	m[string(b)] = string(b)
	var n int
	xs[0], n = bpair()
	fmt.Println(n)
	var st stack[string]
	st = append(st, string(b))
	fmt.Println(first(st), len(st))
}
`
	if got := check(t, src); got != "" {
		t.Errorf("rejected:\n%s", got)
	}
}

// TestGoStrContainersLibrary checks that a library's users never see a
// GoStr container: its exported functions, methods, types and variables
// may not hold one, while its unexported ones may.
func TestGoStrContainersLibrary(t *testing.T) {
	src := `package lib

// List is exported.
type List []string

type list []string

// Set is exported.
type Set struct{ n int }

// Names makes names.
func Names(b []byte) []string { return []string{string(b)} }

// Add adds.
func (s *Set) Add(xs list, b []byte) { xs[0] = string(b) }

// Keep keeps.
func (l list) Keep() {}

// Len is fine: no container.
func Len(n int) int { return n }

func names(b []byte) list { return list{string(b)} }

// Shown is a variable.
var Shown []string
`
	got := check(t, src)
	for _, at := range []string{"main.go:4:6", "main.go:12:6", "main.go:15:15", "main.go:26:5"} {
		if !strings.Contains(got, "./"+at+": "+containerLib) {
			t.Errorf("no refusal at %s:\n%s", at, got)
		}
	}
	for _, at := range []string{"main.go:6:6", "main.go:18:15", "main.go:21:6", "main.go:23:6"} {
		if strings.Contains(got, "./"+at+": ") {
			t.Errorf("refused at %s:\n%s", at, got)
		}
	}
}

// TestGoStrContainersFuncValue checks that a GoStr container passed to a
// function value the package made, through an element, is not refused as
// going to another package (the subset refuses the call itself).
func TestGoStrContainersFuncValue(t *testing.T) {
	src := "package main\n\nfunc keep(xs []string) {}\n\nfunc main() {\n\tb := []byte{0xff}\n\tfs := []func([]string){keep}\n\tfs[0]([]string{string(b)})\n}\n"
	got := check(t, src)
	if strings.Contains(got, containerOut) || got == "" {
		t.Errorf("diagnostics:\n%s", got)
	}
}
