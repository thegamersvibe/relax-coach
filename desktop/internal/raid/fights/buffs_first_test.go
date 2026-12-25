package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A run that opens with catalogue buff lines (the worker's copy of a run that
// another map's pull ended, or a log that starts with them), then a boss after
// a quiet stretch: the START is off the clock chain. A fight length reaching
// past the END's stamp makes the clock ambiguous only when the run ends before
// one of the fight's own lines. After any other opening line, and for a later
// boss, the rule of #166 stays as it is.
func TestBuffLinesBeforeTheFirstBoss(t *testing.T) {
	const flask, start = 900101, 60000
	aura := func(kind model.Kind, id int64) model.Event {
		return model.Event{Kind: kind, TimeMs: 1000, Src: alia, Dst: alia, SpellID: id, AuraType: "BUFF"}
	}
	on, debuff, onBoss := aura(model.AuraApplied, flask), aura(model.AuraApplied, flask), aura(model.AuraApplied, flask)
	debuff.AuraType, onBoss.Dst = "DEBUFF", giant
	type evs = []model.Event
	pull := instanceBoss(8, start, 43, 20)
	stop := pull[len(pull)-1].TimeMs
	at := func(ms int64) model.Event { return modeltest.At(ms).Info(model.Combatant{PlayerID: alia.ID}).Build() }
	for _, tc := range []struct {
		name      string
		first     evs
		over      int64 // the fight length past END minus START
		inFight   evs   // read just before the END
		after     evs
		ambiguous bool
	}{
		{"no buff", nil, 1, nil, nil, false},
		{"flask", evs{on}, 1, nil, nil, false},
		{"flask refreshed", evs{aura(model.AuraRefresh, flask)}, 500, nil, nil, false},
		{"flask, exact length", evs{on}, 0, nil, nil, false},
		{"flask, a line in the tail", evs{on}, 500, nil, evs{at(stop + 10)}, false},
		{"flask removed", evs{on, aura(model.AuraRemoved, flask)}, 1, nil, nil, true},
		{"another buff", evs{on, aura(model.AuraApplied, 71)}, 1, nil, nil, true},
		{"another buff first", evs{aura(model.AuraApplied, 71), on}, 1, nil, nil, true},
		{"debuff", evs{debuff}, 1, nil, nil, true},
		{"flask on the boss", evs{onBoss}, 1, nil, nil, true},
		// The run ends before a line of the fight: still refused.
		{"death stamped past the END", evs{on}, 9000, evs{scopeDeath(stop + 8000)}, nil, true},
		{"death past the fight length", evs{on}, 7000, evs{scopeDeath(stop + 8000)}, nil, true},
		{"tail death, then the clock steps back", evs{on}, 500, nil, evs{scopeDeath(stop + 250), at(stop - 10249), outdoorZone(stop+100, 0, 0)}, true},
		{"the same with an early exit only", evs{on}, 500, nil, evs{outdoorZone(stop-20000, 0, 0)}, true},
		// A second boss after a quiet stretch is no first one.
		{"second boss", evs{on}, 0, nil, func() evs {
			second := instanceBoss(9, stop+60000, 43, 20)
			end := &second[len(second)-1]
			end.Enc.FightMs = model.Some(end.TimeMs - stop - 60000 + 1)
			return second
		}(), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := append(evs{headerAt(0, headerRaw)}, tc.first...)
			es = append(es, pull[:len(pull)-1]...)
			es = append(es, tc.inFight...)
			end := pull[len(pull)-1]
			enc := *end.Enc
			enc.FightMs = model.Some(stop - start + tc.over)
			end.Enc = &enc
			es = append(append(es, end), tc.after...)
			for _, details := range []bool{false, true} {
				p := params()
				p.PrepAuraCategories = map[int64]string{flask: "flask"}
				if !details {
					p.DetailsFor = nil
				}
				r := build(t, es, p)
				if len(r.Runs) != 1 || r.Runs[0].AmbiguousClock != tc.ambiguous {
					t.Fatalf("details=%v: %d runs, ends %v, ambiguous=%v; want one, ambiguous=%v", details, len(r.Runs), runEnds(r), len(r.Runs) == 1 && r.Runs[0].AmbiguousClock, tc.ambiguous)
				}
				if !tc.ambiguous && r.PlayerDeathsOutsideRuns != 0 {
					t.Fatalf("%d deaths outside", r.PlayerDeathsOutsideRuns)
				}
			}
		})
	}
}

// The bound belongs to that boss alone: a later run that opens with an END of
// no pull, then a line of its tail, reads as it does without the flask run.
func TestBuffsBoundEndsWithItsBoss(t *testing.T) {
	const flask = 900101
	info := func(ms int64) model.Event {
		return modeltest.At(ms).Info(model.Combatant{PlayerID: alia.ID}).Build()
	}
	lone := instanceBoss(11, 0, 43, 20)
	stray := lone[len(lone)-1]
	stray.TimeMs = 121000
	second := []model.Event{headerAt(0, headerRaw), raidZone(1), info(100), stray, info(121250)}
	second = append(second, instanceBoss(12, 2000, 43, 20)...)
	second = append(second, outdoorZone(60000, 0, 0))
	first := []model.Event{headerAt(0, headerRaw), raidZone(1), {Kind: model.AuraApplied, TimeMs: 90000, Src: alia, Dst: alia, SpellID: flask, AuraType: "BUFF"}}
	first = append(first, instanceBoss(10, 120000, 43, 20)...)
	end := &first[len(first)-1]
	end.Enc.FightMs = model.Some(end.TimeMs - 120000 + 500)
	first = append(first, outdoorZone(end.TimeMs+1000, 0, 0))
	p := params()
	p.PrepAuraCategories = map[int64]string{flask: "flask"}
	alone, both := build(t, second, p).Runs, build(t, append(first, second...), p).Runs
	if len(alone) != 1 || len(both) != 2 {
		t.Fatalf("%d and %d runs, want 1 and 2", len(alone), len(both))
	}
	if alone[0].AmbiguousClock || both[0].AmbiguousClock || both[1].AmbiguousClock || both[1].EndMs != alone[0].EndMs {
		t.Fatalf("ambiguous alone=%v both=%v,%v, ends %d and %d", alone[0].AmbiguousClock, both[0].AmbiguousClock, both[1].AmbiguousClock, alone[0].EndMs, both[1].EndMs)
	}
}
