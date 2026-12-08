package fights

import (
	"io"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The boss-fight side of TestUnownedGuardianMeleeIsNotTankEvidence. On a raid
// boss pull the encounter's boss units list names both an invented keeper and
// an invented guardian, so both are selected boss units. The guardian swings
// alia for 80 while it looks like an ordinary hostile creature; later in the
// pull the same GUID shows the guardian type bit and no owner, so it ends in
// the fight's Unowned. The keeper swings bram for 20. A known guardian with no
// owner is no boss swing even when it is a selected boss unit: bram takes all
// of the eligible melee (tank) and alia keeps her output role (dps), in the
// detailed roles on Build, Read and Stream and in the compact (night vote)
// sum.
func TestUnownedGuardianBossUnitMeleeIsNotTankEvidence(t *testing.T) {
	guard := modeltest.Creature("Invented Bound Guardian", 84)
	guard.Flags = 0x40
	identified := guard
	identified.Flags = 0x2040 // TYPE_GUARDIAN, still no owner
	start, end := modeltest.Encounter(model.Encounter{ID: 121, Name: "Invented Bound Keeper", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 20000, 21000)
	es := []model.Event{modeltest.At(1).Zone(43, "Synthetic Bound Hall", 1).Build(), start,
		modeltest.At(20001).Info(model.Combatant{PlayerID: alia.ID}).Build(),
		modeltest.At(20001).Info(model.Combatant{PlayerID: bram.ID}).Build(),
		modeltest.At(20002).Src(alia).Dst(giant).Damage(100, -1).Build(),
		modeltest.At(20003).Src(guard).Dst(alia).Damage(80, -1).Landed().Build(),
		modeltest.At(20004).Src(giant).Dst(bram).Damage(20, -1).Landed().Build(),
		modeltest.At(20005).Src(identified).Build(),
		end}
	decode := func(_ io.Reader, emit func(model.Event)) error {
		for _, e := range es {
			emit(e)
		}
		return nil
	}
	p := shareRuleParams(params())
	p.BossUnits = func(int64) []CreatureSelector {
		return []CreatureSelector{{Name: giant.Name}, {Name: guard.Name}}
	}
	want := func(where string, roles map[string]string) {
		t.Helper()
		if roles[alia.ID] != "dps" || roles[bram.ID] != "tank" {
			t.Errorf("%s: boss roles alia %q bram %q, want dps and tank (the unowned guardian's 80 is no boss swing)", where, roles[alia.ID], roles[bram.ID])
		}
	}
	for _, mode := range []string{"Build", "Read", "Stream"} {
		var r Result
		var err error
		switch mode {
		case "Build":
			r, err = Build(es, p)
		case "Read":
			r, err = Read(strings.NewReader("synthetic"), decode, p)
		case "Stream":
			r, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error {
				want("Stream callback", sf.Fight.Roles)
				return nil
			})
		}
		if err != nil {
			t.Fatal(err)
		}
		run := only(t, r)
		if run.Kind != model.RunRaid || len(run.Fights) != 1 || !run.Fights[0].Boss {
			t.Fatalf("%s: kind %v, %d fights, want one raid boss fight", mode, run.Kind, len(run.Fights))
		}
		f := run.Fights[0]
		if !slices.Contains(f.Unowned, guard.ID) || !slices.Contains(f.BossUnits, guard.ID) || !slices.Contains(f.BossUnits, giant.ID) {
			t.Fatalf("%s: unowned %v, boss units %v, want the guardian in both and the keeper a boss unit", mode, f.Unowned, f.BossUnits)
		}
		want(mode+" detailed", f.Roles)
		if mode == "Build" {
			want("compact", collectRoleEvidence(f.Events).measured(f, p))
		}
	}
}
