package pipeline

import (
	"bytes"
	"strconv"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/prepread"
)

// Synthetic A4 parity (EXTRACTION-CONTRACT v1 section 8.12, synthetic arm):
// one build scores a two-raid night (plus a dungeon) twice, once with a full
// invented RelaxRaid store and once with the excerpt the upload would carry,
// and the two must agree on every raid night file byte for byte (the night
// file carries Prep's reports, matches and window). The store carries every kind of noise the
// excerpt must drop without changing a score: receipts just outside each
// window, reports from a name in no run, an older day, ranks and settings.
// The real-data arm is not exercisable: the only real save holds 0 prep nights
// (see TestRaidUploadOnlyRealEmptyStoreFixture in the root package).
func TestPrepExcerptParityFullStoreVsExcerpt(t *testing.T) {
	// Runs more than the 2 h lookback apart: a report in two runs' windows is
	// ambiguous and omitted by contract, which the full store would not do.
	const raid2Ms = 4 * 3600 * 1000
	raw := syntheticNightLog(t, 0, []pullSpec{
		{555, 700001, 40, 2000, true, true},
		{556, 700002, 40, raid2Ms, true, true},
		{329, 700004, 5, 2 * raid2Ms, true, true},
	})
	refs, err := NightIDs(bytes.NewReader(raw), testConfig(t), Options{})
	if err != nil || len(refs) != 2 {
		t.Fatalf("refs %d %v", len(refs), err)
	}
	ids := []string{refs[0].ID, refs[1].ID}
	runs, _, err := PrepScope(bytes.NewReader(raw), testConfig(t), Options{}, ids)
	if err != nil {
		t.Fatal(err)
	}
	var declared []prepread.ExcerptRun
	for _, r := range runs {
		if r.Declared {
			declared = append(declared, r)
		}
	}
	if len(declared) != 2 {
		t.Fatalf("declared runs %d", len(declared))
	}
	a, b := nightPlayerA.Name, nightPlayerB.Name
	var reports []scopeReport
	stock := func(n int) string { return "flask,13512," + strconv.Itoa(n) + ";potion,13444," + strconv.Itoa(20-n) }
	for i, r := range declared {
		lo, hi := r.FirstS-7200, r.LastS
		for k, at := range []int64{lo, lo + 600, r.FirstS - 1, r.FirstS, (r.FirstS + r.LastS) / 2, hi} {
			reports = append(reports, scopeReport{a, at, at, stock(1 + (k+i)%9)}, scopeReport{b, at, at, stock(2 + (k+i)%7)})
		}
		reports = append(reports,
			scopeReport{a, lo - 1, lo - 1, "flask,13512,17"},
			scopeReport{b, hi + 1, hi, "flask,13512,18"},
			scopeReport{"Outsider-TestRealm", r.FirstS, r.FirstS, "flask,13512,19"})
	}
	reports = append(reports, scopeReport{a, declared[0].FirstS - 3*86400, declared[0].FirstS - 3*86400, "flask,13512,16"})
	full := scopeSave(reports)
	cut, rep := prepread.Excerpt(full, runs)
	if cut == nil {
		t.Fatalf("no excerpt %+v", rep)
	}
	if rep.Bodies != 24 {
		t.Fatalf("excerpt retained %d bodies, want 24: %+v", rep.Bodies, rep)
	}
	t.Logf("parity: runs=%d declared=%d fullStore=%d excerpt=%d retainedBodies=%d storeReports=%d", len(runs), len(declared), len(full), len(cut), rep.Bodies, len(reports))

	fullPages, cutPages, nonePages := raidPages(t, raw, full), raidPages(t, raw, cut), raidPages(t, raw, nil)
	if len(fullPages) != 2 || len(cutPages) != 2 {
		t.Fatalf("raid pages full=%d excerpt=%d", len(fullPages), len(cutPages))
	}
	for name, want := range fullPages {
		if bytes.Equal(want, nonePages[name]) {
			t.Fatal("prep does not change a night file; parity would be vacuous")
		}
		if !bytes.Equal(cutPages[name], want) {
			t.Fatalf("night %s: excerpt scores differently from the full store", name)
		}
	}

}
