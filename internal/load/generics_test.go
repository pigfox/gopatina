package load

import (
	"errors"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/diag"
)

// TestGenerics checks that a package's generic functions are written out
// (RFC 0022, package mono), and that a position in an instance names it.
func TestGenerics(t *testing.T) {
	src := "package main\n\nfunc Id[T any](x T) T { return x }\n\nfunc main() { _ = Id(1); _ = Id(\"a\") }\n"
	pkg, err := Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	g := pkg.Generics
	if g == nil || len(g.Instances) != 2 || g.Instances[0].Of != "Id[int]" || g.Instances[1].Name != "Id_string" {
		t.Fatalf("Generics = %+v", g)
	}
	in := g.Instances[0]
	if pkg.InstanceAt(in.From) != "Id[int]" || pkg.InstanceAt(in.To) != "" {
		t.Errorf("InstanceAt = %q, %q", pkg.InstanceAt(in.From), pkg.InstanceAt(in.To))
	}
	if notes := pkg.InstanceNotes(in.From); len(notes) != 1 || notes[0] != "in Id[int]" {
		t.Errorf("InstanceNotes = %v", notes)
	}
	if notes := pkg.InstanceNotes(pkg.Files[len(pkg.Files)-1].Package); notes != nil {
		t.Errorf("InstanceNotes outside an instance = %v", notes)
	}
	if p := pkg.Fset.Position(in.From); p.Filename != "/p/main.go" || p.Line != 3 {
		t.Errorf("an instance's position is %v, want the generic source's", p)
	}
	for _, f := range pkg.Files {
		for _, cg := range f.Comments {
			if strings.Contains(cg.Text(), "line /p") || strings.Contains(cg.List[0].Text, "/*line") {
				t.Errorf("a /*line*/ directive is left among the comments: %q", cg.List[0].Text)
			}
		}
	}
	plain, err := Source("/p", "main.go", "package main\n\nfunc main() {}\n", "go1.25")
	if err != nil || plain.Generics != nil || plain.InstanceAt(plain.Files[0].Package) != "" {
		t.Errorf("a package without generics: %+v, %v", plain.Generics, err)
	}
}

// TestGenericsRefused checks the refusals of the expansion, and an
// expansion that does not type-check again.
func TestGenericsRefused(t *testing.T) {
	src := "package main\n\nfunc Id[T any](x T) T { return x }\n\nfunc main() {\n\tconst n = 1\n\ttype l [n]int\n\t_ = Id(l{})\n}\n"
	_, err := Source("/p", "main.go", src, "go1.25")
	var de *diag.Error
	if !errors.As(err, &de) || !strings.Contains(err.Error(), "a type argument declared inside a function, l (RFC 0022) is not supported in patina mode yet") {
		t.Errorf("err = %v", err)
	}
	// A dot import the instances file does not repeat.
	src = "package main\n\nimport . \"strings\"\n\nfunc Up[T ~string](x T) string { return ToUpper(string(x)) }\n\nfunc main() { _ = Up(\"a\") }\n"
	if _, err := Source("/p", "main.go", src, "go1.25"); err == nil || !strings.Contains(err.Error(), "written out, do not type-check (RFC 0022)") {
		t.Errorf("err = %v", err)
	}
}

// TestProgramGenerics checks a program whose other package writes out its
// own generic functions: the merged package has its instances.
func TestProgramGenerics(t *testing.T) {
	dir := t.TempDir()
	writeTree(t, dir, map[string]string{
		"go.mod":  "module example.com/m\n\ngo 1.25\n",
		"main.go": "package main\n\nimport \"example.com/m/a\"\n\nfunc dbl[T ~int](x T) T { return x + x }\n\nfunc main() { _ = dbl(a.Two()) }\n",
		"a/a.go":  "package a\n\nfunc id[T ~int](x T) T { return x + T(0) }\n\nfunc Two() int { return id(2) }\n",
	})
	pkg, err := Dir(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if g := pkg.Generics; g == nil || len(g.Instances) != 2 || g.Instances[0].Of != "id[int]" || g.Instances[1].Of != "dbl[int]" {
		t.Errorf("Generics = %+v", g)
	}
}
