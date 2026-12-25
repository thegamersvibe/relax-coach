package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/fights"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/pipeline"
)

// Build from a sequence, not a hand-edited snapshot. Keep all the original
// events and CI slices for comparison: no other reader should see the carry.
func a01Build(t *testing.T, c cfg.Config, players []model.Actor, before, during []model.Event, pulls int) []model.Fight {
	t.Helper()
	events := append([]model.Event{}, before...)
	boss := mt.Creature("Practice Tower", 42)
	for i := 0; i < pulls; i++ {
		at := int64(100000 + i*90000)
		start, end := mt.Encounter(model.Encounter{ID: 7, Name: boss.Name, Difficulty: 1, GroupSize: 10, InstanceID: model.Some(99), Success: model.Some(1), FightMs: model.Some(60000)}, at, at+60000)
		events = append(events, start)
		for _, p := range players {
			ci := pull(p.ID, "7101", 99)
			events = append(events, model.Event{Kind: model.CombatantInfo, TimeMs: at, Info: &ci})
		}
		if i == 0 {
			events = append(events, during...)
		}
		for _, p := range players {
			events = append(events, mt.At(at+10000).Src(p).Dst(boss).Damage(6000, -1).Build(), model.Event{Kind: model.CastSuccess, TimeMs: at + 10000, Src: p})
		}
		events = append(events, end)
	}
	params := pipeline.FightParams(c)
	params.DetailsFor = func(model.Fight) bool { return true }
	r, err := fights.Build(events, params)
	if err != nil || len(r.Runs) != 1 || len(r.Runs[0].Fights) != pulls {
		t.Fatalf("Build: %d runs, err=%v", len(r.Runs), err)
	}
	fs := r.Runs[0].Fights
	for _, f := range fs {
		if len(f.Combatants) != len(players) {
			t.Fatal("changed snapshots")
		}
		for _, snap := range f.Combatants {
			if !reflect.DeepEqual(snap, pull(snap.PlayerID, "7101", 99)) {
				t.Fatal("changed combatant")
			}
		}
		for _, e := range f.Events {
			if e.TimeMs < f.StartMs || e.Info != nil && !reflect.DeepEqual(*e.Info, pull(e.Info.PlayerID, "7101", 99)) {
				t.Fatal("leak into fight events")
			}
		}
	}
	return fs
}

func a01Buff(p model.Actor, k model.Kind, at, id int64) model.Event {
	return model.Event{Kind: k, Src: p, Dst: p, TimeMs: at, SpellID: id, AuraType: "BUFF"}
}

func TestA01CarryAcrossPulls(t *testing.T) {
	t.Parallel()
	c := usedConfig(t, usedRules())
	p := fixture("dps").Players[0]
	first := a01Buff(p, model.AuraApplied, 99000, auraFlask)
	other := a01Buff(p, model.AuraApplied, 99500, auraFlaskB)
	debuff := first
	debuff.AuraType = "DEBUFF"
	cast := first
	cast.Kind = model.CastSuccess
	for _, tc := range []struct {
		name           string
		before, during []model.Event
		want           string
	}{
		{"still active", []model.Event{first}, nil, "11111"},
		{"removed before", []model.Event{first, a01Buff(p, model.AuraRemoved, 99999, auraFlask)}, nil, "00000"},
		{"removed during", []model.Event{first}, []model.Event{a01Buff(p, model.AuraRemoved, 100001, auraFlask)}, "10000"},
		{"same ms before start", []model.Event{a01Buff(p, model.AuraApplied, 100000, auraFlask)}, nil, "11111"},
		{"same ms after start", nil, []model.Event{a01Buff(p, model.AuraApplied, 100000, auraFlask)}, "11111"},
		{"replacement removed", []model.Event{first, other, a01Buff(p, model.AuraRemoved, 99999, auraFlaskB)}, nil, "00000"},
		{"replacement stands", []model.Event{first, other, a01Buff(p, model.AuraRemoved, 99999, auraFlask)}, nil, "11111"},
		{"refresh", []model.Event{a01Buff(p, model.AuraRefresh, 99999, auraFlask)}, nil, "11111"},
		{"death without removal", []model.Event{first}, []model.Event{{TimeMs: 100020, Kind: model.UnitDied, Dst: p, DiedFlag: model.Some(0)}}, "11111"},
		{"before zone entry", []model.Event{first, {Kind: model.ZoneChange, TimeMs: 99999, Zone: &model.Zone{InstanceID: 99, Difficulty: 1}}}, nil, "11111"},
		{"new log session", []model.Event{first, {Kind: model.Header, TimeMs: 99999}}, nil, "00000"},
		{"not yet applied", []model.Event{a01Buff(p, model.AuraApplied, 100001, auraFlask)}, nil, "01111"},
		{"no line", nil, nil, "00000"}, {"cast alone", []model.Event{cast}, nil, "00000"}, {"debuff", []model.Event{debuff}, nil, "00000"},
		{"unknown", []model.Event{a01Buff(p, model.AuraApplied, 99000, 999991)}, nil, "00000"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for i, f := range a01Build(t, c, []model.Actor{p}, tc.before, tc.during, 5) {
				f.Roles = map[string]string{p.ID: "tank"}
				counts := usedCounts(t, c, f)
				want := int64(tc.want[i] - '0')
				if counts["measured.used"] != 1 || counts["prep_items_met"] != want || counts["prep_missing.flask"] != 1-want || counts["points_tenths.used"] != 750+250*want {
					t.Fatalf("pull %d: %v", i+1, counts)
				}
			}
		})
	}
}

func TestA01CarryCatalogue(t *testing.T) {
	c := config(t)
	p := fixture("dps").Players[0]
	// The shipped catalogue includes an unseen item. A real aura satisfies
	// any-flask; an unknown ID does not silently become a flask.
	c.PrepRules.Roles["tank"] = cfg.PrepCard{Flask: cfg.PrepPick{Required: true}}
	for _, it := range c.PrepRules.Catalogue {
		if it.Category != "flask" || it.Retired {
			continue
		}
		for _, id := range it.AuraIDs {
			f := a01Build(t, c, []model.Actor{p}, []model.Event{a01Buff(p, model.AuraApplied, 99000, id)}, nil, 1)[0]
			f.Roles = map[string]string{p.ID: "tank"}
			if counts := usedCounts(t, c, f); counts["prep_items_met"] != 1 || counts["prep_items_missing"] != 0 {
				t.Errorf("flask %d: %v", id, counts)
			}
		}
	}
	if check := c.CheckPrep(c.PrepRules.Roles["tank"], pull(p.ID, "0", 99), []int64{999991}); check.Measured {
		t.Fatal("unseen any-flask should remain unmeasured")
	}
}

func TestA01CarryLevelsAndIsolation(t *testing.T) {
	c := usedConfig(t, usedRules())
	players := fixture("dps", "dps").Players
	scoreBoth := func(on bool) (model.NightScore, model.NightScore) {
		var before []model.Event
		for i, p := range players {
			for _, id := range []int64{auraTwoGroup, auraFood} {
				before = append(before, a01Buff(p, model.AuraApplied, 98000, id))
			}
			if on && i == 1 {
				before = append(before, a01Buff(p, model.AuraApplied, 99000, auraFlask))
			}
		}
		// The first player sets a stable target by applying during the fight.
		f := a01Build(t, c, players, before, []model.Event{a01Buff(players[0], model.AuraApplied, 100001, auraFlask)}, 1)[0]
		f.BossUnits = []string{mt.Creature("Practice Tower", 42).ID}
		f.Classes = map[string]string{}
		f.Roles = map[string]string{}
		for _, p := range players {
			f.Classes[p.ID] = "WARRIOR"
			f.Roles[p.ID] = "dps"
		}
		return twins(t, c, f)
	}
	a, b := scoreBoth(false)
	x, y := scoreBoth(true)
	for _, n := range []model.NightScore{a, b, x, y} {
		if !n.Rank.Present || !n.Tenths.Present || !n.Fights[0].Tenths.Present {
			t.Fatalf("unranked: %s", n.UnrankedReason)
		}
		counts := part(t, n, "preparation").Evidence.Counts
		if counts["prep_items_required"] != 5 || counts["prep_items_met"] != 5-counts["prep_missing.flask"] {
			t.Errorf("elixir/food: %v", counts)
		}
	}
	if !reflect.DeepEqual(a.Fights, x.Fights) || a.Tenths != x.Tenths {
		t.Fatal("changed the other player's score")
	}
	for _, partB := range b.Fights[0].Parts {
		if partB.Name != "preparation" && !reflect.DeepEqual(partB, part(t, y, partB.Name)) {
			t.Errorf("changed %s", partB.Name)
		}
	}
	t.Logf("prep, fight, night, rank: %d %d %d %d -> %d %d %d %d", part(t, b, "preparation").Tenths.V, b.Fights[0].Tenths.V, b.Tenths.V, b.Rank.V, part(t, y, "preparation").Tenths.V, y.Fights[0].Tenths.V, y.Tenths.V, y.Rank.V)
	if part(t, b, "preparation").Tenths.V >= part(t, y, "preparation").Tenths.V || b.Fights[0].Tenths.V >= y.Fights[0].Tenths.V || b.Tenths.V >= y.Tenths.V || b.Rank.V <= y.Rank.V {
		t.Fatal("carry did not improve all four levels")
	}
}
