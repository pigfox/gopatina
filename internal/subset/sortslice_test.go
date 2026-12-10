package subset

import (
	"go/ast"
	"go/types"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestSortChanges checks which less functions change the slice they sort:
// through an element, a field of one, or the variable itself, and not by
// changing anything else.
func TestSortChanges(t *testing.T) {
	src := `package main

type kv struct{ n int }

func main() {
	s := []kv{{2}, {1}}
	m := 0
	p := &m
	_ = func(i, j int) bool { s[i].n = 0; return true }
	_ = func(i, j int) bool { s[i] = kv{}; return true }
	_ = func(i, j int) bool { s = nil; return true }
	_ = func(i, j int) bool { (s[i]).n++; return true }
	_ = func(i, j int) bool { *p = 1; m++; x := s[i].n; x++; return x < s[j].n }
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	var s *types.Var
	var lits []*ast.FuncLit
	ast.Inspect(pkg.Files[0], func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncLit:
			lits = append(lits, n)
		case *ast.Ident:
			if v, ok := pkg.Info.Defs[n].(*types.Var); ok && v.Name() == "s" {
				s = v
			}
		}
		return true
	})
	want := []bool{true, true, true, true, false}
	if len(lits) != len(want) {
		t.Fatalf("%d literals", len(lits))
	}
	for i, lit := range lits {
		if got := sortChanges(pkg.Info, lit, s); got != want[i] {
			t.Errorf("literal %d: sortChanges = %v, want %v", i, got, want[i])
		}
	}
}

// TestSortSliceGoStr checks that sorting a slice of a struct holding a
// string that may not be valid UTF-8 (RFC 0024) is not refused as making
// an interface value of it: sort.Slice's parameter is any, but the slice
// is sorted where it is.
func TestSortSliceGoStr(t *testing.T) {
	src := `package main

import (
	"fmt"
	"sort"
)

type kv struct {
	w string
	n int
}

func main() {
	b := []byte("pear")
	items := []kv{{string(b), 2}, {"fig", 1}}
	sort.Slice(items, func(i, j int) bool { return items[i].n < items[j].n })
	fmt.Println(items[0].n)
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Errorf("Check: %v", ds)
	}
}
