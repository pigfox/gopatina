package subset

import (
	"go/types"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestGoStrGlobals checks which package-level variables are GoStrs (RFC
// 0024, the containers' third run): the ones an initializer or an
// assignment anywhere stores bytes in, and the containers and fields the
// initializers fill; never one only valid strings reach.
func TestGoStrGlobals(t *testing.T) {
	src := `package main

import "fmt"

type tag struct {
	label string
	n     int
}

var word = "héé"

var fixed = string([]byte{0xff})

var cut = word[:1]

var plain = word + "!"

var last string

var never string

var _ = string([]byte{0xfe})

var cuts = []string{word[:2]}

var keys = map[string]int{word[:2]: 1}

var box = tag{label: word[1:]}

var ok = tag{label: "x"}

func keep(s string) { last = s }

func main() {
	keep(string([]byte{0x80}))
	fmt.Println(fixed, cut, plain, last, never, cuts[0], keys[fixed], box.label, ok.label)
}
`
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	want := "cut@14:5 fixed@12:5 label@6:2 last@18:5 s@32:11"
	if got := strings.Join(goStrNames(pkg), " "); got != want {
		t.Errorf("GoStrs = %s\nwant      %s", got, want)
	}
	p := GoStrs(pkg)
	for _, name := range []string{"cuts", "keys"} {
		v := pkg.Types.Scope().Lookup(name).(*types.Var)
		if e, k := p.Container(v.Type()); !e && !k {
			t.Errorf("%s: not a GoStr container", name)
		}
	}
	if got := check(t, src); got != "" {
		t.Errorf("rejected:\n%s", got)
	}
}

// TestGoStrGlobalsSupported checks GoStr globals that need no refusal: one
// goroutines share (an rt::Shared), and a library's unexported one.
func TestGoStrGlobalsSupported(t *testing.T) {
	shared := `package main

import "fmt"

var last string

func set(done chan bool) {
	last = string([]byte{0xff})
	done <- true
}

func main() {
	done := make(chan bool)
	go set(done)
	<-done
	fmt.Println(len(last))
}
`
	lib := "package lib\n\nvar last = string([]byte{0xff})\n\n// Size measures.\nfunc Size() int { return len(last) }\n"
	for _, src := range []string{shared, lib} {
		if got := check(t, src); got != "" {
			t.Errorf("rejected:\n%s", got)
		}
	}
}

// TestGoStrGlobalsOtherPackage checks a global of another package of the
// program, stored into and read as pkg.V: it is a GoStr when bytes reach
// it there, and the program is not refused.
func TestGoStrGlobalsOtherPackage(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod":       "module example.com/g\n\ngo 1.25\n",
		"tags/tags.go": "// Package tags keeps a tag.\npackage tags\n\n// Last is the last tag kept.\nvar Last string\n\n// Plain stays valid.\nvar Plain string\n",
		"main.go":      "package main\n\nimport (\n\t\"fmt\"\n\n\t\"example.com/g/tags\"\n)\n\nfunc main() {\n\ttags.Last = string([]byte{0xff})\n\ttags.Plain = \"x\"\n\tfmt.Println(tags.Last, tags.Plain)\n}\n",
	}
	for name, src := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pkg, err := load.Dir(dir, dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(goStrNames(pkg), " "); got != "Last@5:5" {
		t.Errorf("GoStrs = %s, want Last@5:5", got)
	}
	if ds := Check(pkg); len(ds) > 0 {
		t.Errorf("rejected: %v", ds)
	}
}
