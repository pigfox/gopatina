package load

import (
	"errors"
	"go/ast"
	"go/token"
	"strings"
	"testing"
)

// TestLocalTypes checks that a type declared inside a function is moved
// out to the package with its own position, and that one that stays says
// why.
func TestLocalTypes(t *testing.T) {
	src := "package main\n\nfunc main() {\n\tconst n = 1\n\ttype kv struct {\n\t\tw string\n\t\tn int\n\t}\n\ttype (\n\t\tc float64\n\t\tbad [n]int\n\t)\n\t_ = kv{}\n\t_ = c(1)\n}\n"
	pkg, err := Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	if string(pkg.Src["/p/main.go"]) != src {
		t.Errorf("Src is not the program's own:\n%s", pkg.Src["/p/main.go"])
	}
	moved := map[string]token.Position{}
	for _, d := range pkg.Files[0].Decls {
		if gd, ok := d.(*ast.GenDecl); ok && gd.Tok == token.TYPE {
			for _, s := range gd.Specs {
				ts := s.(*ast.TypeSpec)
				moved[ts.Name.Name] = pkg.Fset.Position(ts.Pos())
				if p := pkg.Fset.Position(ts.Type.End()); ts.Name.Name == "kv" && (p.Line != 8 || p.Column != 3) {
					t.Errorf("kv's type ends at %v, want 8:3", p)
				}
			}
		}
	}
	if p := moved["kv"]; p.Filename != "/p/main.go" || p.Line != 5 || p.Column != 7 {
		t.Errorf("kv moved to %v, want main.go:5:7", p)
	}
	if p := moved["c"]; p.Line != 10 || p.Column != 3 {
		t.Errorf("c moved to %v, want main.go:10:3", p)
	}
	if _, ok := moved["bad"]; ok {
		t.Error("bad, which uses a constant of main, was moved out")
	}
	for _, c := range pkg.Files[0].Comments {
		if strings.Contains(c.Text(), "line") || strings.HasPrefix(c.List[0].Text, "/*line") {
			t.Errorf("a /*line*/ directive is left among the comments: %q", c.List[0].Text)
		}
	}
	var bad *ast.TypeSpec
	ast.Inspect(pkg.Files[0].Decls[0], func(n ast.Node) bool {
		if ts, ok := n.(*ast.TypeSpec); ok {
			bad = ts
		}
		return true
	})
	if bad == nil || bad.Name.Name != "bad" || pkg.LocalTypeReason(bad.Pos()) != " that uses n, declared inside a function too" {
		t.Errorf("the type that stays: %v, %q", bad, pkg.LocalTypeReason(bad.Pos()))
	}

	// A type that uses itself or another moved type is moved; one beside
	// a dot import of its name, or in a generic function, stays.
	src = "package main\n\nimport . \"strings\"\n\nfunc main() {\n\t_ = ToUpper\n\ttype node struct{ next *node }\n\ttype list struct{ head *node }\n\ttype Builder int\n\t_ = list{}\n\t_ = Builder(1)\n}\n"
	pkg, err = Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	gen, err := Source("/p", "main.go", "package main\n\nfunc g[T any]() {\n\ttype inG int\n\t_ = inG(1)\n}\n\nfunc main() { g[int]() }\n", "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	reasons := map[string]bool{}
	for _, r := range pkg.LocalTypes {
		reasons[r] = true
	}
	for _, r := range gen.LocalTypes {
		reasons[r] = true
	}
	if len(reasons) != 2 || !reasons[" of a generic function"] || !reasons[" whose name, Builder, the package also gives something else"] {
		t.Errorf("LocalTypes = %v", pkg.LocalTypes)
	}
	if pkg.Types.Scope().Lookup("node") == nil || pkg.Types.Scope().Lookup("list") == nil {
		t.Errorf("node and list were not moved out: %v", pkg.Types.Scope().Names())
	}

	plain, err := Source("/p", "main.go", "package main\n\nfunc main() {}\n", "go1.25")
	if err != nil || plain.LocalTypes != nil {
		t.Errorf("a package without local types: %v, %v", plain.LocalTypes, err)
	}
}

// TestLocalTypesRecheck checks that a package whose moved types do not
// type-check again is an error, not a silent change.
func TestLocalTypesRecheck(t *testing.T) {
	pkg, err := checkFiles("/p", "/p", "go1.25", map[string][]byte{"/p/main.go": []byte("package main\n\nfunc main() { type l int; _ = l(1) }\n")}, true)
	if err != nil {
		t.Fatal(err)
	}
	_, err = expand(pkg, "/p", func(map[string][]byte) (*Package, error) { return nil, errors.New("boom") })
	if err == nil || !strings.Contains(err.Error(), "types declared inside functions, moved out, do not type-check: boom") {
		t.Errorf("err = %v", err)
	}
}
