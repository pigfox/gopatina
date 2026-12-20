// Package goescape asks gc's escape analysis which appends of a package
// grow their slice on the heap (RFC 0021, decision 6).
//
// The capacity append gives a slice depends on where gc keeps its backing
// array. On the heap, growslice's rule and the allocator's size classes
// decide it, and rt::GoSlice computes it exactly. When the result of an
// append does not escape, gc may start the slice in a stack buffer of its
// own size (32 bytes), so the capacity follows the compiler's internals
// instead. GoPatina translates only the first kind: gc's -m report names
// each append ("append escapes to heap" or "append does not escape"), and
// an append into a GoSlice that gc does not report as escaping is refused.
//
// The report comes from the Go release the size-class table is taken
// from (Pinned, the release in .go-version). gc's output is replayed from
// the go command's build cache, which is keyed by the package's files, the
// flags and the toolchain, so translating an unchanged package again does
// not recompile it; within a process each version of a package is asked
// once.
//
// Where the pinned release is not installed, a record of its report kept
// beside the package (RecordName, written by Format) stands in for it, as
// long as it is of the pinned release and of the package's files as they
// are: the golden programs carry one, so that every Go release GoPatina
// is built with translates them as the pinned gc would.
package goescape

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Pinned is the Go release whose escape analysis and size classes GoPatina
// follows: toolchain.json's go.pinned, spelled as gc spells it (go1.27.5,
// go1.28rc1), since it is compared with `go env GOVERSION` (TestPinned).
const Pinned = "go1.28rc1"

// A Pos is a source position as gc prints it: the file's base name (the
// report is of one package, one directory, and gc names its files relative
// to the module or the working directory), a line and a column (in bytes,
// from 1).
type Pos struct {
	File      string
	Line, Col int
}

func (p Pos) String() string { return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col) }

// A Report is what gc's escape analysis says of a package's appends.
type Report struct {
	// Appends maps the position of each append gc reports on (the
	// call's opening parenthesis) to whether its result escapes to the
	// heap. An append reported both ways (once inlined) is false.
	Appends map[Pos]bool
}

// Escapes reports whether gc grows the slice of the append at p on the
// heap: it reported the append there, and only as escaping.
func (r *Report) Escapes(p Pos) bool { return r.Appends[p] }

// line matches one report on an append.
var line = regexp.MustCompile(`^(.+):(\d+):(\d+): append (escapes to heap|does not escape)$`)

// Parse reads gc's -m output. Every other line (inlining decisions, other
// values) is skipped.
func Parse(out []byte) *Report {
	r := &Report{Appends: map[Pos]bool{}}
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		m := line.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		l, _ := strconv.Atoi(m[2])
		c, _ := strconv.Atoi(m[3])
		p := Pos{filepath.Base(m[1]), l, c}
		escapes := m[4] == "escapes to heap"
		if old, seen := r.Appends[p]; seen {
			escapes = escapes && old
		}
		r.Appends[p] = escapes
	}
	return r
}

// ErrUnavailable is the error of a translation that cannot ask the pinned
// gc: no go command, or one of another release.
var ErrUnavailable = errors.New("gc's escape analysis of the pinned Go release is not available")

// Hint says how to make the report available.
const Hint = "install Go " + Pinned + ", or set GOTOOLCHAIN=" + Pinned

// reports are the reports of this process, by go command, directory and
// the contents of its Go files.
var reports sync.Map

// sources hashes the names and contents of dir's Go files.
func sources(dir string) (string, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(h, "%s %d\n", filepath.Base(f), len(data))
		h.Write(data)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// RecordName is the file, in a package's directory, of a record of the
// pinned gc's report on it.
const RecordName = "gc-escapes.txt"

// Format writes r as a record of the report on the files whose sources
// hash is sum: a header naming Pinned and sum, then gc's lines, in order.
func Format(sum string, r *Report) []byte {
	var lines []string
	for p, esc := range r.Appends {
		what := "does not escape"
		if esc {
			what = "escapes to heap"
		}
		lines = append(lines, p.String()+": append "+what)
	}
	sort.Strings(lines)
	var b bytes.Buffer
	fmt.Fprintf(&b, "# gc's escape analysis of this package's appends (RFC 0021, decision 6)\n# %s %s\n", Pinned, sum)
	for _, l := range lines {
		b.WriteString(l + "\n")
	}
	return b.Bytes()
}

// Sources hashes the names and contents of dir's Go files, as a record's
// header names them.
func Sources(dir string) (string, error) { return sources(dir) }

// record reads dir's record of the report on the files whose hash is sum.
// It returns nil when there is none, and an error when it is of another
// release or of other files.
func record(dir, sum string) (*Report, error) {
	data, err := os.ReadFile(filepath.Join(dir, RecordName))
	if err != nil {
		return nil, nil
	}
	if !bytes.Contains(data, []byte("\n# "+Pinned+" "+sum+"\n")) {
		return nil, fmt.Errorf("%s is not of %s and of the package's files as they are", RecordName, Pinned)
	}
	return Parse(data), nil
}

// Find returns gc's report on the package in dir, running goCmd (the go
// command) with env, or, when goCmd is missing or is not the Pinned
// release, the package's record of it. Without a record it then returns
// ErrUnavailable, wrapped.
func Find(goCmd string, env []string, dir string) (*Report, error) {
	sum, err := sources(dir)
	if err != nil {
		return nil, err
	}
	key := goCmd + "\x00" + dir + "\x00" + sum
	if r, ok := reports.Load(key); ok {
		return r.(*Report), nil
	}
	r, err := run(goCmd, env, dir)
	if errors.Is(err, ErrUnavailable) {
		rec, recErr := record(dir, sum)
		switch {
		case recErr != nil:
			return nil, fmt.Errorf("%w (%v)", err, recErr)
		case rec != nil:
			r, err = rec, nil
		}
	}
	if err != nil {
		return nil, err
	}
	reports.Store(key, r)
	return r, nil
}

// run asks gc itself.
func run(goCmd string, env []string, dir string) (*Report, error) {
	cmd := exec.Command(goCmd, "env", "GOVERSION")
	cmd.Env = env
	v, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%w: %s: %v", ErrUnavailable, goCmd, err)
	}
	if got := strings.TrimSpace(string(v)); got != Pinned {
		return nil, fmt.Errorf("%w: the go command is %s", ErrUnavailable, got)
	}
	cmd = exec.Command(goCmd, "build", "-gcflags=-m", "-o", os.DevNull, ".")
	cmd.Dir = dir
	cmd.Env = append(env, "GOFLAGS=")
	out, err := cmd.CombinedOutput()
	if err != nil {
		return nil, fmt.Errorf("go build -gcflags=-m: %v\n%s", err, out)
	}
	return Parse(out), nil
}
