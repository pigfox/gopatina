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
