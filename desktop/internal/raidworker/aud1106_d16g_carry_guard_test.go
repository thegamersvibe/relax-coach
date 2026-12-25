package raidworker

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// COMPILED D16g (ruling R3: the flask carry across a raid-run boundary leaves
// 1.10.6). Two shapes where a carry that compares clocks instead of input
// order, or that the worker's trim cannot reproduce, breaks the night:
//   - implicit: no zone line before the first raid; the flask is applied
//     outside, just before re-entering the same raid ~30 min later. The
//     worker trims an inferred instance from the zone line; the copy carries
//     the flask line before it, and the flask counts (scoring 1.13.0).
//   - reverse: the flask is applied inside the first raid, stamped 1 ms
//     after the exit line that follows it; the next run is another raid.
//
// For both, the app, the worker source and the trimmed copy must give the
// same Preparation (reverse: no flask credit on the second raid) and the
// trimmed night must equal the source, or the worker refuses to publish.
func TestD16gCarryGuard(t *testing.T) {
	c := d16gConfig(t)
	for _, k := range []string{"implicit", "reverse"} {
		t.Run(k, func(t *testing.T) {
			raw := d16gWire(t, k)
			ctx := context.Background()
			read := func(data []byte, want int) []Analysis {
				t.Helper()
				runs, err := Analyze(ctx, bytes.NewReader(data), c)
				if err != nil || len(runs) != want {
					t.Fatalf("%d runs, %v", len(runs), err)
				}
				return runs
			}
			runs := read(raw, 2) // two raid runs in the source
			source := runs[len(runs)-1]
			pages, err := pipeline.ReadPages(bytes.NewReader(raw), nil, c, pipeline.Options{})
			if err != nil || len(pages) != len(runs) {
				t.Fatalf("pages %d/%d %v", len(pages), len(runs), err)
			}
			dir := t.TempDir()
			src := filepath.Join(dir, "source.log")
			if err := os.WriteFile(src, raw, 0o600); err != nil {
				t.Fatal(err)
			}
			path, err := trimNight(ctx, dir, src, source)
			if err != nil {
				t.Fatal(err)
			}
			b, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			trimmed := read(b, 1) // the trimmed copy of the second run
			want := map[string]string{
				"implicit": "1 row, flask met 1 missing 0, Preparation 50.0",
				"reverse":  "1 row, flask met 0 missing 1, Preparation 25.0",
			}[k]
			for name, night := range map[string][]byte{
				"app":     pages[len(pages)-1].NightFile.Bytes,
				"source":  source.Night.Bytes,
				"trimmed": trimmed[len(trimmed)-1].Night.Bytes,
			} {
				if got := d16gPrep(t, night); got != want {
					t.Errorf("%s: %s, want %s", name, got, want)
				}
			}
			if err := trimmedNightEquivalent(source, trimmed); err != nil {
				t.Errorf("worker would refuse the night: %v", err)
			}
		})
	}
}

// The hosted prep card with a required flask (900101) for every role.
func d16gConfig(t *testing.T) cfg.Config {
	t.Helper()
	doc, err := os.ReadFile("../raid/cfg/testdata/hosted-rules/raid-prep-rules-v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(doc, &m); err != nil {
		t.Fatal(err)
	}
	for _, v := range m["roles"].(map[string]any) {
		v.(map[string]any)["flask"] = map[string]any{"required": true, "only": []int{900101}}
	}
	if doc, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	c, err := cfg.LoadHostedFS(os.DirFS("../../../rules/raid"), doc)
	if err != nil || !c.RulesSource().Hosted {
		t.Fatal("hosted card not loaded", err)
	}
	return c.Snapshot()
}

func d16gWire(t *testing.T, k string) []byte {
	l := newClockLog(t)
	p := l.p
	flask := func(ms int64) {
		a := append(fixture.Actor(p), fixture.Actor(p)...)
		l.line(ms, "SPELL_AURA_APPLIED", append(a, "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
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
	back, inst, diff := int64(1930000), int64(2981), int64(242)
	if k == "reverse" {
		l.zone(1, 2981, "Summit", 242)
	}
	boss(1000, 2981, 3337, 242)
	if k == "reverse" {
		flask(70001) // logged before the exit, stamped 1 ms after it
	}
	l.zone(70000, 1, "Town", 0)
	if k == "implicit" {
		flask(back - 100)
	} else {
		back, inst, diff = 90000, 3052, 243
	}
	l.zone(back, inst, "Practice B", diff)
	boss(back+1000, inst, 3345, diff)
	l.zone(back+160000, 0, "Town", 0)
	return l.b.Bytes()
}

// The one Preparation row of the second raid's night file.
func d16gPrep(t *testing.T, b []byte) string {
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
	if len(rows) != 1 {
		return fmt.Sprintf("%d rows %v", len(rows), rows)
	}
	return "1 row, " + rows[0]
}
