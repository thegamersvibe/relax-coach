package browse

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Friendliness is decided once per unit: a creature that flips reaction during
// the fight (mind control, charm) stays one enemy row with an unsplit debuff
// uptime. Only a unit whose every aura event carries 0x10 is excluded.
func TestAurasSideSwitchingCreatureKeepsOneUptime(t *testing.T) {
	const hostile, friendly = 0xa48, 0x1118
	for _, tc := range []struct {
		name  string
		flags []uint32 // applied, refreshed, removed
	}{
		{"hostile then friendly", []uint32{hostile, friendly, friendly}},
		{"friendly then hostile", []uint32{friendly, friendly, hostile}},
		{"friendly in the middle", []uint32{hostile, friendly, hostile}},
		{"unknown then friendly", []uint32{0, friendly, friendly}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			n, f := auraFixture() // combat window 0..10000 ms
			kinds := []model.Kind{model.AuraApplied, model.AuraRefresh, model.AuraRemoved}
			for i, at := range []int64{1000, 1500, 2000} {
				dst := model.Actor{ID: "Creature-0-0-0-0-7-switch", Name: "Synthetic Switcher", Flags: tc.flags[i]}
				e := auraEvent(f.StartMs+at, kinds[i], dst, 50)
				e.AuraType = "DEBUFF"
				f.Events = append(f.Events, e)
			}
			f.Events = append(f.Events, auraEvent(f.EndMs, model.AuraRemoved, n.Players[0], 51))
			d, _ := writeAuraTest(t, Auras{}, n, f)
			if len(d.Enemies) != 1 || len(d.Enemies[0].Auras) != 1 {
				t.Fatalf("enemies %+v; want one row for the side-switching creature", d.Enemies)
			}
			got := d.Enemies[0].Auras[0]
			if got.UptimeMs != 1000 || got.Applications != 1 || got.OpenAtStart || !reflect.DeepEqual(got.Intervals, []int64{1000, 2000}) {
				t.Fatalf("debuff %+v; want UptimeMs 1000, 1 application, intervals [1000 2000]", got)
			}
		})
	}
}

// A COMBATANT_INFO snapshot logged after the fight start makes the buff present
// from the snapshot's own time on, never from the fight start.
func TestAurasLatePullSnapshotStartsAtItsOwnTime(t *testing.T) {
	n, f := auraFixture()
	p := n.Players[0]
	snap := model.Event{TimeMs: f.StartMs + 500, Kind: model.CombatantInfo, Info: &model.Combatant{PlayerID: p.ID, Auras: []model.Aura{{CasterID: p.ID, SpellID: 10, Stacks: 1}}}}
	end := auraEvent(f.EndMs, model.AuraRemoved, p, 51)
	for _, tc := range []struct {
		name     string
		before   []model.Event
		interval []int64
		apps     int
	}{
		{"snapshot only", nil, []int64{500, 10000}, 0},
		{"removed before snapshot", []model.Event{auraEvent(f.StartMs+100, model.AuraApplied, p, 10), auraEvent(f.StartMs+200, model.AuraRemoved, p, 10)}, []int64{100, 200, 500, 10000}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.Events = append(append(append([]model.Event{}, tc.before...), snap), end)
			d, _ := writeAuraTest(t, r3Config(t), n, f)
			flask, ok := r3Row(d, 10)
			if !ok || flask.Applications != tc.apps || !reflect.DeepEqual(flask.Intervals, tc.interval) || flask.UptimeMs != span(tc.interval) {
				t.Fatalf("flask row %+v ok=%v; want intervals %v, %d applications", flask, ok, tc.interval, tc.apps)
			}
		})
	}
}

func span(pairs []int64) (total int64) {
	for i := 0; i+1 < len(pairs); i += 2 {
		total += pairs[i+1] - pairs[i]
	}
	return total
}

// assertConfiguredCells: a configured consumable cell either points to its own
// (id, BUFF) entry or is marked unavailable by a non-retained droppedSpellId. It
// is never the "? not configured" shape (null spell, no marker).
func assertConfiguredCells(t *testing.T, v object, configured map[string]int64) {
	t.Helper()
	spells := v["spells"].([]any)
	retained := map[any]bool{}
	for _, s := range spells {
		retained[s.([]any)[0]] = true
	}
	for _, raw := range v["consumables"].([]any) {
		cell := raw.(object)
		id, ok := configured[cell["category"].(string)]
		if !ok {
			if cell["spell"] != nil || cell["droppedSpellId"] != nil {
				t.Fatalf("unconfigured cell changed: %v", cell)
			}
			continue
		}
		if s, ok := cell["spell"].(int); ok {
			entry := spells[s].([]any)
			if entry[0] != id || entry[2] != "BUFF" || cell["droppedSpellId"] != nil {
				t.Fatalf("configured cell %v points to %v; want (%d, BUFF)", cell, entry, id)
			}
			continue
		}
		if cell["spell"] != nil || cell["state"] != "unknown" || cell["droppedSpellId"] != id || retained[id] {
			t.Fatalf("configured cell %v (id %d retained=%v); want its BUFF or an unavailable marker, never \"not configured\"", cell, id, retained[id])
		}
	}
}

// When the spell table is trimmed, a configured consumable's (id, BUFF) entry
// is reserved whenever any entry with the same ID survives, so the cell keeps
// its label. If neither survives the cell gets droppedSpellId, as before.
func TestAurasTickedBuffReservedWhenIDSurvives(t *testing.T) {
	t.Run("writer count clip", func(t *testing.T) {
		n, f := auraBudgetFight([]int{0}, []int{2000}, 1) // DEBUFF ids 1..2000
		w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
			{SpellID: 1, Name: "Synthetic shared-id flask", Category: "flask", Evidence: "Synthetic", Ticked: true},
		}})
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(n, []model.Fight{f})
		if err != nil || len(out) != 1 {
			t.Fatal("writer", err)
		}
		v := out[0].Value
		if v["truncated"] != true || len(v["spells"].([]any)) != auraCap("spells") {
			t.Fatalf("fixture: truncated=%v spells=%d", v["truncated"], len(v["spells"].([]any)))
		}
		assertConfiguredCells(t, v, map[string]int64{"flask": 1})
		for _, raw := range v["consumables"].([]any) {
			if cell := raw.(object); cell["category"] == "flask" && (cell["spell"] == nil || cell["state"] != "none") {
				t.Fatalf("ticked flask cell %v; want its retained BUFF with state none", cell)
			}
		}
	})

	enemyRow := func(spell int, uptime int64) object {
		return object{"spell": spell, "uptimeMs": uptime, "applications": 1, "maxStacks": int64(1), "openAtStart": false, "intervals": []any{int64(0), uptime}}
	}
	value := func(rows ...any) object {
		return object{
			"spells":  []any{[]any{int64(1), "Synthetic Flask", "BUFF"}, []any{int64(1), "Synthetic Sunder", "DEBUFF"}, []any{int64(2), "Synthetic Elixir", "BUFF"}, []any{int64(3), "Synthetic Rend", "DEBUFF"}},
			"players": []any{object{"player": 0, "auras": []any{}}},
			"enemies": []any{object{"name": "Synthetic Enemy", "auras": rows}},
			"consumables": []any{
				object{"player": 0, "category": "flask", "spell": 0, "state": "none"},
				object{"player": 0, "category": "elixir", "spell": 2, "state": "none"},
			},
			"raidBuffs": []any{},
		}
	}
	configured := map[string]int64{"flask": 1, "elixir": 2}
	t.Run("byte path keeps BUFF over its DEBUFF", func(t *testing.T) {
		v := value(enemyRow(1, 5))
		if !clipAuraSpells(v, 1) {
			t.Fatal("spell clip did not run")
		}
		assertConfiguredCells(t, v, configured)
		cells := v["consumables"].([]any)
		if cells[0].(object)["spell"] != 0 || cells[1].(object)["droppedSpellId"] != int64(2) {
			t.Fatalf("cells %v; want flask -> retained BUFF, elixir marked dropped id 2", cells)
		}
	})
	t.Run("reserved BUFF listed after its DEBUFF", func(t *testing.T) {
		v := value(enemyRow(0, 5))
		spells := v["spells"].([]any)
		spells[0], spells[1] = spells[1], spells[0] // (1, DEBUFF) first; ties must not pick it
		v["consumables"].([]any)[0].(object)["spell"] = 1
		if !clipAuraSpells(v, 1) {
			t.Fatal("spell clip did not run")
		}
		assertConfiguredCells(t, v, configured)
	})
	t.Run("byte path neither survives", func(t *testing.T) {
		v := value(enemyRow(1, 5), enemyRow(3, 10))
		if !clipAuraSpells(v, 1) {
			t.Fatal("spell clip did not run")
		}
		assertConfiguredCells(t, v, configured)
		if got := v["consumables"].([]any)[0].(object)["droppedSpellId"]; got != int64(1) {
			t.Fatalf("flask droppedSpellId=%v; want 1 when neither (1, BUFF) nor (1, DEBUFF) survives", got)
		}
	})
	t.Run("byte fitter through the writer", func(t *testing.T) {
		n, f := auraBudgetFight([]int{0}, []int{120}, 1)
		w, err := NewAuras(AuraConfig{Consumables: []AuraSpell{
			{SpellID: 7, Name: "Synthetic shared-id flask", Category: "flask", Evidence: "Synthetic", Ticked: true},
		}})
		if err != nil {
			t.Fatal(err)
		}
		out, err := w.Write(n, []model.Fight{f})
		if err != nil || len(out) != 1 {
			t.Fatal("writer", err)
		}
		v := out[0].Value
		if err := fitAuraBytes(v, 1400, 1400); err != nil {
			t.Fatal(err)
		}
		if v["truncated"] != true || len(v["spells"].([]any)) >= 121 {
			t.Fatalf("fixture did not clip the spell table: %d", len(v["spells"].([]any)))
		}
		assertConfiguredCells(t, v, map[string]int64{"flask": 7})
	})
}
