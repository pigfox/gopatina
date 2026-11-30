package emit

import (
	"go/ast"
	"path/filepath"

	"github.com/pigfox/gopatina/internal/mono"
)

// identity reports whether fd is one of the identity functions the
// expansion of generic functions writes for a constant converted to a
// type parameter, which stays a run-time value as in Go (RFC 0022,
// decision 2).
func (g *gen) identity(fd *ast.FuncDecl) bool {
	if g.pkg.Generics == nil || !g.pkg.Generics.Identities[fd.Name.Name] {
		return false
	}
	return filepath.Base(g.pkg.Fset.File(fd.Pos()).Name()) == mono.FileName
}
