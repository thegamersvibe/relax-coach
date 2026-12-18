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
// Ruling R9 (S2): the copy reads a later run as the source does, so lines read
// outside before that run's zone-in credit nothing. The app, the worker source
// and the trimmed copy must give the same Preparation, pinned per shape, and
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
	const none = "flask met 0 missing 1, Preparation 25.0"
	want := map[string]string{
		// controls, as at e96fcd9d; the same raid within the re-entry gap is one run (two pulls)
		"inside-before-first": "flask met 1 missing 0, Preparation 50.0 | flask met 1 missing 0, Preparation 75.0",
		"outside-short-trip":  "flask met 0 missing 1, Preparation 50.0 | flask met 1 missing 0, Preparation 50.0",
		"other-raid-no-flask": none,
		// R9 (S2): nothing read outside before a later run's zone-in is credited
		"other-raid-20s":         none,
		"outside-long-trip":      none,
		"gap-flask-then-removed": none,
		"inside-after-last-boss": none, // inside run 1's range, cleared at the boundary
		"header-in-gap":          none,
		"header-then-flask":      "flask met 1 missing 0, Preparation 50.0",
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
