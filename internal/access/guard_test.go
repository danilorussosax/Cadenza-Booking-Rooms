package access_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// TestNessunRequireRoleFuoriDaAuthEAccess è la garanzia architetturale
// dell'ADR-001: le rotte dichiarano un permesso con access.Require, non un
// ruolo. Un pacchetto che chiama auth.RequireRole di nascosto aggira il
// modulo (e, dalla fase 1, le assegnazioni configurate dall'admin).
func TestNessunRequireRoleFuoriDaAuthEAccess(t *testing.T) {
	radice := filepath.Join("..", "..")
	var violazioni []string
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(radice, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			rel, _ := filepath.Rel(radice, path)
			rel = filepath.ToSlash(rel)
			if strings.HasPrefix(rel, "internal/auth/") || strings.HasPrefix(rel, "internal/access/") {
				return nil
			}
			f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
			if err != nil {
				return err
			}
			ast.Inspect(f, func(n ast.Node) bool {
				sel, ok := n.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "RequireRole" {
					return true
				}
				if id, ok := sel.X.(*ast.Ident); ok && id.Name == "auth" {
					violazioni = append(violazioni, rel)
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(violazioni) > 0 {
		t.Fatalf("auth.RequireRole va usato solo dentro internal/auth e internal/access; usa access.Require(perm) in: %v", violazioni)
	}
}
