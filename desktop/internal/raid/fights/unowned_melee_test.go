package fights

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// A creature GUID swings alia for 80 on raid trash while it looks like an
// ordinary hostile mob; the run later sees the same GUID with the guardian
// type bit and no owner, so it ends in the fight's Unowned. An eligible mob
// hits bram for 20. Alia has no night role (the boss fight gives her no
// output), so her trash role is the measured one. A known guardian with no
// owner is not tank evidence: alia stays dps in the detailed role and in the
// compact (night vote) role, whether the guardian is identified within the
// trash fight or only in a later fight.
func TestUnownedGuardianMeleeIsNotTankEvidence(t *testing.T) {
	guard := modeltest.Creature("Invented Stray Guardian", 83)
	guard.Flags = 0x40
	identified := guard
	identified.Flags = 0x2040 // TYPE_GUARDIAN, still no owner
	for _, where := range []string{"same fight", "later fight"} {
		es := []model.Event{modeltest.At(1).Zone(43, "Synthetic Guardian Hall", 1).Build()}
		es = append(es,
			modeltest.At(20000).Src(alia).Dst(giant).Damage(100, -1).Build(),
			modeltest.At(20001).Src(guard).Dst(alia).Damage(80, -1).Landed().Build(),
			modeltest.At(20002).Src(giant).Dst(bram).Damage(20, -1).Landed().Build())
		if where == "same fight" {
			es = append(es, modeltest.At(20003).Src(identified).Build())
		}
		start, end := modeltest.Encounter(model.Encounter{ID: 120, Name: "Invented Guardian Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 120000, 121000)
		es = append(es, start,
			modeltest.At(120001).Info(model.Combatant{PlayerID: alia.ID}).Build(),
			modeltest.At(120001).Info(model.Combatant{PlayerID: bram.ID}).Build())
		if where == "later fight" {
			es = append(es, modeltest.At(120002).Src(identified).Build())
		}
		es = append(es, end)
		decode := func(_ io.Reader, emit func(model.Event)) error {
			for _, e := range es {
				emit(e)
			}
			return nil
		}
		for _, mode := range []string{"Build", "Read", "Stream"} {
			p := shareRuleParams(params())
			var r Result
			var err error
			switch mode {
			case "Build":
				r, err = Build(es, p)
			case "Read":
				r, err = Read(strings.NewReader("synthetic"), decode, p)
			case "Stream":
				r, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
					if !sf.Fight.Boss && (sf.Fight.Roles[alia.ID] != "dps" || sf.Fight.Roles[bram.ID] != "tank") {
						t.Errorf("%s/Stream callback: trash roles %v, want alia dps, bram tank", where, sf.Fight.Roles)
					}
					return nil
				})
			}
			if err != nil {
				t.Fatal(err)
			}
			run := only(t, r)
			if run.Kind != model.RunRaid || len(run.Fights) != 2 || run.Fights[0].Boss {
				t.Fatalf("%s/%s: kind %v, %d fights", where, mode, run.Kind, len(run.Fights))
			}
			trash := run.Fights[0]
			if !slices.Contains(trash.Unowned, guard.ID) {
				t.Fatalf("%s/%s: guardian not unowned: %v", where, mode, trash.Unowned)
			}
			if trash.Roles[alia.ID] != "dps" || trash.Roles[bram.ID] != "tank" {
				t.Errorf("%s/%s: detailed trash roles %v, want alia dps, bram tank", where, mode, trash.Roles)
			}
			if mode == "Build" {
				compact := collectRoleEvidence(trash.Events).measured(trash, p)
				if compact[alia.ID] != "dps" || compact[bram.ID] != "tank" {
					t.Errorf("%s: compact trash roles %v, want alia dps, bram tank", where, compact)
				}
			}
		}
	}
}
