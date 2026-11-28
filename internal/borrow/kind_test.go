package borrow

import (
	"testing"

	"github.com/pigfox/gopatina/internal/load"
)

// TestKindOfHandles checks the kinds of the handles goroutines share (RFC
// 0002): a channel and a sync.WaitGroup are values, a copy of which is the
// same channel or group.
func TestKindOfHandles(t *testing.T) {
	pkg, err := load.Source("/k", "main.go", "package main\n\nimport (\n\t\"sync\"\n\t\"time\"\n)\n\nvar (\n\tc  chan int\n\twg sync.WaitGroup\n\tt  *time.Timer\n)\n\nfunc main() {}\n", "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"c", "wg", "t"} {
		if k := KindOf(pkg.Types.Scope().Lookup(name).Type()); k != Value {
			t.Errorf("KindOf(%s) = %v, want Value", name, k)
		}
	}
}
