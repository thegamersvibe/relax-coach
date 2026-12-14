package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// buiden's review of 2825af4 (13 Dec): the corpse exclusion must reach the
// death rule too. Shipped rules, death.Review + score.Score, P1 DPS.

const fbWildSlash int64 = 1250494 // Bandalar, a plain per-spell mechanic (no reaction, exemption or lock fields)
const fbOther int64 = 999         // a spell no mechanic names

func fbHPAt(at int64, who model.Actor, hp int64) model.Event {
	return model.Event{TimeMs: fbStart + at, InfoUnit: who.ID, HP: model.Some(hp), HPMax: model.Some(10000)}
}
func fbRez(at int64, who model.Actor) model.Event {
	return fbEvent(at, model.Resurrect, fbP(4), who, fbResurrectID)
}

// 1. Hits taken while dead are left out of the spell-majority total: the live
// Boiling Water hit holds the majority of what he took alive, so the death is
// his (900 / 1, as without the corpse hit). Also when the corpse damage is
// another spell, which would otherwise take the majority from Boiling Water.
func TestFalseBlameCorpseDamageLeavesTheMajorityTotal(t *testing.T) {
	boss := fbBoss(fbGharalis)
	for _, tc := range []struct {
		name   string
		corpse model.Event
	}{
		{"boiling_water_on_the_corpse", fbHit(4000, boss, fbP(1), fbWater, 900)},
		{"other_spell_on_the_corpse", fbHit(4000, boss, fbP(1), fbOther, 2000)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbDied(2000, fbP(1)), tc.corpse, fbRez(4100, fbP(1)), fbHPAt(4200, fbP(1), 1200),
				fbHit(4900, boss, fbP(1), fbWater, 900), fbHit(5000, boss, fbP(1), fbOther, 300), fbDied(5010, fbP(1)))
			p := fbCounts(t, f, 1, true)
			fbWant(t, p, "avoidable_damage", 900)
			fbWant(t, p, "owned_deaths", 1)
		})
	}
}

// 2. The corpse exclusion holds for every mechanic, also one with no
// reaction, exemption or lock fields: a Wild Slash hit on the corpse gives
// no death (0 / 0, as without it). Also when he dies again on the corpse
// (a never-accepted resurrection) and that hit is the last one.
func TestFalseBlameCorpseHitOwnsNoPlainMechanicDeath(t *testing.T) {
	boss := fbBoss(fbBandalar)
	for _, tc := range []struct {
		name string
		ev   []model.Event
	}{
		{"revived_then_other_spell", []model.Event{fbDied(2000, fbP(1)), fbHit(4000, boss, fbP(1), fbWildSlash, 900), fbRez(4100, fbP(1)), fbHPAt(4200, fbP(1), 300), fbHit(5000, boss, fbP(1), fbOther, 300), fbDied(5010, fbP(1))}},
		{"dies_again_on_the_corpse", []model.Event{fbDied(2000, fbP(1)), fbRez(4100, fbP(1)), fbHPAt(4200, fbP(1), 0), fbHit(4500, boss, fbP(1), fbWildSlash, 900), fbDied(4510, fbP(1))}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := fbCounts(t, fbFight(fbBandalar, tc.ev...), 1, true)
			fbWant(t, p, "avoidable_damage", 0)
			fbWant(t, p, "owned_deaths", 0)
		})
	}
}

// 3. The corpse ends at the effective revival (cfg.Revivals: his first
// positive sample after a contradicted resurrection), not at the RESURRECT
// line: the Rotting Spit tick at 4300 is on the corpse and is no warning for
// the 4900 tick, so neither is charged and the death is not his (0 / 0, as
// without the 4300 tick).
func TestFalseBlameCorpseEndsAtTheEffectiveRevival(t *testing.T) {
	boss := fbBoss(fbGharalis)
	f := fbFight(fbGharalis, fbDied(2000, fbP(1)), fbRez(4100, fbP(1)), fbHPAt(4200, fbP(1), 0), fbHit(4300, boss, fbP(1), fbPool, 900),
		fbHPAt(4800, fbP(1), 900), fbHit(4900, boss, fbP(1), fbPool, 900), fbDied(4910, fbP(1)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "owned_deaths", 0)
}
