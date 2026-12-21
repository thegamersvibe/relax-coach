package score_test

// False blame on the Hyjal avoidable measures: a player is never charged for
// a hit he could not have avoided or that another player caused. Synthetic
// fixtures (P1-P4), run through death.Review and score.Score with the shipped
// rules.
import (
	"fmt"
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

const (
	fbStart       int64 = 100000
	fbPool        int64 = 1263738 // Rotting Spit pool
	fbWater       int64 = 1328846 // Boiling Water
	fbMiasma      int64 = 1298630 // Reeking Miasma pulse
	fbMiasmaAura  int64 = 1298627
	fbWail        int64 = 1287735 // Piercing Wail stun
	fbWrath       int64 = 1250396
	fbWrathAura   int64 = 1250387
	fbRoots       int64 = 1250381
	fbGharalis    int64 = 3345
	fbBandalar    int64 = 3337
	fbResurrectID int64 = 20748
)

func fbP(n int) model.Actor {
	return model.Actor{ID: fmt.Sprintf("Player-999-FB00000%d", n), Name: fmt.Sprintf("P%d", n), Flags: 0x512}
}
func fbBoss(enc int64) model.Actor {
	if enc == fbGharalis {
		return model.Actor{ID: "Vehicle-0-0-0-0-250075-00000001", Name: "Synthetic boss", Flags: 0xa48}
	}
	return model.Actor{ID: "Creature-0-0-0-0-249790-00000001", Name: "Synthetic boss", Flags: 0xa48}
}
func fbEvent(at int64, kind model.Kind, src, dst model.Actor, spell int64) model.Event {
	return model.Event{TimeMs: fbStart + at, Kind: kind, Src: src, Dst: dst, SpellID: spell}
}
func fbHit(at int64, src, dst model.Actor, spell, amount int64) model.Event {
	e := fbEvent(at, model.Damage, src, dst, spell)
	e.Amount = model.Some(amount)
	e.Overkill = model.Some(-1)
	return e
}
func fbAura(at int64, kind model.Kind, who model.Actor, spell int64) model.Event {
	e := fbEvent(at, kind, model.Actor{}, who, spell)
	e.AuraType = "DEBUFF"
	return e
}
func fbDied(at int64, who model.Actor) model.Event {
	e := fbEvent(at, model.UnitDied, model.Actor{}, who, 0)
	e.DiedFlag = model.Some(0)
	return e
}
func fbFight(enc int64, ev ...model.Event) model.Fight {
	f := model.Fight{ID: "fb-synthetic", EncounterID: enc, StartMs: fbStart, EndMs: fbStart + 60000, DurationMs: model.Some(60000), Success: model.Some(1), Boss: true, InstanceID: 2981, RunInstanceID: 2981, GroupSize: 20,
		Players: []model.Actor{fbP(1), fbP(2), fbP(3), fbP(4), fbP(5), fbP(6)}, BossUnits: []string{fbBoss(enc).ID}, Roles: map[string]string{}, Owners: map[string]string{}, Specs: map[string]string{}, Classes: map[string]string{}}
	for i, p := range f.Players {
		f.Roles[p.ID] = "dps"
		if i == 2 {
			f.Roles[p.ID] = "tank"
		}
		if i == 3 {
			f.Roles[p.ID] = "healer"
		}
		f.Events = append(f.Events, fbEvent(10, model.CastSuccess, p, fbBoss(enc), 100),
			model.Event{TimeMs: fbStart + 20, InfoUnit: p.ID, HP: model.Some(8000), HPMax: model.Some(10000)})
	}
	for i := range ev {
		if ev[i].AuraType == "DEBUFF" {
			ev[i].Src = fbBoss(enc)
		}
	}
	f.Events = append(f.Events, ev...)
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return f
}

// fbCounts scores the fight (deaths reviewed when review is set) and returns
// player n's mechanics evidence counts.
func fbCounts(t *testing.T, f model.Fight, n int, review bool) map[string]int64 {
	t.Helper()
	// The carrier and pool fixtures need the retired 3345 entry.
	c := withRetiredGharalis(t, noRescueConfig(t))
	var ds []model.Death
	if review {
		var err error
		if ds, _, _, err = death.Review(f, f.EndMs+60000, c); err != nil {
			t.Fatal(err)
		}
	}
	for _, ns := range score.Score([]model.Fight{f}, ds, nil, c) {
		if ns.PlayerID != fbP(n).ID {
			continue
		}
		for _, fs := range ns.Fights {
			for _, p := range fs.Parts {
				if p.Name == "mechanics" {
					return p.Evidence.Counts
				}
			}
		}
	}
	t.Fatal("mechanics part absent")
	return nil
}
func fbWant(t *testing.T, counts map[string]int64, key string, want int64) {
	t.Helper()
	if counts[key] != want {
		t.Errorf("%s=%d, want %d", key, counts[key], want)
	}
}

// Carrier attribution: the hit's own source decides. A splash on another
// holder is the source's fault, never an own hit.
func TestFalseBlameCarrierCrossHitChargesSource(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbAura(1000, model.AuraApplied, fbP(2), fbMiasmaAura), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2)))
	p1 := fbCounts(t, f, 1, true)
	fbWant(t, p1, "carrier_splash_hits", 1)
	fbWant(t, p1, "owned_deaths", 1)
	fbWant(t, fbCounts(t, f, 2, true), "owned_deaths", 0)
}

// A pulse from a carrier who just washed it off is not moved to the one
// remaining holder.
func TestFalseBlameCleansedCarrierNotReassigned(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbAura(1000, model.AuraApplied, fbP(2), fbMiasmaAura), fbAura(6000, model.AuraRemoved, fbP(1), fbMiasmaAura), fbHit(6050, fbP(1), fbP(5), fbMiasma, 361), fbDied(6060, fbP(5)))
	p2 := fbCounts(t, f, 2, true)
	fbWant(t, p2, "carrier_splash_hits", 0)
	fbWant(t, p2, "owned_deaths", 0)
}

// An absent or contradictory source never falls back to the sole holder.
func TestFalseBlameUnknownOrContradictorySource(t *testing.T) {
	for _, tc := range []struct {
		name string
		src  model.Actor
	}{{"empty", model.Actor{}}, {"other_player", fbP(2)}, {"unowned_pet", model.Actor{ID: "Pet-0-0-0-0-1-00000001", Flags: 0x1112}}, {"unrelated_vehicle", model.Actor{ID: "Vehicle-0-0-0-0-999999-00000001", Flags: 0xa48}}} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, tc.src, fbP(5), fbMiasma, 361), fbDied(6010, fbP(5)))
			p1 := fbCounts(t, f, 1, true)
			fbWant(t, p1, "carrier_splash_hits", 0)
			fbWant(t, p1, "owned_deaths", 0)
		})
	}
}

// A carrier's death ends his application, even with no removal line.
func TestFalseBlameDeadCarrierCannotOwnLaterSplash(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbDied(4000, fbP(1)), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2)))
	p1 := fbCounts(t, f, 1, true)
	fbWant(t, p1, "carrier_splash_hits", 0)
	fbWant(t, p1, "owned_deaths", 0)
}

// A stunned carrier cannot leave; a stunned neighbour cannot step away.
func TestFalseBlameStunnedCarrierNotCharged(t *testing.T) {
	for _, who := range []int{1, 2} {
		t.Run(fmt.Sprint("P", who), func(t *testing.T) {
			f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbAura(5000, model.AuraApplied, fbP(who), fbWail), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2)))
			p1 := fbCounts(t, f, 1, true)
			fbWant(t, p1, "carrier_splash_hits", 0)
			fbWant(t, p1, "owned_deaths", 0)
		})
	}
}

// Reaction: two pools landing together are one warning, not a stay.
func TestFalseBlameReactionSimultaneousPools(t *testing.T) {
	other := model.Actor{ID: "Creature-0-0-0-0-250076-00000002", Name: "Synthetic add", Flags: 0xa48}
	for _, gap := range []int64{0, 1, 50} {
		t.Run(fmt.Sprint(gap), func(t *testing.T) {
			f := fbFight(fbGharalis, fbHit(5000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(5000+gap, other, fbP(1), fbPool, 900))
			fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 0)
		})
	}
}

// Reaction: a warning taken in an earlier life does not carry into the next.
func TestFalseBlameReactionNewLife(t *testing.T) {
	f := fbFight(fbGharalis, fbHit(5000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbDied(5010, fbP(1)), fbEvent(6000, model.Resurrect, fbP(4), fbP(1), fbResurrectID), fbHit(6100, fbBoss(fbGharalis), fbP(1), fbPool, 900))
	fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 0)
}

// Movement: acid arriving during the compulsory stun is neither damage nor
// an owned death.
func TestFalseBlameForcedPositionPoolDeath(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbWail), fbHit(2000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(3000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbDied(3010, fbP(1)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "owned_deaths", 0)
}

// Movement: the first tick after the stun fades is a fresh warning.
func TestFalseBlameLockEndsStay(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbWail), fbHit(2000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbAura(9000, model.AuraRemoved, fbP(1), fbWail), fbHit(11000, fbBoss(fbGharalis), fbP(1), fbPool, 900))
	fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 0)
}

// Heaven's Wrath is off until its carrier can be proven from the log, and a
// rooted carrier cannot run.
func TestFalseBlameWrathNotCharged(t *testing.T) {
	f := fbFight(fbBandalar, fbAura(1000, model.AuraApplied, fbP(1), fbRoots), fbAura(2000, model.AuraApplied, fbP(1), fbWrathAura), fbHit(7200, fbBoss(fbBandalar), fbP(2), fbWrath, 2980), fbDied(7210, fbP(2)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "carrier_splash_hits", 0)
	fbWant(t, p, "owned_deaths", 0)
	c := config(t)
	r, _ := c.Encounter(fbBandalar)
	for _, m := range r.Mechanics {
		if m.Charge == cfg.ChargeCarrier || m.Spell.ID == fbWrath {
			t.Fatalf("Heaven's Wrath still enabled: %+v", m.ID)
		}
	}
}

// An exempt fatal dip does not borrow an earlier admitted hit's admission.
func TestFalseBlameExemptKillingBlow(t *testing.T) {
	f := fbFight(fbGharalis, fbHit(1000, fbP(1), fbP(1), fbWater, 100), fbAura(2000, model.AuraApplied, fbP(1), fbMiasmaAura), fbAura(3000, model.AuraRemoved, fbP(1), fbMiasmaAura), fbHit(3100, fbP(1), fbP(1), fbWater, 3093), fbDied(3110, fbP(1)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 100)
	fbWant(t, p, "owned_deaths", 0)
}

// An admitted killing blow still owns the death.
func TestFalseBlameAdmittedKillingBlowOwned(t *testing.T) {
	f := fbFight(fbGharalis, fbHit(10000, fbP(1), fbP(1), fbWater, 3093), fbDied(10010, fbP(1)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 3093)
	fbWant(t, p, "owned_deaths", 1)
}

// Wipe tails: damage after the wipe call is not charged, like the death.
func TestFalseBlameAfterWipeNotCharged(t *testing.T) {
	wipe := []model.Event{fbDied(1000, fbP(3)), fbDied(1100, fbP(2)), fbDied(1200, fbP(5))}
	t.Run("water", func(t *testing.T) {
		f := fbFight(fbGharalis, append(wipe, fbHit(6000, fbP(1), fbP(1), fbWater, 3093), fbDied(6010, fbP(1)))...)
		f.Success = model.Some(0)
		p := fbCounts(t, f, 1, true)
		fbWant(t, p, "avoidable_damage", 0)
		fbWant(t, p, "owned_deaths", 0)
	})
	t.Run("miasma", func(t *testing.T) {
		f := fbFight(fbGharalis, append(wipe, fbAura(500, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, fbP(1), fbP(6), fbMiasma, 361))...)
		f.Success = model.Some(0)
		fbWant(t, fbCounts(t, f, 1, true), "carrier_splash_hits", 0)
	})
	t.Run("before_call_charged", func(t *testing.T) {
		f := fbFight(fbGharalis, append(wipe, fbHit(900, fbP(1), fbP(1), fbWater, 3093))...)
		f.Success = model.Some(0)
		fbWant(t, fbCounts(t, f, 1, true), "avoidable_damage", 3093)
	})
}

// Controls: real mistakes stay charged.
func TestFalseBlameControls(t *testing.T) {
	t.Run("pool_stay_charged", func(t *testing.T) {
		f := fbFight(fbGharalis, fbHit(5000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(6000, fbBoss(fbGharalis), fbP(1), fbPool, 900))
		fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 900)
	})
	t.Run("pool_before_lock_charged", func(t *testing.T) {
		f := fbFight(fbGharalis, fbHit(5000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(6000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbAura(6500, model.AuraApplied, fbP(1), fbWail), fbHit(7000, fbBoss(fbGharalis), fbP(1), fbPool, 900))
		fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 900)
	})
	t.Run("pool_stay_after_lock_charged", func(t *testing.T) {
		f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbWail), fbAura(9000, model.AuraRemoved, fbP(1), fbWail), fbHit(11000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbHit(12000, fbBoss(fbGharalis), fbP(1), fbPool, 900))
		fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 900)
	})
	t.Run("miasma_source_charged_after_grace_and_cap", func(t *testing.T) {
		ev := []model.Event{fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(3999, fbP(1), fbP(2), fbMiasma, 361)}
		for i := 0; i < 10; i++ {
			ev = append(ev, fbHit(4000+int64(i)*1500, fbP(1), fbP(2), fbMiasma, 361))
		}
		fbWant(t, fbCounts(t, fbFight(fbGharalis, ev...), 1, false), "carrier_splash_hits", 5)
	})
	t.Run("miasma_after_stun_charged", func(t *testing.T) {
		f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbAura(2000, model.AuraApplied, fbP(1), fbWail), fbAura(4000, model.AuraRemoved, fbP(1), fbWail), fbHit(8000, fbP(1), fbP(2), fbMiasma, 361))
		fbWant(t, fbCounts(t, f, 1, false), "carrier_splash_hits", 1)
	})
	t.Run("own_pulse_free", func(t *testing.T) {
		f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(5000, fbP(1), fbP(1), fbMiasma, 361), fbDied(5010, fbP(1)))
		p := fbCounts(t, f, 1, true)
		fbWant(t, p, "carrier_splash_hits", 0)
		fbWant(t, p, "owned_deaths", 0)
	})
	t.Run("water_dip_then_return", func(t *testing.T) {
		f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(2000, fbP(1), fbP(1), fbWater, 3093), fbAura(2100, model.AuraRemoved, fbP(1), fbMiasmaAura), fbHit(3600, fbP(1), fbP(1), fbWater, 3093), fbHit(3601, fbP(1), fbP(1), fbWater, 3093))
		fbWant(t, fbCounts(t, f, 1, false), "avoidable_damage", 3093)
	})
}
