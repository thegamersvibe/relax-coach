package raidworker

import (
	"go/ast"
	"go/parser"
	"go/token"
	"testing"
)

// The per-night projection currently makes run.Roster and published players
// equal. Keep the publication source contract independently of that coincidence.
func TestWorkerCoverageCountUsesPublishedPlayers(t *testing.T) {
	assertPublishedCoverageCount(t)
}

func assertPublishedCoverageCount(t *testing.T) {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "engine.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	ast.Inspect(file, func(n ast.Node) bool {
		assignment, ok := n.(*ast.AssignStmt)
		if !ok {
			return true
		}
		for i, lhs := range assignment.Lhs {
			field, ok := lhs.(*ast.SelectorExpr)
			if !ok || field.Sel.Name != "CoverageCount" {
				continue
			}
			found++
			published := false
			ast.Inspect(assignment.Rhs[i], func(n ast.Node) bool {
				if field, ok := n.(*ast.SelectorExpr); ok {
					if field.Sel.Name == "Roster" {
						t.Error("worker coverage denominator reads the raw roster")
					}
					published = published || field.Sel.Name == "Players"
				}
				return true
			})
			if !published {
				t.Error("worker coverage denominator does not read published players")
			}
		}
		return true
	})
	if found != 1 {
		t.Fatalf("coverage denominator assignments=%d", found)
	}
}
