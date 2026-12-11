package raidworker

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fixture"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

const outdoorTrash = "Field Boar" // outdoor trash name; never in a night

// How the group goes back into the instance after an open-world exit.
type inferredReturn struct {
	byEncounter   bool // the boss pull alone names the instance (no zone-in)
	away          bool // one exit, back after ReentryGapMs (a second run)
	outdoorCombat bool // outdoor trash between the exit and the return
}

// Independently invented wire rows, never a captured or anonymized player
// log. The log starts inside the instance with no zone line (the instance is
// inferred from the first ENCOUNTER_START), and the group leaves by an
// open-world map line (map 1, difficulty 0), maybe fighting outdoor trash
// there. It goes back twice within ReentryGapMs, or once after it (away).
func inferredInstanceLog(t *testing.T, ret inferredReturn) []byte {
	t.Helper()
	c := rules(t).Scoring.Fights
	var b bytes.Buffer
	at := time.Date(2026, 1, 2, 19, 0, 0, 0, time.UTC)
	line := func(ms int64, name string, f ...fixture.Field) {
		t.Helper()
		if err := fixture.Write(&b, at.Add(time.Duration(ms)*time.Millisecond), 0, name, f...); err != nil {
			t.Fatal(err)
		}
	}
	p := model.Actor{ID: "Player-999-FA001ABC", Name: "SampleA-TestRealm", Flags: 0x511}
	boss := model.Actor{ID: "Creature-0-0-0-0-700001-00000001", Name: "Practice Keeper", Flags: 0xa48}
	wild := model.Actor{ID: "Creature-0-0-0-0-700100-00000002", Name: outdoorTrash, Flags: 0xa48}
	hit := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "900001", fixture.Text("Practice Bolt"), "0x4")
		f = append(f, fixture.Advanced(model.Event{InfoUnit: dst.ID, HP: model.Some(9000), HPMax: model.Some(10000)})...)
		f = append(f, "87", "87", "-1", "4", "0", "0", "0", "0", "0", "0", "ST")
		line(ms, "SPELL_DAMAGE", f...)
	}
	swing := func(ms int64, src, dst model.Actor) {
		f := append(fixture.Actor(src), fixture.Actor(dst)...)
		f = append(f, "10", "10", "-1", "1", "0", "0", "0", "0", "0", "0")
		line(ms, "SWING_DAMAGE_LANDED", f...)
	}
	encounter := func(start int64, id int64) int64 {
		line(start, "ENCOUNTER_START", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "555")
		line(start+1, "COMBATANT_INFO", fixture.Combatant(model.Combatant{PlayerID: p.ID, Stats: make([]int64, 24)})...)
		hit(start+29000, p, boss)
		swing(start+30000, boss, p)
		line(start+60000, "ENCOUNTER_END", fixture.Number(id), fixture.Text("Practice Keeper"), "1", "40", "1", "60000")
		return start + 60000
	}
	line(0, "COMBAT_LOG_VERSION", "20", "ADVANCED_LOG_ENABLED", "1", "BUILD_VERSION", fixture.Text("1.15.8"), "PROJECT_ID", "2")
	end := encounter(1000, 700001) // no zone line: instance 555 is inferred
	ids, gap := []int64{700002, 700003}, c.ReentryGapMs/2
	if ret.away {
		ids, gap = ids[:1], c.ReentryGapMs+60000
	}
	for _, id := range ids {
		exit := end + 1000
		line(exit, "ZONE_CHANGE", "1", fixture.Text("Synthetic Slopes"), "0")
		if ret.outdoorCombat {
			hit(exit+5000, p, wild)
			swing(exit+6000, wild, p)
		}
		back := exit + gap
		if !ret.byEncounter {
			line(back, "ZONE_CHANGE", "555", fixture.Text("Synthetic Hall"), "1")
		}
		end = encounter(back+1000, id)
	}
	line(end+1000, "ZONE_CHANGE", "1", fixture.Text("Synthetic Slopes"), "0")
	return b.Bytes()
}

// The inferred run is one night with its three pulls and no outdoor trash,
// and its trimmed copy reads back as the source night.
func TestInferredInstanceRunTrims(t *testing.T) {
	for _, tc := range []struct {
		name string
		ret  inferredReturn
	}{
		{"zone_returns", inferredReturn{outdoorCombat: true}},
		{"encounter_returns", inferredReturn{byEncounter: true, outdoorCombat: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := inferredInstanceLog(t, tc.ret)
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 1 {
				t.Fatalf("runs=%d want 1 err=%v", len(runs), err)
			}
			run := runs[0]
			if run.Bosses != 3 || bytes.Contains(run.Night.Bytes, []byte(outdoorTrash)) {
				t.Fatalf("bosses=%d, or outdoor trash in the night", run.Bosses)
			}
			_, reparsed := trimAndReparse(t, raw, run)
			if err := trimmedNightEquivalent(run, reparsed); err != nil {
				t.Fatalf("%v (trimmed copy parses as %d runs)", err, len(reparsed))
			}
			assertWholeNightEqual(t, run, reparsed[0])
		})
	}
}

// An inferred run of a listed instance (2981 here; a pull alone opens a new
// run only for a listed one) that the group leaves for longer than
// ReentryGapMs: the
// trimmed copy of the next run cannot start outside, because no source line
// puts a parser outside after an inferred instance (a lone map line after
// the header reads as an open-world run). With outdoor combat ahead of an
// encounter-only entry, the copy reads that combat into the run, so the
// equivalence check refuses that night (fail closed) rather than publish a
// different one. Without outdoor combat, or with a zone-in, it reads back.
func TestInferredInstanceRunAwayTrims(t *testing.T) {
	for _, tc := range []struct {
		name    string
		ret     inferredReturn
		refused bool // the second run's trimmed copy
	}{
		{"encounter_entry/outdoor_combat", inferredReturn{byEncounter: true, away: true, outdoorCombat: true}, true},
		{"encounter_entry/quiet", inferredReturn{byEncounter: true, away: true}, false},
		{"zone_entry/outdoor_combat", inferredReturn{away: true, outdoorCombat: true}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			raw := listedHall(t, inferredInstanceLog(t, tc.ret))
			runs, err := Analyze(context.Background(), bytes.NewReader(raw), rules(t))
			if err != nil || len(runs) != 2 {
				t.Fatalf("runs=%d want 2 err=%v", len(runs), err)
			}
			for i, run := range runs {
				if run.Bosses != 1 || bytes.Contains(run.Night.Bytes, []byte(outdoorTrash)) {
					t.Fatalf("run %d: bosses=%d, or outdoor trash in the night", i, run.Bosses)
				}
				_, reparsed := trimAndReparse(t, raw, run)
				err := trimmedNightEquivalent(run, reparsed)
				if refused := i == 1 && tc.refused; refused {
					if err == nil {
						t.Fatalf("run %d: the trimmed copy was accepted", i)
					}
					continue
				}
				if err != nil {
					t.Fatalf("run %d: %v (trimmed copy parses as %d runs)", i, err, len(reparsed))
				}
				assertWholeNightEqual(t, run, reparsed[0])
			}
		})
	}
}
