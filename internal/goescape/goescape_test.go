package goescape

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestPinned checks that Pinned is toolchain.json's go.pinned, which the
// size-class table is generated from too (emit.TestSizeClasses), in gc's
// spelling: a release candidate is go1.28rc1, as `go env GOVERSION` prints
// it, never .go-version's 1.28.0-rc.1.
func TestPinned(t *testing.T) {
	data, err := os.ReadFile("../../toolchain.json")
	if err != nil {
		t.Fatal(err)
	}
	var tc struct {
		Go struct {
			Pinned string `json:"pinned"`
		} `json:"go"`
	}
	if err := json.Unmarshal(data, &tc); err != nil || tc.Go.Pinned == "" {
		t.Fatalf("toolchain.json go.pinned: %v", err)
	}
	if got := "go" + tc.Go.Pinned; got != Pinned {
		t.Errorf("Pinned is %s, toolchain.json says %s", Pinned, got)
	}
}

func TestParse(t *testing.T) {
	out := `# example.com/m
testdata/m/main.go:3:6: can inline f
./main.go:11:13: append does not escape
./main.go:15:12: append escapes to heap
dir/other.go:2:9: append escapes to heap
dir/other.go:2:9: append does not escape
./main.go:20:1: s escapes to heap
`
	r := Parse([]byte(out))
	want := map[Pos]bool{
		{"main.go", 11, 13}: false,
		{"main.go", 15, 12}: true,
		{"other.go", 2, 9}:  false, // reported both ways, once inlined
	}
	if len(r.Appends) != len(want) {
		t.Fatalf("Appends = %v, want %v", r.Appends, want)
	}
	for p, w := range want {
		if r.Escapes(p) != w {
			t.Errorf("Escapes(%v) = %v, want %v", p, !w, w)
		}
	}
	if r.Escapes(Pos{"main.go", 1, 1}) {
		t.Error("an append gc did not report escapes")
	}
	if s := (Pos{"main.go", 3, 4}).String(); s != "main.go:3:4" {
		t.Errorf("String = %q", s)
	}
}

// fakeGo writes a go command that prints version for go env and out for
// go build, exiting with status.
func fakeGo(t *testing.T, version, out string, status int) string {
	t.Helper()
	dir := t.TempDir()
	script := "#!/bin/sh\nif [ \"$1\" = env ]; then echo " + version + "; exit 0; fi\nprintf '%s' '" + out + "' >&2\nexit " + string(rune('0'+status)) + "\n"
	path := filepath.Join(dir, "go")
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

func pkgDir(t *testing.T, src string) string {
	t.Helper()
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module m\n\ngo 1.25\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte(src), 0o644)
	return dir
}

func TestFind(t *testing.T) {
	dir := pkgDir(t, "package main\n\nfunc main() {}\n")
	fake := fakeGo(t, Pinned, "./main.go:3:7: append escapes to heap\n", 0)
	r, err := Find(fake, os.Environ(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Escapes(Pos{"main.go", 3, 7}) {
		t.Errorf("Appends = %v", r.Appends)
	}
	// Asked again for the same files: the report of this process.
	os.Remove(fake)
	if r2, err := Find(fake, os.Environ(), dir); err != nil || r2 != r {
		t.Errorf("a second Find = %v, %v; want the first report", r2, err)
	}
	// Changed files are asked again.
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() { }\n"), 0o644)
	if _, err := Find(fake, os.Environ(), dir); !errors.Is(err, ErrUnavailable) {
		t.Errorf("Find with the command gone = %v, want ErrUnavailable", err)
	}
}

// TestFindRecord: without the pinned gc, a package's record of its report
// stands in, if it is of the pinned release and of the files as they are.
func TestFindRecord(t *testing.T) {
	dir := pkgDir(t, "package main\n\nfunc main() { _ = 1 }\n")
	other := fakeGo(t, "go1.20", "", 0)
	sum, err := Sources(dir)
	if err != nil {
		t.Fatal(err)
	}
	r := &Report{Appends: map[Pos]bool{{"main.go", 3, 7}: true, {"main.go", 4, 2}: false}}
	rec := Format(sum, r)
	want := "# gc's escape analysis of this package's appends (RFC 0021, decision 6)\n# " + Pinned + " " + sum +
		"\nmain.go:3:7: append escapes to heap\nmain.go:4:2: append does not escape\n"
	if string(rec) != want {
		t.Errorf("Format =\n%s\nwant\n%s", rec, want)
	}
	os.WriteFile(filepath.Join(dir, RecordName), rec, 0o644)
	got, err := Find(other, os.Environ(), dir)
	if err != nil || !got.Escapes(Pos{"main.go", 3, 7}) || got.Escapes(Pos{"main.go", 4, 2}) {
		t.Errorf("Find with a record = %v, %v", got, err)
	}
	// A record of other files, or of another release, is refused.
	os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\nfunc main() { _ = 2 }\n"), 0o644)
	if _, err := Find(other, os.Environ(), dir); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), RecordName) {
		t.Errorf("a stale record: %v", err)
	}
}

func TestFindRefuses(t *testing.T) {
	dir := pkgDir(t, "package main\n\nfunc main() {}\n")
	if _, err := Find(fakeGo(t, "go1.20", "", 0), os.Environ(), dir); !errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "go1.20") {
		t.Errorf("another release: %v", err)
	}
	if _, err := Find(fakeGo(t, Pinned, "main.go:1:1: syntax error", 1), os.Environ(), dir); err == nil || errors.Is(err, ErrUnavailable) || !strings.Contains(err.Error(), "syntax error") {
		t.Errorf("a failed build: %v", err)
	}
	// Files it cannot read: a pattern Glob refuses, a directory named .go.
	if _, err := Find("go", os.Environ(), filepath.Join(dir, "[")); err == nil {
		t.Error("a directory name Glob cannot read: no error")
	}
	os.Mkdir(filepath.Join(dir, "x.go"), 0o755)
	if _, err := Find("go", os.Environ(), dir); err == nil {
		t.Error("an unreadable .go file: no error")
	}
}

// TestFindGc asks the pinned gc itself, when it is installed: the Go
// Tour's append grows on the heap, and an append whose slice stays in its
// function does not.
func TestFindGc(t *testing.T) {
	cmd := exec.Command("go", "env", "GOVERSION")
	if out, err := cmd.Output(); err != nil || strings.TrimSpace(string(out)) != Pinned {
		t.Skipf("go is not %s", Pinned)
	}
	dir := pkgDir(t, `package main

import "fmt"

func main() {
	var s []int
	s = append(s, 1)
	fmt.Println(cap(s), s)
	var t []int
	t = append(t, 1)
	println(cap(t))
}
`)
	r, err := Find("go", os.Environ(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Escapes(Pos{"main.go", 7, 12}) || r.Escapes(Pos{"main.go", 10, 12}) {
		t.Errorf("Appends = %v", r.Appends)
	}
}
