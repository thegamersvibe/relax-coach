package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// The part data carries the same eligible numbers the avoidable score uses,
// per ability: a per-spell mechanic's admitted hits and effective damage on
// the player (avoidable_spell_<id>_hits / _damage) and a carrier mechanic's
// splash hits charged to him (carrier_aura_<id>_hits). Hits on a role the
// mechanic excludes (a tank under a non-tank frontal), environmental hits,
// other spells and other victims are never in them, so an explanation that
// reads these keys cannot show the all-hit total. A key is written only when
// its count is above zero.
func TestAvoidableEligibleHitsPerAbility(t *testing.T) {
	f := fixture("tank", "dps", "dps")
	tank, d, e := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	hit := func(ms, id int64, dst model.Actor, amount, overkill int64) model.Event {
		return mt.At(ms).Src(boss).Dst(dst).Spell(id, "Synthetic hit").Damage(amount, overkill).Build()
	}
	f.Events = append(f.Events, maxHealth(tank, 101000, 100000), maxHealth(d, 101000, 100000), maxHealth(e, 101000, 100000),
		hit(102000, 900, tank, 30000, 0), hit(102100, 900, tank, 30000, 0), hit(102200, 900, tank, 30000, 0), // frontal on the tank: not eligible
		hit(102300, 900, d, 8000, 0), hit(102400, 900, d, 9000, 4000), // eligible: 2 hits, 13000 effective
		mt.At(102500).Dst(d).Spell(900, "Synthetic hit").Damage(50000, 0).Build(), // environmental
		hit(102600, 901, d, 50000, 0),   // not a mechanic
		hit(102700, 910, d, 7000, 0),    // every role
		hit(102800, 910, tank, 6000, 0), // every role: the tank's one eligible hit
		hit(102900, 910, e, 0, 0),       // a fully absorbed hit: counted, but no damage key
		mt.At(103000).Src(boss).Dst(e).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(103100).Src(e).Dst(d).Spell(502, "Synthetic splash").Damage(5000, 0).Build(),    // charged to e
		mt.At(103200).Src(e).Dst(tank).Spell(502, "Synthetic splash").Damage(5000, 0).Build(), // charged to e
		mt.At(103300).Src(e).Dst(e).Spell(502, "Synthetic splash").Damage(5000, 0).Build(),    // own hit: free
		mt.At(104000).Src(boss).Dst(e).Spell(501, "Mark").Aura(model.AuraRemoved, "DEBUFF").Build(),
	)
	c := withRule(config(t), perSpell(900, "dps", "healer"), perSpell(910), carrierMechanic(0, 0, nil))
	for _, tc := range []struct {
		p    model.Actor
		want map[string]int64
	}{
		{tank, map[string]int64{"avoidable_spell_910_hits": 1, "avoidable_spell_910_damage": 6000}},
		{d, map[string]int64{"avoidable_spell_900_hits": 2, "avoidable_spell_900_damage": 13000, "avoidable_spell_910_hits": 1, "avoidable_spell_910_damage": 7000}},
		{e, map[string]int64{"carrier_aura_501_hits": 2, "avoidable_spell_910_hits": 1}},
	} {
		got := avoidableCounts(t, f, c, tc.p).Evidence.Counts
		for _, k := range []string{"avoidable_spell_900_hits", "avoidable_spell_900_damage", "avoidable_spell_901_hits", "avoidable_spell_910_hits", "avoidable_spell_910_damage", "carrier_aura_501_hits"} {
			if v, ok := got[k]; v != tc.want[k] || ok != (tc.want[k] != 0) {
				t.Errorf("%s %s = %d (present %v), want %d", tc.p.Name, k, v, ok, tc.want[k])
			}
		}
		// The per-ability damage adds up to the scored avoidable damage.
		var sum int64
		for _, k := range []string{"avoidable_spell_900_damage", "avoidable_spell_910_damage"} {
			sum += got[k]
		}
		if sum != got["avoidable_damage"] || got["carrier_splash_hits"] != got["carrier_aura_501_hits"] {
			t.Errorf("%s per-ability totals %d/%d vs avoidable_damage %d, carrier_splash_hits %d", tc.p.Name, sum, got["carrier_aura_501_hits"], got["avoidable_damage"], got["carrier_splash_hits"])
		}
	}
}
