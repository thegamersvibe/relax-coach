package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// B1 (MANI-VERDICTS PART 2b): with the hosted card requiring a flask, a flask
// taken between two raid runs must not make the worker's trimmed copy of the
// last run differ from the source night, or the worker refuses to publish.
// Since scoring 1.13.0 a flask drunk outside after the first raid credits the
// later run, in the source and in the copy. The app, the worker source and
// the trimmed copy must give the same Preparation, pinned per shape, and
// the trimmed copy must be equivalent to the source and read back as one run.
//
// Shapes (synthetic flask 900101, d16gConfig):
//   - inside-before-first, outside-short-trip, other-raid-no-flask: controls;
//   - other-raid-20s: flask outside, 100 ms before zoning into another raid;
//   - outside-long-trip: flask outside, back in the same raid after 31 min;
//   - inside-after-last-boss: flask inside raid A after its last
//     ENCOUNTER_END, before zoning out; then another raid;
//   - gap-flask-then-removed: like other-raid-20s, but the flask's
//     SPELL_AURA_REMOVED comes before the zone-in;
//   - header-in-gap: exit, outside flask, a new log header (a reload), then
//     another raid: the source cuts at the header, the copy's skip stops there;
//   - header-then-flask: exit, a new header, then the flask before another
//     raid: after a header the flask is the new night's prelude, on both sides.
func TestB1TrimEquivalentAcrossRunGaps(t *testing.T) {
	c := d16gConfig(t)
	const none, met = "flask met 0 missing 1, Preparation 25.0", "flask met 1 missing 0, Preparation 50.0"
	want := map[string]string{
		// controls, as at e96fcd9d; the same raid within the re-entry gap is one run (two pulls)
		"inside-before-first": "flask met 1 missing 0, Preparation 50.0 | flask met 1 missing 0, Preparation 75.0",
		"outside-short-trip":  "flask met 0 missing 1, Preparation 50.0 | flask met 1 missing 0, Preparation 50.0",
		"other-raid-no-flask": none,
		// scoring 1.13.0: read outside since the exit, and still on
		"other-raid-20s":         met,
		"outside-long-trip":      met,
		"gap-flask-then-removed": none,
		"inside-after-last-boss": none, // inside run 1's range, cleared at the boundary
		"header-in-gap":          none,
		"header-then-flask":      met,
	}
	for _, k := range []string{"inside-before-first", "outside-short-trip", "other-raid-no-flask", "other-raid-20s", "outside-long-trip", "inside-after-last-boss", "gap-flask-then-removed", "header-in-gap", "header-then-flask"} {
		t.Run(k, func(t *testing.T) {
			raw := b1Wire(t, k)
			ctx := context.Background()
			runs, err := Analyze(ctx, bytes.NewReader(raw), c)
			if err != nil || len(runs) == 0 {
				t.Fatalf("source: %d runs, %v", len(runs), err)
			}
			last := runs[len(runs)-1]
			pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
			if err != nil || len(pages) == 0 {
				t.Fatalf("app: %d pages, %v", len(pages), err)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "source.log")
			if err := os.WriteFile(src, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			path, err := trimNight(ctx, dir, src, last)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			trimmed, err := Analyze(ctx, bytes.NewReader(b), c)
			if err != nil {
				t.Fatalf("trimmed: %v", err)
			}
			eq := trimmedNightEquivalent(last, trimmed)
			tp := "none"
			if len(trimmed) > 0 {
				tp = b1Prep(t, trimmed[len(trimmed)-1].Night.Bytes)
			}
			sp, ap := b1Prep(t, last.Night.Bytes), b1Prep(t, pages[len(pages)-1].NightFile.Bytes)
			t.Logf("B1 | %s | runs %d (trimmed %d) | source %s | app %s | trimmed %s | eq %v", k, len(runs), len(trimmed), sp, ap, tp, eq)
			for name, got := range map[string]string{"source": sp, "app": ap, "trimmed": tp} {
				if got != want[k] {
					t.Errorf("%s: %s, want %s", name, got, want[k])
				}
			}
			if len(trimmed) != 1 {
				t.Errorf("the trimmed copy reads back as %d runs, want 1", len(trimmed))
			}
			if eq != nil {
				t.Errorf("worker would refuse the night: %v", eq)
			}
		})
	}
}

func b1Wire(t *testing.T, k string) []byte {
	l := newClockLog(t)
	p := l.p
	aura := func(ms int64, event string) {
		a := append(fixture.Actor(p), fixture.Actor(p)...)
		l.line(ms, event, append(a, "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
	// One boss pull; the combatant info lists an aura (71) that is not the flask.
	boss := func(ms, inst, id, diff int64) {
		name := fixture.Text("Practice Keeper")
		d := fixture.Number(diff)
		l.line(ms, "ENCOUNTER_START", fixture.Number(id), name, d, "20", fixture.Number(inst))
		l.line(ms+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: p.ID, SpellID: 71, Stacks: 1}}})...)
		hit := append(fixture.Actor(p), fixture.Actor(l.boss)...)
		hit = append(hit, "20569", fixture.Text("Practice Attack"), "0x1")
		l.line(ms+1000, "SPELL_CAST_SUCCESS", hit...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		l.line(ms+1100, "SPELL_DAMAGE", append(hit, "87", "87", "-1", "1", "0", "0", "0", "0", "0", "0", "ST")...)
		swing := append(fixture.Actor(l.boss), fixture.Actor(p)...)
		l.line(ms+2000, "SWING_DAMAGE_LANDED", append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")...)
		l.line(ms+60000, "ENCOUNTER_END", fixture.Number(id), name, d, "20", "1", "60000")
	}
	l.header(0)
	l.zone(1, 2981, "Summit", 242)
	if k == "inside-before-first" {
		aura(500, "SPELL_AURA_APPLIED")
	}
	boss(1000, 2981, 3337, 242) // ENCOUNTER_END at 61000
	if k == "inside-after-last-boss" {
		aura(65000, "SPELL_AURA_APPLIED") // inside raid A, after its last boss
	}
	l.zone(70000, 1, "Town", 0)
	back, inst, diff := int64(670000), int64(2981), int64(242) // same raid after 10 min
	switch k {
	case "outside-long-trip":
		back = 1930000 // same raid after 31 min
	case "other-raid-20s", "other-raid-no-flask", "inside-after-last-boss", "gap-flask-then-removed", "header-in-gap", "header-then-flask":
		back, inst, diff = 90000, 3052, 243
	}
	switch k {
	case "outside-short-trip", "outside-long-trip", "other-raid-20s":
		aura(back-100, "SPELL_AURA_APPLIED")
	case "gap-flask-then-removed":
		aura(back-100, "SPELL_AURA_APPLIED")
		aura(back-50, "SPELL_AURA_REMOVED")
	case "header-in-gap":
		aura(back-200, "SPELL_AURA_APPLIED")
		l.header(back - 100) // a reload: a new log header
	case "header-then-flask":
		l.header(back - 200)
		aura(back-100, "SPELL_AURA_APPLIED")
	}
	l.zone(back, inst, "Practice B", diff)
	boss(back+1000, inst, 3345, diff)
	l.zone(back+160000, 0, "Town", 0)
	return l.b.Bytes()
}

// b1Prep is d16gPrep with the rows in a fixed order (sorted), so a night with
// two pulls compares as one string.
func b1Prep(t *testing.T, b []byte) string {
	t.Helper()
	var doc struct {
		Players map[string]struct {
			Fights map[string]struct {
				Parts map[string]struct {
					Score    float64
					Evidence struct{ Counts map[string]int64 }
				}
			}
		}
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, pl := range doc.Players {
		for _, f := range pl.Fights {
			if v, ok := f.Parts["preparation"]; ok {
				rows = append(rows, fmt.Sprintf("flask met %d missing %d, Preparation %.1f", v.Evidence.Counts["prep_items_met"], v.Evidence.Counts["prep_missing.flask"], v.Score))
			}
		}
	}
	slices.Sort(rows)
	return strings.Join(rows, " | ")
}

// TestB1TrimEveryRunOfThreeRuns trims EVERY run of a three-run night (مانع's
// K review): A (Hyjal), outside, B, outside, C. Only two raids are listed, so C
// is Hyjal again after The Barrow Deeps, a different raid from B.
//   - M1: the outside flask comes before B (another raid);
//   - M2: the outside flask comes before C;
//   - M3: as M1, but B is A re-entered after 31 min, and C is The Barrow Deeps.
//
// Bosses: A pulls 3337, B 3345, C 3338. B pulls 3345 in M3 too, as the
// two-run outside-long-trip shape does: when B re-pulls A's 3337 after the
// 31 min re-entry, the worker refuses B as "night identity changes when
// trimmed" before and after R9 (reported in tail L2, not this guard).
//
// Each run's copy reads back as one run, equivalent to the source, and source =
// app = trimmed: the flask credits the run it was drunk before (scoring
// 1.13.0), and no other. The middle run's copy holds none of run C's lines.
func TestB1TrimEveryRunOfThreeRuns(t *testing.T) {
	c := d16gConfig(t)
	// Without a flask this card scores Preparation 50.0 on encounters 3337 and
	// 3338 and 25.0 on 3345, as in the two-run shapes above (the last run there
	// pulls 3345); the flask adds 25.
	const p50, p25 = "flask met 0 missing 1, Preparation 50.0", "flask met 0 missing 1, Preparation 25.0"
	const met75, met50 = "flask met 1 missing 0, Preparation 75.0", "flask met 1 missing 0, Preparation 50.0"
	want := map[string][3]string{
		"M1": {p50, met50, p50},
		"M2": {p50, p25, met75},
		"M3": {p50, met50, p50},
	}
	for _, k := range []string{"M1", "M2", "M3"} {
		t.Run(k, func(t *testing.T) {
			raw, cStart := b1Wire3(t, k)
			ctx := context.Background()
			runs, err := Analyze(ctx, bytes.NewReader(raw), c)
			if err != nil || len(runs) != 3 {
				t.Fatalf("source: %d runs, %v", len(runs), err)
			}
			pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
			if err != nil || len(pages) != 3 {
				t.Fatalf("app: %d pages, %v", len(pages), err)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "source.log")
			if err := os.WriteFile(src, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			for i, run := range runs {
				path, err := trimNight(ctx, t.TempDir(), src, run)
				if err != nil {
					t.Fatal(err)
				}
				b, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				trimmed, err := Analyze(ctx, bytes.NewReader(b), c)
				if err != nil {
					t.Fatalf("run %d trimmed: %v", i, err)
				}
				eq := trimmedNightEquivalent(run, trimmed)
				tp := "none"
				if len(trimmed) > 0 {
					tp = b1Prep(t, trimmed[len(trimmed)-1].Night.Bytes)
				}
				sp, ap := b1Prep(t, run.Night.Bytes), b1Prep(t, pages[i].NightFile.Bytes)
				t.Logf("B1x3 | %s | run %d | trimmed runs %d | source %s | app %s | trimmed %s | eq %v", k, i, len(trimmed), sp, ap, tp, eq)
				if len(trimmed) != 1 {
					t.Errorf("run %d: the trimmed copy reads back as %d runs, want 1", i, len(trimmed))
				}
				if eq != nil {
					t.Errorf("run %d: worker would refuse the night: %v", i, eq)
				}
				for name, got := range map[string]string{"source": sp, "app": ap, "trimmed": tp} {
					if got != want[k][i] {
						t.Errorf("run %d %s: %s, want %s", i, name, got, want[k][i])
					}
				}
				if i == 1 && k == "M1" && bytes.Contains(b, raw[cStart:]) {
					t.Error("the middle run's copy holds run C's lines")
				}
				if i == 1 && bytes.Contains(b, []byte("ENCOUNTER_START,3338,")) {
					t.Error("the middle run's copy holds run C's encounter")
				}
			}
		})
	}
}

// b1Wire3 builds the three-run shapes; cStart is the byte where run C's
// zone-in starts.
func b1Wire3(t *testing.T, k string) ([]byte, int) {
	l := newClockLog(t)
	p := l.p
	aura := func(ms int64) {
		a := append(fixture.Actor(p), fixture.Actor(p)...)
		l.line(ms, "SPELL_AURA_APPLIED", append(a, "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
	boss := func(ms, inst, id, diff int64) {
		name := fixture.Text("Practice Keeper")
		d := fixture.Number(diff)
		l.line(ms, "ENCOUNTER_START", fixture.Number(id), name, d, "20", fixture.Number(inst))
		l.line(ms+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: p.ID, SpellID: 71, Stacks: 1}}})...)
		hit := append(fixture.Actor(p), fixture.Actor(l.boss)...)
		hit = append(hit, "20569", fixture.Text("Practice Attack"), "0x1")
		l.line(ms+1000, "SPELL_CAST_SUCCESS", hit...)
		hit = append(hit, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		l.line(ms+1100, "SPELL_DAMAGE", append(hit, "87", "87", "-1", "1", "0", "0", "0", "0", "0", "0", "ST")...)
		swing := append(fixture.Actor(l.boss), fixture.Actor(p)...)
		l.line(ms+2000, "SWING_DAMAGE_LANDED", append(swing, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")...)
		l.line(ms+60000, "ENCOUNTER_END", fixture.Number(id), name, d, "20", "1", "60000")
	}
	l.header(0)
	l.zone(1, 2981, "Summit", 242)
	boss(1000, 2981, 3337, 242)
	l.zone(70000, 1, "Town", 0)
	// B: another raid after 20 s, or (M3) Hyjal re-entered after 31 min.
	bAt, bInst, bName, bDiff, bID := int64(90000), int64(3052), "Practice B", int64(243), int64(3345)
	if k == "M3" {
		bAt, bInst, bName, bDiff, bID = 1930000, 2981, "Summit", 242, 3345
	}
	if k == "M1" || k == "M3" {
		aura(bAt - 100)
	}
	l.zone(bAt, bInst, bName, bDiff)
	boss(bAt+1000, bInst, bID, bDiff)
	l.zone(bAt+70000, 1, "Town", 0)
	// C: a raid other than B, 20 s later.
	cAt, cInst, cName, cDiff, cID := bAt+90000, int64(2981), "Summit", int64(242), int64(3338)
	if k == "M3" {
		cInst, cName, cDiff, cID = 3052, "Practice B", 243, 3338
	}
	if k == "M2" {
		aura(cAt - 100)
	}
	cStart := l.b.Len()
	l.zone(cAt, cInst, cName, cDiff)
	boss(cAt+1000, cInst, cID, cDiff)
	l.zone(cAt+160000, 0, "Town", 0)
	return l.b.Bytes(), cStart
}
