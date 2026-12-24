package raidworker

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A buff counts at a pull if its "applied" line comes, in file order, after
// the last point that cleared preparation (leaving an instance that has a
// difficulty and not rejoining it within 30 minutes, or a log header that ends
// a run), and no removal line follows. The trimmed copy carries those lines.
// Every worker run of each log: app = source = copy = want.
func TestFlaskBetweenRaids(t *testing.T) {
	const (
		a0    = "flask met 0 missing 1, Preparation 50.0" // Hyjal boss 3337 or 3338
		a1    = "flask met 1 missing 0, Preparation 75.0"
		b0    = "flask met 0 missing 1, Preparation 25.0" // raid B, boss 3345
		b1    = "flask met 1 missing 0, Preparation 50.0"
		world = "flask met 0 missing 0, Preparation 0.0" // the outdoor Warden
	)
	for _, tc := range []struct {
		name, steps string
		want        []string
	}{
		// The table of cases.
		{"raid, town, flask, raid", "A 0 f B", []string{a0, b1}},
		{"raid, town map, flask, raid", "A m f B", []string{a0, b1}},
		{"raid, dungeon without fights, town, flask, raid", "A 0 D 0 f B", []string{a0, b1}},
		{"raid, exit, outdoor area, flask, raid", "A 0 m f B", []string{a0, b1}},
		{"raid, exit, outdoor area without difficulty, flask, raid", "A 0 x f B", []string{a0, b1}},
		{"world boss, town, flask, raid", "W 0 f B", []string{world, b1}},
		{"world boss on its map, town, flask, raid", "m W 0 f B", []string{world, b1}},
		{"same raid after 31 minutes, flask between", "A 0 long f A2", []string{a0, a1}},
		{"flask during an outdoor run, then raid", "m h f B", []string{b1}},
		{"flask after an outdoor run, then raid", "m h 0 f B", []string{b1}},
		{"flask inside raid A, then raid B", "A f 0 B", []string{a0, b0}},
		{"raid, flask in town, header, raid", "A 0 f H B", []string{a0, b0}},
		// Its edges.
		{"flask before raid A, then raid B", "f A 0 B", []string{a1, b0}},
		{"flask in town removed again", "A 0 f r B", []string{a0, b0}},
		{"flask of raid A refreshed in town", "f A 0 F B", []string{a1, b1}},
		{"header, then flask in town", "A 0 H 0 f B", []string{a0, b1}},
		{"back in the same raid, then raid B", "A 0 f A2 0 B", []string{a0 + " | " + a1, b0}},
		{"back by a pull alone, then raid B", "A 0 f P2 0 B", []string{a0 + " | " + a1, b0}},
		{"flask before B does not reach a third raid", "A 0 f B 0 A2", []string{a0, b1, a0}},
		{"flask before a dungeon without fights", "A 0 f D 0 B", []string{a0, b1}},
		{"raid B entered by its pull alone", "A 0 f PB", []string{a0, b1}},
		// Any line read inside the dungeon opens a run there, so leaving clears.
		{"flask runs out in a dungeon without fights", "A 0 f D r 0 B", []string{a0, b0}},
		{"another buff in a dungeon without fights", "A 0 f D u 0 B", []string{a0, b0}},
		{"combatant line in a dungeon without fights", "A 0 f D c 0 B", []string{a0, b0}},
		// No zone line between two pulls on two maps: two runs, but no exit, so
		// every buff seen stays open (#162).
		{"dungeon pull, flask, raid pull", "0 S f P2", []string{a1}},
		{"header, dungeon pull, flask, raid pull", "S f P2", []string{a1}},
		{"raid pull, flask, other raid's pull", "0 P1 f PB", []string{a0, b1}},
		{"header, raid pull, flask, other raid's pull", "P1 f PB", []string{a0, b1}},
		{"flask before both pulls", "0 f P1 PB", []string{a1, b1}},
		{"flask between pulls runs out", "0 P1 f r PB", []string{a0, b0}},
		{"flask between pulls, then an exit", "0 P1 f PB 0 A2", []string{a0, b1, a0}},
		// Refused before this rule: the source counted the flask, the copy
		// lost it (AST-N).
		{"map-noexit", "m h 0- f B", []string{b1}},
		{"map-aura-inside", "m h f 0 B", []string{b1}},
		{"map-inferred-nonzero", "Q 9 f B", []string{a0, b1}},
		{"Q.m.f.B", "Q m f B", []string{a0, b1}},
		{"Q.9.f.B", "Q 9 f B", []string{a0, b1}},
		{"Q.9.o.x.f.B", "Q 9 W x f B", []string{world + " | " + a0, b1}},
		{"Q.9.o.x.0.f.B", "Q 9 W x 0 f B", []string{world + " | " + a0, b1}},
		{"Q.9.o.x.c.f.B", "Q 9 W x c f B", []string{world + " | " + a0, b1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b1TrimEveryRun(t, flaskWire(t, tc.steps), d16gConfig(t), tc.steps, tc.want)
		})
	}
}

// flaskWire writes one log: a header, then the steps.
func flaskWire(t *testing.T, steps string) []byte {
	t.Helper()
	l := newClockLog(t)
	l.header(0)
	ms := int64(1000)
	hit := func(at int64) {
		a := append(fixture.Actor(l.p), fixture.Actor(l.boss)...)
		a = append(a, "20569", fixture.Text("Practice Attack"), "0x1")
		l.line(at, "SPELL_CAST_SUCCESS", a...)
		a = append(a, fixture.Advanced(model.Event{InfoUnit: l.boss.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		l.line(at+100, "SPELL_DAMAGE", append(a, "87", "87", "-1", "1", "0", "0", "0", "0", "0", "0", "ST")...)
	}
	// The combatant info lists an aura (71) that is not the flask.
	info := func(at int64) {
		l.line(at, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: l.p.ID, Stats: make([]int64, 24), Auras: []model.Aura{{CasterID: l.p.ID, SpellID: 71, Stacks: 1}}})...)
	}
	boss := func(inst, id, diff int64) {
		name, d := fixture.Text("Practice Keeper"), fixture.Number(diff)
		l.line(ms, "ENCOUNTER_START", fixture.Number(id), name, d, "20", fixture.Number(inst))
		info(ms + 1)
		hit(ms + 1000)
		l.line(ms+2000, "SWING_DAMAGE_LANDED", append(append(fixture.Actor(l.boss), fixture.Actor(l.p)...), "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")...)
		l.line(ms+60000, "ENCOUNTER_END", fixture.Number(id), name, d, "20", "1", "60000")
		ms += 60000
	}
	zone := func(id, diff int64) {
		l.zone(ms, id, "Zone", diff)
		ms += 1000
	}
	flask := func(event string) {
		l.line(ms, event, append(append(fixture.Actor(l.p), fixture.Actor(l.p)...), "900101", fixture.Text("Synthetic Flask"), "0x1", "BUFF")...)
	}
	for _, s := range strings.Fields(steps) {
		switch s {
		case "A": // raid A with one boss
			zone(2981, 242)
			boss(2981, 3337, 242)
		case "A2": // raid A again
			zone(2981, 242)
			boss(2981, 3338, 242)
		case "A0": // back in raid A, nothing pulled
			zone(2981, 242)
		case "P1": // raid A's first boss, no zone line
			boss(2981, 3337, 242)
		case "S": // a listed dungeon's boss, no zone line
			boss(33, 700001, 1)
		case "z": // an open-world map with a raid's difficulty
			zone(1, 243)
		case "P2": // raid A again, no zone line
			boss(2981, 3338, 242)
		case "B": // raid B with one boss
			zone(3052, 243)
			boss(3052, 3345, 243)
		case "PB": // raid B, no zone line
			boss(3052, 3345, 243)
		case "Q": // a pull on map 1 without difficulty: inferred instance
			boss(1, 700009, 0)
		case "W": // the outdoor boss (map 1, difficulty 1)
			l.wardenPull(ms)
			ms += 60000
		case "D":
			zone(555, 1)
		case "0":
			zone(0, 0)
		case "0-": // no exit line
		case "m":
			zone(1, 0)
		case "9":
			zone(9, 0)
		case "x":
			zone(555, 0)
		case "h": // trash
			hit(ms)
		case "c":
			info(ms)
		case "f":
			flask("SPELL_AURA_APPLIED")
		case "F":
			flask("SPELL_AURA_REFRESH")
		case "r":
			flask("SPELL_AURA_REMOVED")
		case "u": // a buff outside the catalogue
			l.line(ms, "SPELL_AURA_APPLIED", append(append(fixture.Actor(l.p), fixture.Actor(l.p)...), "900199", fixture.Text("Synthetic Blessing"), "0x1", "BUFF")...)
		case "H":
			l.header(ms)
		case "long":
			ms += 31 * 60000
		default:
			t.Fatal("step", s)
		}
		ms += 1000
	}
	l.zone(ms, 0, "Depart", 0)
	return l.b.Bytes()
}
