package subset

import (
	"go/types"
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestSharedClosure checks which closures goroutines share (RFC 0002 with
// RFC 0018): one a goroutine uses, changing nothing, of numbers, strings
// and handles; not one no goroutine uses, nor one that changes what it
// uses, nor what is not a closure.
func TestSharedClosure(t *testing.T) {
	src := `package main

import "sync"

func main() {
	s := "x"
	n := 0
	shared := func() int { return len(s) }
	unused := func() int { return len(s) }
	inc := func() { n++ }
	var wg sync.WaitGroup
	wg.Go(func() { _ = shared() + n })
	inc()
	_ = unused()
	wg.Wait()
}
`
	pkg, err := load.Source("/sc", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	vars := map[string]*types.Var{}
	for id, obj := range pkg.Info.Defs {
		if v, ok := obj.(*types.Var); ok {
			vars[id.Name] = v
		}
	}
	for name, want := range map[string]bool{"shared": true, "unused": false, "inc": false, "n": false} {
		if got := SharedClosure(pkg, vars[name]); got != want {
			t.Errorf("SharedClosure(%s) = %v, want %v", name, got, want)
		}
	}
}

// TestSharedGlobals checks which package-level variables goroutines share
// (RFC 0002, step 3c): a changed number or string a goroutine reaches,
// through a literal, a function or a method; not one only main changes,
// nor one nothing changes.
func TestSharedGlobals(t *testing.T) {
	src := `package main

import "sync"

var a, b, c, mainOnly int
var s = "x"
var fixed = 2

type T struct{ n int }

func (t *T) Bump() { c++ }

func incA() { a++ }

func setS() { s = "y" }

func main() {
	mainOnly = fixed
	var wg sync.WaitGroup
	wg.Go(func() { incA() })
	wg.Wait()
	done := make(chan bool)
	go func() { b++; setS(); done <- true }()
	<-done
}
`
	pkg, err := load.Source("/sg", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for v := range SharedGlobals(pkg) {
		got[v.Name()] = true
	}
	for name, want := range map[string]bool{"a": true, "s": true, "mainOnly": false, "fixed": false, "c": false} {
		if got[name] != want {
			t.Errorf("SharedGlobals has %s = %v, want %v", name, got[name], want)
		}
	}
	if len(SharedGlobals(pkg)) != len(got) {
		t.Error("a second call gives another result") // the cached one
	}
}
