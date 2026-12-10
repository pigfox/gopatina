package subset

import (
	"strings"
	"testing"

	"github.com/pigfox/gopatina/internal/diag"
	"github.com/pigfox/gopatina/internal/load"
)

// TestOSFiles checks what of os.Args and os.ReadFile patina mode takes,
// and what it refuses by name.
func TestOSFiles(t *testing.T) {
	const head = "package main\nimport (\"fmt\"; \"os\")\n"
	ok := []struct{ name, body string }{
		{"args", "func main() { fmt.Println(len(os.Args), os.Args[0]) }"},
		{"read", "func main() { data, err := os.ReadFile(\"x\"); fmt.Println(len(data), err); data, err = os.ReadFile(\"y\"); fmt.Println(data, err) }"},
		{"bytes name", "func main() { _, err := os.ReadFile(os.Args[1]); if err != nil { fmt.Printf(\"%v %s\\n\", err, err); fmt.Fprintf(os.Stderr, \"%v\\n\", err) }; _, err = os.ReadFile(\"z\"); _ = nil == (err) }"},
		{"errors without read", "import \"errors\"\nfunc main() { e := errors.New(\"a\"); fmt.Println(errors.Unwrap(e) == nil, len(os.Args)) }"},
		{"error assertion", "func main() { var e error; _, err := os.ReadFile(\"x\"); e = err; _, ok := e.(error); fmt.Println(ok) }"},
	}
	for _, tt := range ok {
		t.Run(tt.name, func(t *testing.T) {
			if got := check(t, head+tt.body+"\n"); got != "" {
				t.Errorf("refused:\n%s", got)
			}
		})
	}
	const errs = "errors.Is, errors.As, errors.Unwrap or an assertion to an interface in a program that calls os.ReadFile"
	const bytesErr = "an error of os.ReadFile of a name that may not be valid UTF-8 (RFC 0024), used other than"
	bad := []struct{ name, body, want string }{
		{"args value", "func main() { a := os.Args; fmt.Println(len(a)) }", "os.Args other than len(os.Args) and reading os.Args[i]"},
		{"args written", "func main() { os.Args[0] = \"x\"; fmt.Println() }", "os.Args other than len(os.Args) and reading os.Args[i]"},
		{"args address", "func main() { p := &os.Args[0]; fmt.Println(*p) }", "os.Args other than len(os.Args) and reading os.Args[i]"},
		{"read call", "func f(b []byte, e error) { fmt.Println(e) }\nfunc main() { f(os.ReadFile(\"x\")) }", "os.ReadFile other than data, err := os.ReadFile(name)"},
		{"read cap", "func main() { d, _ := os.ReadFile(\"x\"); fmt.Println(cap(d)) }", "the data of os.ReadFile in a slice whose capacity or nil-ness the program observes"},
		{"errors.Is", "import \"errors\"\nfunc main() { _, err := os.ReadFile(\"x\"); fmt.Println(errors.Is(err, err)) }", errs},
		{"assertion", "func main() { _, err := os.ReadFile(\"x\"); _, ok := err.(interface{ Timeout() bool }); fmt.Println(ok) }", errs},
		{"type switch", "type U interface{ Timeout() bool }\nfunc main() { _, err := os.ReadFile(\"x\"); switch err.(type) { case U: fmt.Println(1) } }", errs},
		{"bytes println", "func main() { _, err := os.ReadFile(os.Args[1]); fmt.Println(err) }", bytesErr},
		{"bytes width", "func main() { _, err := os.ReadFile(os.Args[1]); fmt.Printf(\"%5v\\n\", err) }", bytesErr},
		{"bytes sprintf", "func main() { _, err := os.ReadFile(os.Args[1]); _ = fmt.Sprintf(\"%v\", err) }", bytesErr},
		{"bytes compare", "func main() { _, err := os.ReadFile(os.Args[1]); _, e2 := os.ReadFile(\"x\"); fmt.Println(err == e2) }", bytesErr},
		{"bytes copy", "func main() { _, err := os.ReadFile(os.Args[1]); e := err; fmt.Println(e == nil) }", bytesErr},
		{"bytes no verb", "func main() { _, err := os.ReadFile(os.Args[1]); fmt.Printf(\"%%\\n\", err) }", bytesErr},
		{"bytes in an element", "func main() { var es [1]error; _, es[0] = os.ReadFile(os.Args[1]); var s struct{ b []byte }; s.b, es[0] = os.ReadFile(\"x\"); fmt.Println(es[0] == nil, len(s.b)); _, err := os.ReadFile(os.Args[1]); fmt.Println(err) }", bytesErr},
		{"bytes %d", "func main() { _, err := os.ReadFile(os.Args[1]); fmt.Printf(\"%d\\n\", err) }", bytesErr},
	}
	for _, tt := range bad {
		t.Run(tt.name, func(t *testing.T) {
			if got := check(t, head+tt.body+"\n"); !strings.Contains(got, tt.want) {
				t.Errorf("diagnostics do not contain %q:\n%s", tt.want, got)
			}
		})
	}
}

// TestOSFilesWindows checks that os.Args and os.ReadFile are refused on
// windows, whose arguments and errors Go makes its own way.
func TestOSFilesWindows(t *testing.T) {
	src := "package main\nimport (\"fmt\"; \"os\")\nfunc main() { _, err := os.ReadFile(\"x\"); fmt.Println(len(os.Args), err) }\n"
	pkg, err := load.Source("/p", "main.go", src, "go1.25")
	if err != nil {
		t.Fatal(err)
	}
	pkg.Target.GOOS = "windows"
	got := (&diag.Error{Dir: "/p", Diags: Check(pkg)}).Error()
	for _, want := range []string{"os.Args on windows", "os.ReadFile on windows"} {
		if !strings.Contains(got, want) {
			t.Errorf("diagnostics do not contain %q:\n%s", want, got)
		}
	}
}
