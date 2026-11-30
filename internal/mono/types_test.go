package mono

import (
	"strings"
	"testing"
)

// TestTypes checks generic types (step 2): each instance a type of its
// own with its methods, Go's name for it, instances inside instances
// (also as a type argument inside another, renamed once), aliases, and a
// type declared with others.
func TestTypes(t *testing.T) {
	src := `package main

import "time"

type (
	Plain int
	Box[T any] struct{ V T }
)

type Pair[K comparable, V any] struct {
	Key K
	Val V
}

func (p Pair[K, V]) Swap() Pair[K, V] { return p }

func (b *Box[T]) Set(v T) { b.V = v }

type Vec[T any] = []T

type Fn[T any] func(T) T

func Id[T any](x T) T { return x }

// Wrap uses generic types and an alias in terms of its own T.
func Wrap[T any](x T) Vec[Box[T]] {
	var p Pair[int, Box[T]]
	_ = p
	var m map[string]*Box[[]T]
	_ = m
	_ = Id[Vec[T]](nil)
	return Vec[Box[T]]{{x}}
}

func main() {
	_ = Box[Pair[string, int]]{}
	_ = Wrap(1)
	_ = Box[func(int, string)]{}
	_ = Box[Fn[int]]{}
	_ = Box[map[string]int]{}
	_ = Box[time.Duration]{}
	_ = Id[Vec[bool]](nil)
	var _ Plain
}
`
	exp := expand(t, map[string]string{"main.go": src}, false)
	got := names(exp)
	for _, s := range []string{"Box[Pair[string, int]]=Box_Pair_string_int", "Pair[string, int]=Pair_string_int", "Pair[string, int].Swap=Swap", "Box[Pair[string, int]].Set=Set", "Wrap[int]=Wrap_int", "Vec[Box[int]]=Vec_Box_int", "Pair[int, Box[int]]=Pair_int_Box_int", "Box[[]int]=Box_slice_int", "Box[func(int, string)]=Box_func", "Fn[int]=Fn_int", "Id[Vec[int]]=Id_slice_int", "Id[Vec[bool]]=Id_slice_bool"} {
		if !strings.Contains(got, s) {
			t.Errorf("names do not contain %s:\n%s", s, got)
		}
	}
	gonames := map[string]string{}
	for _, n := range exp.TypeNames {
		gonames[n.Name] = n.Go
	}
	for name, want := range map[string]string{
		"Box_Pair_string_int": "main.Box[main.Pair[string,int]]",
		"Pair_int_Box_int":    "main.Pair[int,main.Box[int]]",
		"Box_func":            "main.Box[func(int, string)]",
		"Box_map_string_int":  "main.Box[map[string]int]",
		"Box_time_Duration":   "main.Box[time.Duration]",
	} {
		if gonames[name] != want {
			t.Errorf("Go's name for %s = %q, want %q", name, gonames[name], want)
		}
	}
	if _, ok := gonames["Vec_Box_int"]; ok {
		t.Error("an alias's instance has a Go name: Go prints the type it stands for")
	}
	inst := string(exp.Srcs[exp.File])
	for _, s := range []string{"type Vec_Box_int/*line", "= []Box_int", "var m map[string]*Box_slice_int", "func (b *Box_Pair_string_int/*line"} {
		if !strings.Contains(inst, s) {
			t.Errorf("the instances file does not contain %q:\n%s", s, inst)
		}
	}
	main := string(exp.Srcs["/p/main.go"])
	if !strings.Contains(main, "Plain int") || strings.Contains(main, "Box[T any]") || !strings.Contains(main, "_ = Box_Pair_string_int/*line /p/main.go:36:28*/{}") {
		t.Errorf("main.go:\n%s", main)
	}
}

// TestTypeStrings checks the types written where a type parameter was:
// struct fields, embedded and tagged, signatures, channels and arrays,
// each with the package's generic types renamed.
func TestTypeStrings(t *testing.T) {
	src := "package main\n\ntype Box[T any] struct{ V T }\n\nfunc Id[T any](x T) T { var y T = x; return y }\n\nfunc main() {\n" +
		"\t_ = Id(struct {\n\t\tBox[int]\n\t\tN int `json:\"n\"`\n\t}{})\n" +
		"\t_ = Id[func(...Box[int]) (int, error)](nil)\n" +
		"\t_ = Id[func(int) Box[int]](nil)\n" +
		"\t_ = Id[func()](nil)\n" +
		"\t_ = Id[chan<- int](nil)\n" +
		"\t_ = Id[chan (<-chan int)](nil)\n" +
		"\t_ = Id([2]Box[int]{})\n" +
		"}\n"
	exp := expand(t, map[string]string{"main.go": src}, false)
	inst := string(exp.Srcs[exp.File])
	for _, s := range []string{"var y struct{Box_int; N int \"json:\\\"n\\\"\"}", "var y (func(...Box_int) (int, error))", "var y (func(int) Box_int)", "var y (func())", "var y (chan<- int)", "var y (chan (<-chan int))", "var y [2]Box_int"} {
		if !strings.Contains(inst, s) {
			t.Errorf("the instances file does not contain %q:\n%s", s, inst)
		}
	}
}

// TestLibraryTypes checks that a library keeps its exported generic types
// with their methods (decision 6), and the generic types they use.
func TestLibraryTypes(t *testing.T) {
	src := `package lib

type List[T any] struct{ head *node[T] }

func (l *List[T]) Len() int { return 0 }

type node[T any] struct{ v T }

type cell[T any] struct{ v T }

func Cells() cell[int] { return cell[int]{} }
`
	exp := expand(t, map[string]string{"lib.go": src}, true)
	got := string(exp.Srcs["/p/lib.go"])
	for _, kept := range []string{"type List[T any]", "func (l *List[T]) Len()", "type node[T any]", "func Cells() cell_int"} {
		if !strings.Contains(got, kept) {
			t.Errorf("lib.go lost %q:\n%s", kept, got)
		}
	}
	if strings.Contains(got, "type cell[T any]") || names(exp) != "cell[int]=cell_int" {
		t.Errorf("lib.go:\n%s\nnames: %s", got, names(exp))
	}
}
