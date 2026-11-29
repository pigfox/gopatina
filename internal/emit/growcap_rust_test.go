package emit

import (
	"fmt"
	"go/types"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// elemShape is what Go's append growth depends on of an element type: its
// size in bytes, and whether it holds no pointers.
type elemShape struct {
	size   int64
	noscan bool
}

// TestGrowCapRust compares rt::grow_cap with Go's own append (RFC 0021,
// decision 2, the coordinator's condition of 2026-11-28): for int, byte,
// string, a 24-byte struct and every element shape a slice of the corpus
// has, 0 to 4096 appends of one element, and appends of 1 to 40 elements
// to a full slice of capacity 0 to 40. Go's slices escape, so they grow on
// the heap, as growslice's rule describes. It needs cargo and the pinned
// Go toolchain (GOPATINA_RUST_TESTS=1).
func TestGrowCapRust(t *testing.T) {
	if os.Getenv("GOPATINA_RUST_TESTS") != "1" {
		t.Skip("set GOPATINA_RUST_TESTS=1 to build and run the Rust crates")
	}
	version, err := os.ReadFile("../../.go-version")
	if err != nil {
		t.Fatal(err)
	}
	shapes := map[elemShape]bool{
		{8, true}: true, {1, true}: true, {16, false}: true, {24, true}: true, // int, byte, string, struct{a, b, c int64}
	}
	for s := range corpusElemShapes(t) {
		shapes[s] = true
	}
	var list []elemShape
	for s := range shapes {
		list = append(list, s)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].size != list[j].size {
			return list[i].size < list[j].size
		}
		return list[i].noscan && !list[j].noscan
	})
	dir := t.TempDir()

	// Go: the capacities its append gives.
	var goSrc strings.Builder
	goSrc.WriteString("package main\n\nimport \"fmt\"\n\nvar sink any\n\n")
	for i, s := range list {
		switch {
		case s.noscan:
			fmt.Fprintf(&goSrc, "type T%d [%d]byte\n", i, s.size)
		case s.size == 8:
			// A pointer itself: a struct ending in a zero-size array is
			// padded past it.
			fmt.Fprintf(&goSrc, "type T%d *byte\n", i)
		default:
			fmt.Fprintf(&goSrc, "type T%d struct {\n\tp   *byte\n\tpad [%d]byte\n}\n", i, s.size-8)
		}
	}
	goSrc.WriteString("\nfunc main() {\n")
	for i, s := range list {
		fmt.Fprintf(&goSrc, "\t{\n\t\tvar s []T%d\n\t\tfor n := 1; n <= 4096; n++ {\n\t\t\ts = append(s, *new(T%d))\n\t\t\tsink = s\n\t\t\tfmt.Println(%d, %t, n, cap(s))\n\t\t}\n", i, i, s.size, s.noscan)
		fmt.Fprintf(&goSrc, "\t\tfor c := 0; c <= 40; c++ {\n\t\t\tfor k := 1; k <= 40; k++ {\n\t\t\t\tt := make([]T%d, c)\n\t\t\t\tsink = t\n\t\t\t\tt = append(t, make([]T%d, k)...)\n\t\t\t\tsink = t\n\t\t\t\tfmt.Println(%d, %t, c, k, cap(t))\n\t\t\t}\n\t\t}\n\t}\n", i, i, s.size, s.noscan)
	}
	goSrc.WriteString("}\n")
	goDir := filepath.Join(dir, "go")
	os.MkdirAll(goDir, 0o755)
	os.WriteFile(filepath.Join(goDir, "go.mod"), []byte("module growcheck\n\ngo 1.25\n"), 0o644)
	os.WriteFile(filepath.Join(goDir, "main.go"), []byte(goSrc.String()), 0o644)
	goRun := exec.Command("go", "run", ".")
	goRun.Dir = goDir
	goRun.Env = append(os.Environ(), "GOTOOLCHAIN=go"+strings.TrimSpace(string(version)))
	goRun.Stderr = os.Stderr
	want, err := goRun.Output()
	if err != nil {
		t.Fatalf("go run: %v", err)
	}

	// Rust: the capacities rt::grow_cap gives.
	var main strings.Builder
	main.WriteString("mod rt;\n\nfn main() {\n    for (size, noscan) in [")
	for i, s := range list {
		if i > 0 {
			main.WriteString(", ")
		}
		fmt.Fprintf(&main, "(%d, %t)", s.size, s.noscan)
	}
	main.WriteString("] {\n")
	main.WriteString("        let mut cap = 0;\n        for n in 1..=4096 {\n            if n > cap {\n                cap = rt::grow_cap(cap, n, size, noscan);\n            }\n            println!(\"{size} {noscan} {n} {cap}\");\n        }\n")
	main.WriteString("        for c in 0..=40 {\n            for k in 1..=40 {\n                println!(\"{size} {noscan} {c} {k} {}\", rt::grow_cap(c, c + k, size, noscan));\n            }\n        }\n    }\n}\n")
	files := map[string]string{
		"Cargo.toml":  "[package]\nname = \"growcheck\"\nversion = \"0.0.0\"\nedition = \"2024\"\n",
		"src/main.rs": main.String(),
		"src/rt.rs":   rtModule(map[string]bool{"grow_cap": true}),
	}
	rsDir := filepath.Join(dir, "rs")
	for name, data := range files {
		os.MkdirAll(filepath.Join(rsDir, filepath.Dir(name)), 0o755)
		if err := os.WriteFile(filepath.Join(rsDir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("cargo", "run", "--quiet", "--offline")
	cmd.Dir = rsDir
	cmd.Stderr = os.Stderr
	got, err := cmd.Output()
	if err != nil {
		t.Fatalf("cargo run: %v", err)
	}
	if string(got) == string(want) {
		return
	}
	g, w := strings.Split(string(got), "\n"), strings.Split(string(want), "\n")
	for i := 0; i < len(g) || i < len(w); i++ {
		if i >= len(g) || i >= len(w) || g[i] != w[i] {
			t.Fatalf("Rust and Go differ at line %d of %d (size noscan n cap, or size noscan c k cap): rust %q, go %q", i+1, len(w), at(g, i), at(w, i))
		}
	}
}

// corpusElemShapes returns the element shape of every slice type in the
// parity corpus's programs (testdata/parity), as gc lays them out on a
// 64-bit target.
func corpusElemShapes(t *testing.T) map[elemShape]bool {
	sizes := types.SizesFor("gc", "amd64")
	out := map[elemShape]bool{}
	files, _ := filepath.Glob("../../testdata/parity/*/*.go.txt")
	more, _ := filepath.Glob("../../testdata/parity/*/*/*.go.txt")
	for _, f := range append(files, more...) {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.TrimPrefix(string(src), "//go:build OMIT\n")
		pkg, err := load.Source(filepath.Join(t.TempDir(), "p"), "main.go", text, "go1.25")
		if err != nil {
			continue // a program the loader cannot type-check alone (it reads files, say)
		}
		for _, tv := range pkg.Info.Types {
			if s, ok := tv.Type.Underlying().(*types.Slice); ok && !generic(s.Elem()) {
				out[elemShape{sizes.Sizeof(s.Elem()), !hasPointers(s.Elem())}] = true
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no slice types in the corpus")
	}
	return out
}

// hasPointers reports whether a value of type t holds a pointer, for Go's
// garbage collector: strings, slices, maps, channels, functions,
// interfaces and pointers do, and arrays and structs of them.
func hasPointers(t types.Type) bool {
	switch u := t.Underlying().(type) {
	case *types.Basic:
		return u.Info()&types.IsString != 0 || u.Kind() == types.UnsafePointer
	case *types.Array:
		return u.Len() > 0 && hasPointers(u.Elem())
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if hasPointers(u.Field(i).Type()) {
				return true
			}
		}
		return false
	}
	return true
}

// generic reports whether t mentions a type parameter, which has no size
// until it is instantiated.
func generic(t types.Type) bool {
	switch u := types.Unalias(t).(type) {
	case *types.TypeParam:
		return true
	case *types.Named:
		return u.TypeArgs().Len() > 0 && u.Origin() != u || u.TypeParams().Len() > 0
	case *types.Slice:
		return generic(u.Elem())
	case *types.Array:
		return generic(u.Elem())
	case *types.Pointer:
		return generic(u.Elem())
	case *types.Map:
		return generic(u.Key()) || generic(u.Elem())
	case *types.Struct:
		for i := 0; i < u.NumFields(); i++ {
			if generic(u.Field(i).Type()) {
				return true
			}
		}
	}
	return false
}
