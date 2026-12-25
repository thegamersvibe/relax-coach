package cfg_test

import (
	"testing"
)

// melee_units (16 Dec ruling, the 3489 melee unit): a boss-side unit that
// gives the tank his boss swings (melee exposure and the tank role) without
// joining the boss damage target set. Encounter 3489 keeps base's damage
// targets (no boss_units: the max-health rule picks the caster 259902) and
// lists 271308 only here.
func TestMeleeUnits3489(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	e, ok := c.Encounter(3489)
	if !ok || len(e.BossUnits) != 0 || len(e.MeleeUnits) != 1 || e.MeleeUnits[0].ID != 271308 || e.MeleeUnits[0].Source == "" {
		t.Fatalf("3489: boss units %+v melee units %+v", e.BossUnits, e.MeleeUnits)
	}
	for _, other := range c.Encounters.Encounters {
		if other.ID != 3489 && other.ID != 3338 && len(other.MeleeUnits) != 0 {
			t.Errorf("encounter %d lists melee units %+v", other.ID, other.MeleeUnits)
		}
	}
}

// Two bosses (scoring 1.12.0): Foglurker on 3338 is a melee unit only, so the
// damage target stays the max-health boss; on 3485 both are boss units.
func TestSecondBossUnits(t *testing.T) {
	t.Parallel()
	c := load(t, seedDir)
	e, ok := c.Encounter(3338)
	if !ok || len(e.BossUnits) != 0 || len(e.MeleeUnits) != 1 || e.MeleeUnits[0].ID != 265113 {
		t.Errorf("3338: boss units %+v melee units %+v", e.BossUnits, e.MeleeUnits)
	}
	e, ok = c.Encounter(3485)
	if !ok || len(e.MeleeUnits) != 0 || len(e.BossUnits) != 2 || e.BossUnits[0].ID != 259905 || e.BossUnits[1].ID != 259906 {
		t.Errorf("3485: boss units %+v melee units %+v", e.BossUnits, e.MeleeUnits)
	}
}

// A melee unit is a sourced selector like a boss unit, listed once, and
// never also a boss unit (it would then be a damage target too).
func TestMeleeUnitsRefused(t *testing.T) {
	for name, units := range map[string][]any{
		"id":        {map[string]any{"id": 0, "source": "synthetic"}},
		"source":    {map[string]any{"id": 900001, "source": ""}},
		"duplicate": {map[string]any{"id": 900001, "source": "synthetic"}, map[string]any{"id": 900001, "source": "synthetic"}},
		"boss unit": nil,
	} {
		t.Run(name, func(t *testing.T) {
			dir := copyValidationData(t)
			change(t, dir, "encounters-enabled.json", func(d map[string]any) {
				e := d["encounters"].([]any)[0].(map[string]any)
				if units == nil {
					u := e["boss_units"].([]any)[0].(map[string]any)
					units = []any{map[string]any{"id": u["id"], "source": "synthetic"}}
				}
				e["melee_units"] = units
			})
			field := "encounters[0].melee_units[0].id"
			switch name {
			case "source":
				field = "encounters[0].melee_units[0].source"
			case "duplicate":
				field = "encounters[0].melee_units[1].id"
			}
			refusedField(t, dir, "encounters-enabled.json", field)
		})
	}
}
