package fights

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The index pass picks the boss again from compact evidence when a later line
// moves an owner. Since scoring 1.14.1 the name decides, so a boss whose name
// changes in the pull must be the same unit there as in the full pull.
func TestCompactEvidenceKeepsTheBossName(t *testing.T) {
	first := hostile(modeltest.Creature("Invented Boss", 81))
	later := first
	later.Name = "Invented Boss, freed"
	spirit := hostile(modeltest.Creature("Invented Spirit", 92))
	hit := func(src, dst model.Actor, hp int64) model.Event {
		return model.Event{Kind: model.Damage, Src: src, Dst: dst, InfoUnit: dst.ID, HPMax: model.Some(hp)}
	}
	bran := groupPlayer("Bran-Stone-PvP-EU")
	p := Params{BossUnitSelection: "highest_max_health_damaged_creature"}
	for _, tc := range []struct {
		name   string
		second model.Actor
	}{{"two players", bran}, {"one player", alia}} {
		f := model.Fight{Boss: true, EncounterID: 7, Name: first.Name, Players: []model.Actor{alia, bran}, Owners: map[string]string{}}
		f.Events = []model.Event{hit(alia, first, 799954), hit(tc.second, later, 799954), hit(alia, spirit, 1428900)}
		// Map order: the wrong unit came up in some of the runs only.
		for range 200 {
			compact := f
			compact.Events = bossEvidence(f)
			selectBosses(&compact, p)
			if !slices.Equal(compact.BossUnits, []string{first.ID}) {
				t.Errorf("%s: boss units %v, want %s", tc.name, compact.BossUnits, first.ID)
				break
			}
		}
	}
	// An encounter without a name has no namesake: health decides.
	nameless := first
	nameless.Name = ""
	f := model.Fight{Boss: true, EncounterID: 7, Players: []model.Actor{alia}, Owners: map[string]string{}}
	f.Events = []model.Event{hit(alia, nameless, 5), hit(alia, spirit, 500)}
	selectBosses(&f, p)
	if !slices.Equal(f.BossUnits, []string{spirit.ID}) {
		t.Errorf("no encounter name: boss units %v, want %s", f.BossUnits, spirit.ID)
	}
}
