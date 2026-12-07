package emit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestGoStrGlobalOtherPackage checks a store into another package's
// changed GoStr global, pkg.V = s (RFC 0024, the containers' third run): a
// valid string goes in as an rt::GoStr. The goldens hold no such program,
// since a changed global is a thread-local RefCell and
// testdata/shared-cells.txt only shrinks; package_vars covers a changed
// GoStr global of its own package.
func TestGoStrGlobalOtherPackage(t *testing.T) {
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/g\n\ngo 1.25\n",
		"tags/tags.go": `// Package tags keeps a tag.
package tags

// Last is the last tag kept.
var Last string

// Keep keeps s.
func Keep(s string) { Last = s }
`,
		"main.go": `package main

import (
	"fmt"

	"example.com/g/tags"
)

func main() {
	tags.Keep(string([]byte{0xff}))
	fmt.Printf("%q\n", tags.Last)
	tags.Last = "x"
	fmt.Printf("%q\n", tags.Last)
}
`,
	}
	for name, src := range files {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c := emitDir(t, dir)
	var main, lib string
	for _, f := range c.Files {
		switch f.Path {
		case "src/main.rs":
			main = string(f.Data)
		case "src/tags_0.rs":
			lib = string(f.Data)
		}
	}
	if !strings.Contains(lib, "std::cell::RefCell<rt::GoStr>") {
		t.Errorf("tags.Last is not an rt::GoStr:\n%s", lib)
	}
	if !strings.Contains(main, `.set(rt::GoStr::of("x"));`) {
		t.Errorf("tags.Last = \"x\" does not store an rt::GoStr:\n%s", main)
	}
}
