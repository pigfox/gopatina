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
	"strconv"
	"strings"
	"sync"
)

// Pinned is the Go release whose escape analysis and size classes GoPatina
// follows: the release in .go-version (TestPinned).
const Pinned = "go1.27.4"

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

// Find returns gc's report on the package in dir, running goCmd (the go
// command) with env. It returns ErrUnavailable, wrapped, when goCmd is
// missing or is not the Pinned release.
func Find(goCmd string, env []string, dir string) (*Report, error) {
	sum, err := sources(dir)
	if err != nil {
		return nil, err
	}
	key := goCmd + "\x00" + dir + "\x00" + sum
	if r, ok := reports.Load(key); ok {
		return r.(*Report), nil
	}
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
	r := Parse(out)
	reports.Store(key, r)
	return r, nil
}
