package raidworker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBaselineCriticalEventsCannotBeLostForHigherCoverage(t *testing.T) {
	dir := t.TempDir()
	raw := syntheticLog(t, true, false)
	modified := bytes.ReplaceAll(raw, []byte(",87,87,"), []byte(",88,88,"))
	if bytes.Equal(raw, modified) {
		t.Fatal("inactive fixture mutation")
	}
	base, a := analysisFile(t, dir, "base.log", raw)
	incoming, b := analysisFile(t, dir, "incoming.log", modified)
	b.spans[0].CoverageSum = a.spans[0].CoverageSum + 100
	x, e := newFightAssembler(dir, base, a)
	if e != nil {
		t.Fatal(e)
	}
	if e = x.consider(context.Background(), incoming, b); e != nil {
		t.Fatal(e)
	}
	_, changed, e := x.compose(context.Background())
	if e != nil || changed {
		t.Fatalf("old critical event lost for higher coverage: changed=%t err=%v", changed, e)
	}
}

func shiftedLog(t *testing.T, raw []byte, d time.Duration) []byte {
	t.Helper()
	lines := strings.Split(string(raw), "\r\n")
	for i, l := range lines {
		if l == "" {
			continue
		}
		stamp, body, ok := strings.Cut(l, "  ")
		if !ok {
			t.Fatal("stamp")
		}
		dot := strings.LastIndexByte(stamp, '.')
		tm, e := time.Parse("1/2/2006 15:04:05.000", stamp[:dot+4])
		if e != nil {
			t.Fatal(e)
		}
		lines[i] = tm.Add(d).Format("1/2/2006 15:04:05.000") + stamp[dot+4:] + "  " + body
	}
	return []byte(strings.Join(lines, "\r\n"))
}
func analysisFile(t *testing.T, dir, name string, raw []byte) (string, Analysis) {
	t.Helper()
	path := filepath.Join(dir, name)
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
	runs, e := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
	if e != nil || len(runs) != 1 {
		t.Fatalf("analysis: %v", e)
	}
	return path, runs[0]
}
func TestBaselineCompositionPreservesBestFightAndImprovesOther(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	base := syntheticLog(t, true, true, false)
	incoming := shiftedLog(t, syntheticLog(t, false, true, true), 2*time.Second)
	path, a := analysisFile(t, dir, "baseline.log", base)
	other, b := analysisFile(t, dir, "new.log", incoming)
	if a.NightID != b.NightID {
		t.Fatal("fixture identities")
	}
	assembler, e := newFightAssembler(dir, path, a)
	if e != nil {
		t.Fatal(e)
	}
	if e = assembler.consider(ctx, other, b); e != nil {
		t.Fatal(e)
	}
	result, changed, e := assembler.compose(ctx)
	if e != nil || !changed {
		t.Fatalf("compose changed=%v %v", changed, e)
	}
	raw, e := os.ReadFile(result)
	if e != nil {
		t.Fatal(e)
	}
	if bytes.Count(raw, []byte("SPELL_DAMAGE")) != 2 {
		t.Fatal("lost baseline fight or incoming improvement")
	}
	if bytes.Contains(raw, []byte("19:03:32")) {
		t.Fatal("incoming clock was not aligned")
	}
	_, merged := analysisFile(t, dir, "checked.log", raw)
	if !assembler.accepts(merged) {
		t.Fatal("selected per-boss damage/healing/death guard changed")
	}
	tampered := merged
	tampered.spans = append([]fightSpan{}, merged.spans...)
	tampered.spans[0].Safety = "different"
	if assembler.accepts(tampered) {
		t.Fatal("per-boss guard accepted different damage/healing/deaths")
	}
	if merged.NightID != a.NightID || len(merged.spans) != 2 {
		t.Fatal("merged identity or segments changed")
	}
	for i, s := range merged.spans {
		if s.CoverageSum != max(a.spans[i].CoverageSum, b.spans[i].CoverageSum) {
			t.Fatal("a selected fight lost coverage")
		}
	}
	again, changed, e := assembler.compose(ctx)
	if e != nil || !changed {
		t.Fatal(e)
	}
	same, _ := os.ReadFile(again)
	if !bytes.Equal(raw, same) {
		t.Fatal("nondeterministic composition")
	}
}
func TestBaselineCompositionEqualOrWeakerKeepsExactBytes(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	raw := syntheticLog(t, true, true)
	path, a := analysisFile(t, dir, "baseline.log", raw)
	other, b := analysisFile(t, dir, "new.log", syntheticLog(t, false, true))
	assembler, e := newFightAssembler(dir, path, a)
	if e != nil {
		t.Fatal(e)
	}
	if e = assembler.consider(ctx, other, b); e != nil {
		t.Fatal(e)
	}
	result, changed, e := assembler.compose(ctx)
	if e != nil || changed || result != path {
		t.Fatalf("unnecessary rewrite: %v %v", changed, e)
	}
}
