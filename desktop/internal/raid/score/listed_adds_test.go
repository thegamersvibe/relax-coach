package score_test

import (
	"math/big"
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.14.0: in our own comparison damage to an add its encounter lists
// counts at add_damage_weight, damage to the boss in full.

var listedMob, otherMob = mt.Creature("Listed Decoy", 4242), mt.Creature("Other Decoy", 4343)

// listed gives an encounter a list with listedMob on it, or npc if set.
func listed(c cfg.Config, encounter int64, weight float64) cfg.Config {
	rule := &cfg.TargetRule{Mode: "boss_and_units", Units: []cfg.CreatureSelector{{ID: 4242, Source: "test"}}}
	c.Encounters.Encounters = slices.Clone(c.Encounters.Encounters)
	c.Scoring.AddDamageWeight = &weight
	for i, e := range c.Encounters.Encounters {
		if e.ID == encounter {
			c.Encounters.Encounters[i].TargetRule = rule
			return c
		}
	}
	c.Encounters.Encounters = append(c.Encounters.Encounters, cfg.EncounterRule{ID: encounter, Name: "Listed", TargetRule: rule})
	return c
}

func hits(f *model.Fight, i int, to model.Actor, n int64) {
	f.Events = append(f.Events, mt.At(120000).Src(f.Players[i]).Dst(to).Damage(n, -1).Build())
}

func outputOf(t *testing.T, f model.Fight, i int, c cfg.Config) model.Part {
	t.Helper()
	return partOf(t, fightOf(t, model.RunRaid, f, i, c), "output")
}

// Everyone has 6,000 on the boss, plus 0, 4,001 and 12,000 on the add: worth
// 6,000, 8,000.5 and 12,000. The odd half is not rounded away.
func TestListedAddsCountHalf(t *testing.T) {
	for _, role := range []string{"dps", "tank"} {
		f := fixture(role, role, role)
		hits(&f, 1, listedMob, 4001)
		hits(&f, 2, listedMob, 12000)
		hits(&f, 0, otherMob, 50000) // on no list
		friend := listedMob
		friend.Flags = 0x10
		hits(&f, 0, friend, 50000) // our side has the listed id
		c := listed(config(t), 7, 0.5)
		for i, want := range []struct{ adds, tenths int64 }{{0, 350}, {4001, 700}, {12000, 1000}} {
			p := outputOf(t, f, i, c)
			n := p.Evidence.Counts
			if n["boss_damage"] != 6000 || n["add_damage"] != want.adds || n["add_weight_num"] != 1 || n["add_weight_den"] != 2 {
				t.Errorf("%s %d: counts %v", role, i, n)
			}
			if big.NewRat(n["baseline_damage_num"], n["baseline_damage_den"]).Cmp(big.NewRat(16001, 120000)) != 0 {
				t.Errorf("%s %d: middle %d/%d, want 16001/120000", role, i, n["baseline_damage_num"], n["baseline_damage_den"])
			}
			// Again from the stored counts: 70 at the middle, 0 at half, 100 at 130%.
			own := new(big.Rat).Mul(big.NewRat(n["add_damage"], 1), big.NewRat(n["add_weight_num"], n["add_weight_den"]))
			own.Add(own, big.NewRat(n["boss_damage"], 1)).Quo(own, big.NewRat(n["fight_ms"], 1))
			ratio, _ := own.Quo(own, big.NewRat(n["baseline_damage_num"], n["baseline_damage_den"])).Float64()
			points := 700 + (ratio-1)*1400
			if ratio > 1 {
				points = min(1000, 700+(ratio-1)*1000)
			}
			if d := points - float64(p.Tenths.V); !p.Tenths.Present || d < -0.5 || d > 0.5 {
				t.Errorf("%s %d: stored %v, from the counts %.2f", role, i, p.Tenths, points)
			}
			if i == 1 && p.Tenths.V != want.tenths || i == 2 && p.Tenths.V != want.tenths {
				t.Errorf("%s %d: %v, want %d", role, i, p.Tenths, want.tenths)
			}
		}
	}
}

// Without a list the counts and the score are the ones of before.
func TestNoListChangesNothing(t *testing.T) {
	f := fixture("dps", "dps", "dps")
	hits(&f, 1, listedMob, 5000)
	plain := outputOf(t, f, 1, config(t))
	if plain.Tenths != model.Some(700) {
		t.Errorf("unlisted add counted: %+v", plain)
	}
	for _, k := range []string{"add_damage", "add_weight_num", "add_weight_den"} {
		if _, ok := plain.Evidence.Counts[k]; ok {
			t.Errorf("count %s without a list", k)
		}
	}
	other := outputOf(t, f, 1, listed(config(t), 8, 0.5))
	if other.Tenths != plain.Tenths || len(other.Evidence.Counts) != len(plain.Evidence.Counts) {
		t.Errorf("another encounter's list changed it: %+v, was %+v", other, plain)
	}
}

// A public number counts the boss as before: same score, no new counts.
func TestListedAddsLeavePublicNumbers(t *testing.T) {
	f := fixture("dps", "dps")
	f.EncounterID, f.Specs = 3062, map[string]string{f.Players[0].ID: "WARRIOR.fury"}
	hits(&f, 0, listedMob, 90000)
	want, got := outputOf(t, f, 0, foreverConfig(t)), outputOf(t, f, 0, listed(foreverConfig(t), 3062, 0.5))
	if !model.IsExternalBaseline(want.Baseline) || got.Tenths != want.Tenths || got.Baseline != want.Baseline {
		t.Errorf("with a list %+v, without %+v", got, want)
	}
	if _, ok := got.Evidence.Counts["add_damage"]; ok {
		t.Error("new count next to a public number")
	}
}

// Council of Thorns: a Treant counts half, and it is no boss unit.
func TestCouncilTreants(t *testing.T) {
	c := config(t)
	f := fixture("dps", "dps", "dps")
	f.EncounterID = 3347
	hits(&f, 1, mt.Creature("Treant", 275929), 4000)
	hits(&f, 2, mt.Creature("Treant", 249823), 4000) // another boss's Treant
	if n := outputOf(t, f, 1, c).Evidence.Counts; n["add_damage"] != 4000 || n["add_weight_num"] != 1 || n["add_weight_den"] != 2 {
		t.Errorf("Treant: %v", n)
	}
	if n := outputOf(t, f, 2, c).Evidence.Counts; n["add_damage"] != 0 || n["add_weight_den"] != 2 {
		t.Errorf("another Treant: %v", n)
	}
	e, ok := c.Encounter(3347)
	if !ok || len(e.BossUnits) != 4 || len(e.MeleeUnits) != 0 {
		t.Fatalf("Council entry: %+v", e)
	}
	for _, u := range e.BossUnits {
		if u.Matches(275929) {
			t.Error("the Treant is a boss unit")
		}
	}
}

// The guard counts the boss and the listed adds, both in full.
func TestOutputGuardWithListedAdds(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		boss, listed, others int64
		scored               bool
	}{
		{"only listed adds", 0, 10000, 0, true},
		{"listed 12%, no boss", 0, 1200, 8800, true}, // half of it would be 6%
		{"boss 4%, listed 6%", 400, 600, 9000, true},
		{"boss 5%, no listed adds", 500, 0, 9500, false},
	} {
		for _, prefix := range []string{"Creature", "Vehicle"} {
			f := fixture("dps", "dps", "dps")
			var kept []model.Event
			for _, e := range f.Events {
				if e.Kind != model.Damage {
					kept = append(kept, e)
				}
			}
			boss, add := model.Actor{ID: f.BossUnits[0]}, listedMob
			add.ID = prefix + strings.TrimPrefix(add.ID, "Creature")
			f.Events = kept
			for i := range f.Players {
				hits(&f, i, boss, tc.boss)
				hits(&f, i, add, tc.listed)
				hits(&f, i, otherMob, tc.others)
			}
			if p := outputOf(t, f, 0, listed(config(t), 7, 0.5)); p.Tenths.Present != tc.scored {
				t.Errorf("%s (%s): %v, want a score: %v", tc.name, prefix, p.Tenths, tc.scored)
			}
		}
	}
}

// Everybody hits only listed adds: half value for all is the same as full.
func TestOnlyListedAdds(t *testing.T) {
	f := fixture("dps", "dps", "dps")
	f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool { return e.Kind == model.Damage })
	for i, n := range []int64{5001, 8003, 9007} {
		hits(&f, i, listedMob, n)
	}
	for i := range f.Players {
		half, full := outputOf(t, f, i, listed(config(t), 7, 0.5)), outputOf(t, f, i, listed(config(t), 7, 1))
		if !half.Tenths.Present || half.Tenths != full.Tenths {
			t.Errorf("%d: half %v, full %v", i, half.Tenths, full.Tenths)
		}
	}
}

// The guard's total holds every hostile unit, also one the log calls a
// Vehicle; a friendly one is no enemy.
func TestOutputGuardCountsVehicles(t *testing.T) {
	for _, tc := range []struct {
		name, prefix string
		flags        uint32
		boss         int64
		scored       bool
	}{
		{"creature, 9.99%", "Creature", 0xa48, 999, false},
		{"vehicle, 9.99%", "Vehicle", 0xa48, 999, false},
		{"vehicle, 10%", "Vehicle", 0xa48, 1000, true},
		{"friendly vehicle", "Vehicle", 0xa18, 999, true},
	} {
		f := fixture("dps", "dps", "dps")
		f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool { return e.Kind == model.Damage })
		other := otherMob
		other.ID, other.Flags = tc.prefix+strings.TrimPrefix(other.ID, "Creature"), tc.flags
		for i := range f.Players {
			hits(&f, i, model.Actor{ID: f.BossUnits[0]}, tc.boss)
			hits(&f, i, other, 10000-tc.boss)
		}
		if p := outputOf(t, f, 0, config(t)); p.Tenths.Present != tc.scored || p.Evidence.Counts["boss_damage"] != tc.boss {
			t.Errorf("%s: %v %v, want a score: %v", tc.name, p.Tenths, p.Evidence.Counts, tc.scored)
		}
	}
}

// On trash a Vehicle counts for nothing, as before.
func TestTrashOutputLeavesVehiclesOut(t *testing.T) {
	f := fixture("dps", "dps", "dps")
	f.Boss, f.EncounterID, f.BossUnits, f.EndMs = false, 0, nil, f.StartMs+f.DurationMs.V
	f.Events = slices.DeleteFunc(f.Events, func(e model.Event) bool { return e.Kind == model.Damage })
	mob, vehicle := otherMob, otherMob
	mob.Flags, vehicle.Flags = 0xa48, 0xa48
	vehicle.ID = "Vehicle" + strings.TrimPrefix(vehicle.ID, "Creature")
	for i := range f.Players {
		hits(&f, i, mob, 1000)
		hits(&f, i, vehicle, 5000)
	}
	if p := partOf(t, fightOf(t, model.RunDungeon, f, 0, config(t)), "output"); p.Evidence.Counts["boss_damage"] != 1000 {
		t.Errorf("%v", p.Evidence.Counts)
	}
}
