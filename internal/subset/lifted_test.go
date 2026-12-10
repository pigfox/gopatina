package subset

import (
	"go/ast"
	"go/types"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestLifted checks which variables a closure takes in and hands back
// (lifted.go), and after which of its calls each is read again.
func TestLifted(t *testing.T) {
	src := `package main

import "fmt"

func main() {
	buf := []byte{}
	n := 0
	flush := func() {
		n += len(buf)
		buf = buf[:0]
	}
	for i := 0; i < 3; i++ {
		buf = append(buf, 'a')
		flush()
	}
	flush()
	fmt.Println(n)
	k := 0
	quiet := func() { k++ }
	quiet()
	quiet()
	fmt.Println(k)
	m := 0
	bump := func() { m++ }
	bump()
	m *= 2
	bump()
	other := func() { m-- }
	other()
	m++
	other()
	bump()
	fmt.Println(m)
	z := 0
	inc := func() { z++ }
	inc()
	z++
	for i := 0; i < 2; i++ {
		inc()
	}
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Fatalf("Check: %v", ds)
	}
	vars := map[string]*types.Var{}
	for id, obj := range pkg.Info.Defs {
		if v, ok := obj.(*types.Var); ok && id.Name != "_" {
			vars[id.Name] = v
		}
	}
	names := func(vs []*types.Var) string {
		var out []string
		for _, v := range vs {
			out = append(out, v.Name())
		}
		return strings.Join(out, " ")
	}
	for f, want := range map[string]string{"flush": "buf", "quiet": "", "bump": "m", "other": "m", "inc": "z", "n": ""} {
		if got := names(Lifted(pkg, vars[f])); got != want {
			t.Errorf("Lifted(%s) = %q, want %q", f, got, want)
		}
	}
	// Each call of a closure that takes a variable in, and whether the
	// variable is read after it.
	var got []string
	ast.Inspect(pkg.Files[0], func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		id, ok := call.Fun.(*ast.Ident)
		if !ok {
			return true
		}
		v, _ := pkg.Info.Uses[id].(*types.Var)
		for _, u := range Lifted(pkg, v) {
			mark := "-"
			if ReadAfter(pkg, call, u) {
				mark = "+"
			}
			got = append(got, id.Name+mark)
		}
		return true
	})
	// flush in the loop (read again in the loop), flush after it (buf is
	// not read again); bump before m *= 2, before other (which takes m in),
	// and last (m printed); other twice (read by m++, then by bump); inc
	// before z++, and in a loop it alone uses z, whose next round takes z.
	if want := "flush+ flush- bump+ bump+ other+ other+ bump+ inc+ inc+"; strings.Join(got, " ") != want {
		t.Errorf("calls = %q, want %q", strings.Join(got, " "), want)
	}
}
