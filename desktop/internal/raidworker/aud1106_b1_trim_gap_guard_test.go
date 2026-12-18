package raidworker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// B1 (MANI-VERDICTS PART 2b): with the hosted card requiring a flask, a flask
// taken between two raid runs must not make the worker's trimmed copy of the
// last run differ from the source night, or the worker refuses to publish.
// This guard asserts only that the trim stays equivalent and reads back as one
// run. Which Preparation is right (flask met or missing) is the fix's ruling,
// so the prep rows are logged, not asserted.
//
// Shapes (synthetic flask 900101, d16gConfig):
//   - inside-before-first, outside-short-trip, other-raid-no-flask: controls;
//   - other-raid-20s: flask outside, 100 ms before zoning into another raid;
//   - outside-long-trip: flask outside, back in the same raid after 31 min;
//   - inside-after-last-boss: flask inside raid A after its last
//     ENCOUNTER_END, before zoning out; then another raid;
//   - gap-flask-then-removed: like other-raid-20s, but the flask's
//     SPELL_AURA_REMOVED comes before the zone-in.
func TestB1TrimEquivalentAcrossRunGaps(t *testing.T) {
	c := d16gConfig(t)
	for _, k := range []string{"inside-before-first", "outside-short-trip", "other-raid-no-flask", "other-raid-20s", "outside-long-trip", "inside-after-last-boss", "gap-flask-then-removed"} {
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
				tp = d16gPrep(t, trimmed[len(trimmed)-1].Night.Bytes)
			}
			t.Logf("B1 | %s | runs %d (trimmed %d) | source %s | app %s | trimmed %s | eq %v", k, len(runs), len(trimmed),
				d16gPrep(t, last.Night.Bytes), d16gPrep(t, pages[len(pages)-1].NightFile.Bytes), tp, eq)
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
	case "other-raid-20s", "other-raid-no-flask", "inside-after-last-boss", "gap-flask-then-removed":
		back, inst, diff = 90000, 3052, 243
	}
	switch k {
	case "outside-short-trip", "outside-long-trip", "other-raid-20s":
		aura(back-100, "SPELL_AURA_APPLIED")
	case "gap-flask-then-removed":
		aura(back-100, "SPELL_AURA_APPLIED")
		aura(back-50, "SPELL_AURA_REMOVED")
	}
	l.zone(back, inst, "Practice B", diff)
	boss(back+1000, inst, 3345, diff)
	l.zone(back+160000, 0, "Town", 0)
	return l.b.Bytes()
}
