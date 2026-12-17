package main

import (
	"os"
	"strings"
	"testing"
)

// Both night producers pass the W3 release switch, never a literal: the
// switch is the one place the melee cells turn on.
func TestNightProducersPassMeleeCellsReady(t *testing.T) {
	for _, path := range []string{"internal/raidworker/engine.go", "internal/raid/pipeline/page.go"} {
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src := string(b)
		if strings.Count(src, "IncludeMeleeCells(score.MeleeCellsReady)") != 1 || strings.Count(src, "IncludeMeleeCells(") != 1 {
			t.Errorf("%s: want exactly one IncludeMeleeCells(score.MeleeCellsReady)", path)
		}
	}
}
