package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A boss pulled after a quiet stretch, whether the run's first (after a flask
// line, as in the worker's copy of a run that another map's pull ended) or a
// later one: its START is off the clock chain. A fight length reaching past
// the run's end makes the clock ambiguous only when the run's clock steps back
// or a player has two death lines in one pull. While neither happens the run
// ends at or after every line of its pulls, so no death line is left out.
func TestOffChainBossOnASteadyClock(t *testing.T) {
	const flask, quiet = 900101, 60000
	type evs = []model.Event
	info := func(ms int64) model.Event {
		return modeltest.At(ms).Info(model.Combatant{PlayerID: alia.ID}).Build()
	}
	died := func(ms int64, who model.Actor) model.Event { return modeltest.At(ms).Dst(who).Died(0).Build() }
	// The other map's pull that ends the run where no zone line names it.
	other := func(ms int64) evs { return instanceBoss(30, ms, 44, 20) }
	for _, tc := range []struct {
		name string
		over int64 // the fight length past END minus START
		// Lines read just before the END and after it. Times count from the
		// END's stamp.
		inFight, after func(end int64) evs
		ambiguous      bool
	}{
		{"exact length", 0, nil, nil, false},
		{"length 1 ms over", 1, nil, nil, false},
		{"a line in the tail", 500, nil, func(end int64) evs { return evs{info(end + 10)} }, false},
		{"one death", 500, func(end int64) evs { return evs{died(end-20, alia)} }, nil, false},
		{"a death of two players", 500, func(end int64) evs { return evs{died(end-20, alia), died(end-10, bram)} }, nil, false},
		{"a tail death", 500, nil, func(end int64) evs { return evs{scopeDeath(end + 250)} }, false},
		{"then another map's pull", 1, nil, func(end int64) evs { return other(end + 140000) }, false},
		{"then an exit at the END's stamp", 1, nil, func(end int64) evs { return evs{outdoorZone(end, 0, 0)} }, false},
		{"then an exit and an earlier line outside", 1, nil, func(end int64) evs { return evs{outdoorZone(end, 0, 0), info(end - 5000)} }, false},
		{"then a header", 1, nil, func(end int64) evs { return evs{headerAt(end, headerRaw)} }, false},
		{"a death in the later pull too", 0, func(end int64) evs { return evs{died(end-20, alia)} }, func(end int64) evs {
			next := instanceBoss(9, end+quiet, 43, 20)
			stop := next[len(next)-1]
			enc := *stop.Enc
			enc.FightMs = model.Some(stop.TimeMs - next[0].TimeMs + 1)
			stop.Enc = &enc
			return append(append(next[:len(next)-1:len(next)-1], died(stop.TimeMs-20, alia)), stop)
		}, false},

		// One player dies twice in the pull: the second can be a copy of the
		// first with a wrong clock.
		{"two deaths of one player", 1, func(end int64) evs { return evs{died(end-21450, alia), died(end-450, alia)} }, nil, true},
		{"two deaths of one player, exact length", 0, func(end int64) evs { return evs{died(end-21450, alia), died(end-450, alia)} }, nil, false},
		// A line stamped before the one read last.
		{"a tail death, then the clock steps back", 500, nil, func(end int64) evs {
			return evs{scopeDeath(end + 250), info(end - 10249), outdoorZone(end+100, 0, 0)}
		}, true},
		{"a tail line 1 ms back", 500, nil, func(end int64) evs { return evs{info(end + 10), info(end + 9)} }, true},
		{"a line in the fight past the END", 9000, func(end int64) evs { return evs{scopeDeath(end + 8000)} }, nil, true},
		{"an exit stamped back", 500, nil, func(end int64) evs { return evs{outdoorZone(end-20000, 0, 0)} }, true},
		{"trash and a death, then an exit 1 ms short", 1, nil, func(end int64) evs {
			return evs{hit(end + 9000), hit(end + 10000), scopeDeath(end + 10001), outdoorZone(end, 0, 0)}
		}, true},
		{"a header stamped back", 500, nil, func(end int64) evs { return evs{headerAt(end-20000, headerRaw)} }, true},
		{"another map's pull stamped back", 500, nil, func(end int64) evs { return other(end - 20000) }, true},
	} {
		for _, opening := range []string{"flask", "boss"} {
			t.Run(opening+"/"+tc.name, func(t *testing.T) {
				es := evs{headerAt(0, headerRaw)}
				from := int64(1000)
				if opening == "flask" {
					es = append(es, model.Event{Kind: model.AuraApplied, TimeMs: from, Src: alia, Dst: alia, SpellID: flask, AuraType: "BUFF"})
				} else {
					es = append(es, instanceBoss(7, from, 43, 20)...)
					from = es[len(es)-1].TimeMs
				}
				pull := instanceBoss(8, from+quiet, 43, 20)
				end := pull[len(pull)-1]
				enc := *end.Enc
				enc.FightMs = model.Some(end.TimeMs - pull[0].TimeMs + tc.over)
				end.Enc = &enc
				es = append(es, pull[:len(pull)-1]...)
				if tc.inFight != nil {
					es = append(es, tc.inFight(end.TimeMs)...)
				}
				es = append(es, end)
				if tc.after != nil {
					es = append(es, tc.after(end.TimeMs)...)
				}
				for _, details := range []bool{false, true} {
					p := params()
					p.PrepAuraCategories = map[int64]string{flask: "flask"}
					if !details {
						p.DetailsFor = nil
					}
					r := build(t, es, p)
					if len(r.Runs) == 0 || r.Runs[0].AmbiguousClock != tc.ambiguous {
						t.Fatalf("details=%v: %d runs, ends %v, want the first with ambiguous=%v", details, len(r.Runs), runEnds(r), tc.ambiguous)
					}
					if !tc.ambiguous && r.PlayerDeathsOutsideRuns != 0 {
						t.Fatalf("details=%v: %d deaths outside", details, r.PlayerDeathsOutsideRuns)
					}
				}
			})
		}
	}
}

// Lines before the run's first pull may be out of order: none of them is a
// death that counts.
func TestLinesBeforeTheFirstPullMayStepBack(t *testing.T) {
	info := func(ms int64) model.Event {
		return modeltest.At(ms).Info(model.Combatant{PlayerID: alia.ID}).Build()
	}
	for _, tc := range []struct {
		back      int64 // the line right after the START, before it
		ambiguous bool
	}{{0, false}, {1, true}} {
		pull := instanceBoss(8, 60000, 43, 20)
		end := pull[len(pull)-1]
		enc := *end.Enc
		enc.FightMs = model.Some(end.TimeMs - 60000 + 1)
		end.Enc = &enc
		es := []model.Event{headerAt(0, headerRaw), info(1001), info(1000), pull[0], info(60000 - tc.back)}
		es = append(append(es, pull[1:len(pull)-1]...), end)
		r := build(t, es, params())
		if len(r.Runs) != 1 || r.Runs[0].AmbiguousClock != tc.ambiguous {
			t.Errorf("%d ms back after the START: %d runs, want one with ambiguous=%v", tc.back, len(r.Runs), tc.ambiguous)
		}
	}
}

// Both signs belong to their run: after a run that shows them, the next one
// is judged by its own lines.
func TestClockSignsEndWithTheirRun(t *testing.T) {
	quiet := func(base, id int64, twice, back bool) []model.Event {
		es := []model.Event{headerAt(base, headerRaw), raidZone(base + 1), modeltest.At(base + 2).Info(model.Combatant{PlayerID: alia.ID}).Build()}
		pull := instanceBoss(id, base+60000, 43, 20)
		end := pull[len(pull)-1]
		enc := *end.Enc
		enc.FightMs = model.Some(end.TimeMs - pull[0].TimeMs + 1)
		end.Enc = &enc
		es = append(es, pull[:len(pull)-1]...)
		if twice {
			es = append(es, scopeDeath(end.TimeMs-20), scopeDeath(end.TimeMs-10))
		}
		es = append(es, end)
		exit := end.TimeMs
		if back {
			exit -= 5
		}
		return append(es, outdoorZone(exit, 0, 0))
	}
	for _, tc := range []struct{ twice, back bool }{{true, false}, {false, true}} {
		runs := build(t, append(quiet(0, 10, tc.twice, tc.back), quiet(90000000, 11, false, false)...), params()).Runs
		if len(runs) != 2 || !runs[0].AmbiguousClock || runs[1].AmbiguousClock {
			t.Errorf("%+v: %d runs, want an ambiguous one, then one that is not", tc, len(runs))
		}
	}
}
