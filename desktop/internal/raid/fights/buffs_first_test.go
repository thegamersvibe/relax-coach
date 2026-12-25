package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// A run that starts with catalogue buff lines (the worker's copy of a run
// that another map's pull ended, or a log that opens with them) keeps its
// clock chain from the boss START, as if those lines were not there. The END
// carries a fight length 1 ms past its own stamp and is the run's last line,
// so a START off the chain makes the clock ambiguous. Any other line first
// still leaves a quiet stretch before the pull (#166).
func TestBuffLinesFirstStartNoClock(t *testing.T) {
	const flask = 900101
	aura := func(kind model.Kind, at, id int64) model.Event {
		return model.Event{Kind: kind, TimeMs: at, Src: alia, Dst: alia, SpellID: id, AuraType: "BUFF"}
	}
	debuff := aura(model.AuraApplied, 1000, flask)
	debuff.AuraType = "DEBUFF"
	onBoss := aura(model.AuraApplied, 1000, flask)
	onBoss.Dst = giant
	const start = 60000
	for _, tc := range []struct {
		name      string
		first     []model.Event
		ambiguous bool
	}{
		{"nothing", nil, false},
		{"flask", []model.Event{aura(model.AuraApplied, 1000, flask)}, false},
		{"flask refreshed", []model.Event{aura(model.AuraRefresh, 1000, flask)}, false},
		{"flasks 20 s apart", []model.Event{aura(model.AuraApplied, 1000, flask), aura(model.AuraApplied, 21000, flask)}, false},
		{"flask removed", []model.Event{aura(model.AuraApplied, 1000, flask), aura(model.AuraRemoved, 2000, flask)}, true},
		{"another buff", []model.Event{aura(model.AuraApplied, 1000, flask), aura(model.AuraApplied, 1000, 71)}, true},
		{"another buff first", []model.Event{aura(model.AuraApplied, 1000, 71), aura(model.AuraApplied, 1000, flask)}, true},
		{"debuff", []model.Event{debuff}, true},
		{"flask on the boss", []model.Event{onBoss}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pull := instanceBoss(8, start, 43, 20)
			end := &pull[len(pull)-1]
			end.Enc.FightMs = model.Some(end.TimeMs - start + 1)
			es := append([]model.Event{headerAt(0, headerRaw)}, tc.first...)
			es = append(es, pull...)
			for _, details := range []bool{false, true} {
				p := params()
				p.PrepAuraCategories = map[int64]string{flask: "flask"}
				if !details {
					p.DetailsFor = nil
				}
				r := build(t, es, p).Runs
				if len(r) != 1 || r[0].AmbiguousClock != tc.ambiguous || !tc.ambiguous && r[0].EndMs != end.TimeMs {
					t.Fatalf("details=%v: %d runs, ends %v, ambiguous=%v; want one, ambiguous=%v", details, len(r), runEnds(Result{Runs: r}), len(r) == 1 && r[0].AmbiguousClock, tc.ambiguous)
				}
			}
		})
	}
}

// Only the first START after them restarts the chain: a second boss after a
// quiet stretch is off it, as before.
func TestBuffLinesFirstRestartTheChainOnce(t *testing.T) {
	const flask = 900101
	p := params()
	p.PrepAuraCategories = map[int64]string{flask: "flask"}
	es := []model.Event{headerAt(0, headerRaw), {Kind: model.AuraApplied, TimeMs: 1000, Src: alia, Dst: alia, SpellID: flask, AuraType: "BUFF"}}
	es = append(es, instanceBoss(7, 60000, 43, 20)...)
	second := instanceBoss(8, 300000, 43, 20)
	end := &second[len(second)-1]
	end.Enc.FightMs = model.Some(end.TimeMs - 300000 + 1)
	r := build(t, append(es, second...), p).Runs
	if len(r) != 1 || len(r[0].Fights) != 2 || !r[0].AmbiguousClock {
		t.Fatalf("runs=%+v want one ambiguous run of two pulls", r)
	}
}
