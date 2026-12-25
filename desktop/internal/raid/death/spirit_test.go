package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.12.0, fix 2: a priest is judged at the hit that killed him, not
// 15 s later when his spirit ends. An avoidable ability kills him at 10000;
// as a spirit he is hit by something else, and his death line is at 25000.
func TestSpiritDeathJudgedAtTheHit(t *testing.T) {
	c := config()
	mechanic(&c, 81)
	lethal := hit(10000, boss, victim, 81, 500)
	lethal.InfoUnit, lethal.HP, lethal.HPMax = victim.ID, model.Some(0), model.Some(1000)
	run := func(t *testing.T, class string, end int64, after ...model.Event) ([]model.Death, []death.Recap, int) {
		t.Helper()
		f := fight(append([]model.Event{sample(8000, 1000, 1000), sample(9000, 500, 1000), lethal}, after...)...)
		f.Classes, f.EndMs = map[string]string{victim.ID: class}, 40000
		ds, _, excluded := review(t, f, end, c)
		return ds, death.Recaps(f, 10000), excluded
	}
	late := []model.Event{hit(20000, boss, victim, 82, 10), died(25000, victim)}
	t.Run("spirit", func(t *testing.T) {
		ds, rs, _ := run(t, "PRIEST", 100000, late...)
		if len(ds) != 1 || ds[0].TimeMs != 10000 {
			t.Fatalf("deaths %+v, want one at the hit", ds)
		}
		wantDeath(t, ds[0], model.CauseAvoidable, "high", model.OwnerPlayer, "", victim.Name)
		if len(rs) != 1 || rs[0].TimeMs != 10000 || len(rs[0].Events) != 1 || rs[0].Events[0].SpellID != 81 {
			t.Fatalf("recap %+v, want the killing hit at the death's time", rs)
		}
	})
	t.Run("logged_twice", func(t *testing.T) {
		ds, rs, _ := run(t, "PRIEST", 100000, append([]model.Event{died(10001, victim)}, late...)...)
		if len(ds) != 1 || ds[0].TimeMs != 10001 || ds[0].Cause != model.CauseAvoidable || len(rs) != 1 || rs[0].TimeMs != 10001 {
			t.Fatalf("deaths %+v recaps %+v, want the first line only", ds, rs)
		}
	})
	t.Run("other_class", func(t *testing.T) {
		ds, rs, _ := run(t, "WARRIOR", 100000, late...)
		if len(ds) != 1 || ds[0].TimeMs != 25000 || ds[0].Cause == model.CauseAvoidable || len(rs) != 1 || rs[0].TimeMs != 25000 {
			t.Fatalf("deaths %+v recaps %+v, want the death line", ds, rs)
		}
	})
	t.Run("normal_second_death", func(t *testing.T) {
		ds, rs, _ := run(t, "PRIEST", 100000, died(10001, victim), res(12000, victim), hit(24900, boss, victim, 82, 10), died(25000, victim))
		if len(ds) != 2 || ds[1].TimeMs != 25000 || ds[1].Cause == model.CauseAvoidable || len(rs) != 2 {
			t.Fatalf("deaths %+v recaps %+v, want both deaths", ds, rs)
		}
	})
	// The run ends while he is a spirit: he died in the run.
	t.Run("run_ends_in_between", func(t *testing.T) {
		if ds, _, excluded := run(t, "PRIEST", 20000, late...); len(ds) != 1 || excluded != 0 {
			t.Fatalf("deaths %+v excluded %d, want one death, none excluded", ds, excluded)
		}
		if ds, _, excluded := run(t, "WARRIOR", 20000, late...); len(ds) != 0 || excluded != 1 {
			t.Fatalf("deaths %+v excluded %d, want none, one excluded", ds, excluded)
		}
	})
}
