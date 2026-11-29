package emit

import (
	"go/ast"

	"github.com/pigfox/gopatina/internal/subset"
)

// mutexStmt writes s when it starts or ends a sync.Mutex's guard, or is a
// statement of main after its last Wait that uses guarded fields without
// the lock (RFC 0002, step 3b): c.mu.Lock() is let c_mu = c.lock(), the
// guard whose fields c.n reads; c.mu.Unlock() is drop(c_mu); defer
// c.mu.Unlock() keeps the guard to the end of the function.
func (g *gen) mutexStmt(s ast.Stmt) bool {
	plan := subset.Guards(g.pkg)
	if gs := plan.Around[s]; len(gs) > 0 && !g.lockedWhole[s] {
		if g.lockedWhole == nil {
			g.lockedWhole = map[ast.Stmt]bool{}
		}
		g.lockedWhole[s] = true
		for _, gd := range gs {
			g.takeGuard(gd)
		}
		g.stmt(s)
		for _, gd := range gs {
			g.line("drop(" + g.guardNames[gd] + ");")
		}
		return true
	}
	switch s := s.(type) {
	case *ast.ExprStmt:
		if gd := plan.Locks[s]; gd != nil {
			g.takeGuard(gd)
			return true
		}
		if gd := plan.Unlocks[s]; gd != nil {
			g.line("drop(" + g.guardNames[gd] + ");")
			return true
		}
	case *ast.DeferStmt:
		return plan.Deferred[s]
	}
	return false
}

// takeGuard writes the lock of gd's mutex, naming its guard.
func (g *gen) takeGuard(gd *subset.Guard) {
	if g.guardNames == nil {
		g.guardNames = map[*subset.Guard]string{}
	}
	name := g.lnames.name("", func(string) string { return snake(gd.Var.Name()) + "_" + snake(gd.Mutex.Name()) })
	g.guardNames[gd] = name
	mut := ""
	if gd.Mut {
		mut = "mut "
	}
	g.line("let " + mut + name + " = " + g.varName(gd.Var) + ".lock();")
}
