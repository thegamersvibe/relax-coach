package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Every pull of a run has the same priests, from the whole run's log: talents
// first, else casts, and nobody whose evidence names two classes. A prep report
// has no say, and the next run starts afresh.
func TestPriestsAreTheWholeRuns(t *testing.T) {
	info := func(at int64, nodes ...int64) model.Event {
		c := model.Combatant{PlayerID: alia.ID}
		for _, n := range nodes {
			c.Talents = append(c.Talents, [3]int64{n, 1, 5})
		}
		return modeltest.At(at).Info(c).Build()
	}
	cast := func(at, spell int64) model.Event {
		return model.Event{Kind: model.CastSuccess, TimeMs: at, Src: alia, SpellID: spell}
	}
	hit := func(at int64) model.Event {
		return modeltest.At(at).Src(modeltest.Creature("Invented Foe", 9)).Dst(alia).Spell(81, "Invented Bolt").Damage(20, -1).Build()
	}
	const priest, mage = 1, 2
	for _, x := range []struct {
		name string
		log  []model.Event
		want bool
	}{
		{"nothing known", nil, false},
		{"talents in the second pull", []model.Event{info(30001, priest)}, true},
		{"cast in the second pull", []model.Event{cast(31000, priest)}, true},
		{"another class", []model.Event{info(30001, mage)}, false},
		{"a mage's cast", []model.Event{cast(31000, mage)}, false},
		{"talents before casts", []model.Event{info(30001, priest), cast(31000, mage)}, true},
		{"talents before casts, mage", []model.Event{info(30001, mage), cast(31000, priest)}, false},
		{"two casts", []model.Event{cast(31000, priest), cast(32000, mage)}, false},
		{"two talent trees", []model.Event{info(30001, priest), info(32000, mage)}, false},
		{"talents in the next run only", []model.Event{modeltest.At(70000).Zone(43, "Invented Keep", 2).Build(), hit(70500), scopeDeath(71000), info(72000, priest)}, false},
	} {
		t.Run(x.name, func(t *testing.T) {
			p := params()
			p.DetailsFor = func(model.Fight) bool { return true }
			p.PrepClass = func(string) string { return "PRIEST" }
			p.ClassSpell = func(id int64) string { return map[int64]string{priest: "PRIEST", mage: "MAGE"}[id] }
			p.TalentMinPoints = 1
			p.TalentNode = func(id int64) (string, string, string, int64, bool) {
				c := p.ClassSpell(id)
				return c, c, c + ".one", 5, c != ""
			}
			start, end := modeltest.Encounter(model.Encounter{ID: 8, InstanceID: model.Some(42)}, 30000, 60000)
			log := []model.Event{modeltest.At(1).Zone(42, "Invented Halls", 2).Build(), hit(4000), scopeDeath(5000), start}
			late := len(x.log) > 0 && x.log[0].TimeMs > 60000
			if late {
				log = append(append(log, end), x.log...)
			} else {
				log = append(append(log, x.log...), end)
			}
			fs := build(t, log, p).Runs[0].Fights
			if len(fs) != 2 {
				t.Fatalf("%d pulls, want 2", len(fs))
			}
			for i, f := range fs {
				if f.Priests == nil || f.Priests[alia.ID] != x.want {
					t.Errorf("pull %d: priests %v, want %v", i, f.Priests, x.want)
				}
			}
		})
	}
}
