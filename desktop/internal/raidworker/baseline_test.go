package raidworker

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
)

func unzipForTest(t *testing.T, b []byte) []byte {
	t.Helper()
	z, e := gzip.NewReader(bytes.NewReader(b))
	if e != nil {
		t.Fatal(e)
	}
	defer z.Close()
	out, e := io.ReadAll(z)
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func TestBaselineSourcePreservesLostCoverageAndBestFights(t *testing.T) {
	baseRaw := syntheticLog(t, true, true, false)
	newRaw := shiftedLog(t, syntheticLog(t, false, true, true), 2e9)
	f := newFakeSite(t, baseRaw, newRaw)
	old := []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = old
	dir := t.TempDir()
	path, a := analysisFile(t, dir, "baseline.log", baseRaw)
	other, b := analysisFile(t, dir, "new.log", newRaw)
	x, e := newFightAssembler(dir, path, a)
	if e != nil {
		t.Fatal(e)
	}
	if e = x.consider(context.Background(), other, b); e != nil {
		t.Fatal(e)
	}
	composed, changed, e := x.compose(context.Background())
	if e != nil || !changed {
		t.Fatal(e)
	}
	raw, e := os.ReadFile(composed)
	if e != nil {
		t.Fatal(e)
	}
	raw = syntheticNightSegment(t, raw)
	_, selected := analysisFile(t, dir, "selected.log", raw)
	f.expected = selected.RawHash
	f.revision = selected.Revision
	s, e := Run(context.Background(), mergeConfig(t, f), io.Discard)
	if e != nil || s.Merged != 1 {
		t.Fatalf("baseline merge: %+v %v", s, e)
	}
	want := append(append([]string{}, old...), sum(newRaw))
	sort.Strings(want)
	if !reflect.DeepEqual(f.coverage, want) {
		t.Fatalf("lost old roots: %v", f.coverage)
	}
	z := f.blobs["/put/raw/read"]
	got := unzipForTest(t, z)
	if !bytes.Equal(got, raw) {
		t.Fatal("published bytes were not the baseline/new best-fight composition")
	}
	if len(f.reports) != 2 {
		t.Fatal("lost source report")
	}
}
func TestBaselineScoredRevisionChangeKeepsOriginalReceiptFence(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, false, false))
	f.reviseBaseline = true
	f.sources[0].Role = "baseline"
	f.sources[0].Coverage = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
	_, e := Run(context.Background(), mergeConfig(t, f), io.Discard)
	if e != ErrChanged || f.starts != 0 {
		t.Fatalf("re-signed away baseline revision fence: %v starts=%d", e, f.starts)
	}
}
func TestBaselineNonmemberCannotBeDroppedToPublish(t *testing.T) {
	f := newFakeSite(t, syntheticLog(t, true, false), syntheticLog(t, true, true), syntheticLog(t, false, false))
	f.sources[1].Role = "baseline"
	f.sources[1].Coverage = []string{strings.Repeat("c", 64), strings.Repeat("d", 64)}
	_, e := Run(context.Background(), mergeConfig(t, f), io.Discard)
	if e != ErrMembership || f.starts != 0 {
		t.Fatalf("baseline lost: %v starts=%d", e, f.starts)
	}
}
