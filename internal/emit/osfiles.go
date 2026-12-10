package emit

import (
	_ "embed"
	"go/ast"

	"github.com/pigfox/gopatina/internal/subset"
)

// os.Args and os.ReadFile (subset/osfiles.go): rt::os_args, the
// arguments as rt::GoStr, and rt::read_file, whose error is an
// *fs.PathError (rt::PathError) with Go's text of the errno (errnos.rs).

//go:embed osfiles.rs
var osFilesRs string

//go:embed errnos.rs
var errnosRs string

const pathErrorVariant = "FsPathError"

var pathError = builtin{pathErrorVariant, "rt::PathError", "*fs.PathError", []builtinMethod{
	{"Error", "string", "v.to_string()"},
}}

func init() {
	rtItems = append(rtItems,
		rtItem{name: "os_args", deps: []string{"GoStr"}, code: `/// os.Args: the program's arguments, their bytes as it was given them.
pub fn os_args() -> &'static [GoStr] {
    static ARGS: std::sync::OnceLock<Vec<GoStr>> = std::sync::OnceLock::new();
    ARGS.get_or_init(|| {
        use std::os::unix::ffi::OsStrExt;
        std::env::args_os()
            .map(|a| GoStr::from_bytes(a.as_bytes()))
            .collect()
    })
}
`},
		rtItem{name: "errno_text", code: errnosRs},
		rtItem{name: "read_file", deps: []string{"Error", "errno_text"}, code: osFilesRs},
	)
}

// readFile renders os.ReadFile(name) as the crate's os_read_file: the
// data and the error as an interface value.
func (g *gen) readFile(e *ast.CallExpr) node {
	g.ifc.pathErr = true
	g.rt["read_file"] = true
	bytes := &call{recv: g.goStrBytesOf(e.Args[0]), head: ".as_bytes", open: "(", close: ")"}
	return &call{head: g.helper("os_read_file"), open: "(", close: ")", args: []node{bytes}}
}

// bytesErr reports whether e is an error os.ReadFile may have made of a
// name that is not valid UTF-8 (subset.BytesErrs): printed as bytes.
func (g *gen) bytesErr(e ast.Expr) bool {
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok {
		return false
	}
	v := g.localVar(id)
	return v != nil && subset.BytesErrs(g.pkg)[v]
}

// anyBytesErr reports whether one of operands is a bytesErr.
func (g *gen) anyBytesErr(operands []ast.Expr) bool {
	for _, op := range operands {
		if g.bytesErr(op) {
			return true
		}
	}
	return false
}
