package score_test

// Follow-ups to the avoidable false-blame fixes: a backward clock step, a
// resurrection that later health evidence contradicts, the meaning of a
// carrier mechanic's roles, a hit on a corpse, a missing damage amount and
// the wipe-call cutoff at the call's own millisecond. Synthetic fixtures
// (P1-P6) with the shipped rules.
import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// fbCountsWith is fbCounts with a given config.
func fbCountsWith(t *testing.T, f model.Fight, c cfg.Config, n int, review bool) map[string]int64 {
	t.Helper()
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

// stamp moves the n-th event of the given kind and spell (log order kept)
// to time at: a backward clock step when at is before the line ahead of it.
func stamp(t *testing.T, f *model.Fight, kind model.Kind, spell int64, n int, at int64) {
	t.Helper()
	for i := range f.Events {
		if f.Events[i].Kind == kind && f.Events[i].SpellID == spell {
			if n == 0 {
				f.Events[i].TimeMs = fbStart + at
				return
			}
			n--
		}
	}
	t.Fatal("setup: event to stamp not found")
}

// A backward clock step in the pull's log order: as the death engine refuses
// the fight, the avoidable measure admits no hit from timing evidence and is
// unmeasured (never a charge, never a perfect 100). A monotonic pull with the
// same hits stays charged.
func TestFalseBlameBackwardClockCannotCharge(t *testing.T) {
	for _, tc := range []struct {
		name   string
		step   bool
		damage int64
		owned  int64
	}{{"monotonic", false, 1800, 1}, {"backward_step", true, 0, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbHit(5000, fbP(1), fbP(1), fbWater, 900), fbHit(5100, fbP(1), fbP(1), fbWater, 900), fbDied(5200, fbP(1)))
			if tc.step {
				stamp(t, &f, model.Damage, fbWater, 1, 4000)
			}
			p := fbCounts(t, f, 1, true)
			fbWant(t, p, "avoidable_damage", tc.damage)
			fbWant(t, p, "owned_deaths", tc.owned)
			measured := int64(1)
			if tc.step {
				measured = 0
			}
			fbWant(t, p, "measured.avoidable", measured)
		})
	}
}

// The same contract for the carrier splash: a backward step charges no splash.
func TestFalseBlameBackwardClockChargesNoSplash(t *testing.T) {
	for _, tc := range []struct {
		name           string
		step           bool
		want, measured int64
	}{{"monotonic", false, 1, 1}, {"backward_step", true, 0, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbHit(6100, fbP(5), fbP(5), 1, 10))
			if tc.step {
				stamp(t, &f, model.Damage, 1, 0, 5000)
			}
			p := fbCounts(t, f, 1, false)
			fbWant(t, p, "carrier_splash_hits", tc.want)
			fbWant(t, p, "measured.avoidable", tc.measured)
		})
	}
}

// A stun applied at 8500 whose REMOVE is stamped 2000 but logged after it:
// in line order the stun is over, by the timestamps the player is stunned at
// 9000. With the backward step nothing is admitted.
func TestFalseBlameBackwardClockTimestampedStun(t *testing.T) {
	f := fbFight(fbGharalis, fbAura(8500, model.AuraApplied, fbP(1), fbWail), fbAura(8600, model.AuraRemoved, fbP(1), fbWail), fbHit(9000, fbP(1), fbP(1), fbWater, 1500), fbHit(9500, fbP(1), fbP(1), fbWater, 1500), fbHit(12000, fbP(1), fbP(1), fbWater, 1500))
	stamp(t, &f, model.AuraRemoved, fbWail, 0, 2000)
	p := fbCounts(t, f, 1, false)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "measured.avoidable", 0)
}

// (d) The only tank dies; a RESURRECT names him, but his next health sample
// still reads 0: he is not alive, so a boss swing on a DPS is no aggro
// episode, before or after the contradicting sample. A positive sample after
// it (the resurrection accepted later) makes him alive from that sample; a
// resurrection his next sample confirms counts at once. With the shipped
// rules the sole tank's death calls the wipe (wipe_all_tanks_dead), which
// already frees every later swing; a custom rule without that call shows it.
func TestFalseBlameContradictedResurrectionKeepsTankDead(t *testing.T) {
	c := config(t)
	c.Scoring.Death.WipeAllTanksDead = false
	boss := fbBoss(fbGloomlurker)
	tank := fbP(3)
	sample := func(at, hp int64) model.Event {
		return model.Event{TimeMs: fbStart + at, InfoUnit: tank.ID, HP: model.Some(hp), HPMax: model.Some(10000)}
	}
	rez := fbEvent(10000, model.Resurrect, fbP(4), tank, fbResurrectID)
	for _, tc := range []struct {
		name string
		ev   []model.Event
		want int64
	}{
		{"zero_after_resurrect", []model.Event{rez, sample(11000, 0), fbSwing(12000, boss, fbP(1))}, 0},
		{"swing_before_zero_sample", []model.Event{rez, fbSwing(10500, boss, fbP(1)), sample(11000, 0)}, 0},
		{"accepted_later", []model.Event{rez, sample(11000, 0), sample(13000, 9000), fbSwing(14000, boss, fbP(1))}, 1},
		{"accepted_later_swing_before", []model.Event{rez, sample(11000, 0), fbSwing(12000, boss, fbP(1)), sample(13000, 9000)}, 0},
		{"confirmed", []model.Event{rez, sample(11000, 9000), fbSwing(12000, boss, fbP(1))}, 1},
		{"no_sample", []model.Event{rez, fbSwing(12000, boss, fbP(1))}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := append([]model.Event{fbDied(1000, tank)}, tc.ev...)
			fbWant(t, fbCountsWith(t, fbFight(fbGloomlurker, ev...), c, 1, false), "aggro_episodes", tc.want)
		})
	}
}

// (e) A carrier mechanic's roles mean who can be charged (the carrier), for
// the splash and the death alike: with roles [dps] a tank holder owns
// neither the splash nor the DPS victim's death; with roles [tank] he owns
// both.
func TestFalseBlameCarrierRoleAgreement(t *testing.T) {
	for _, tc := range []struct {
		name string
		role string
		want int64
	}{{"carrier_role_not_listed", "dps", 0}, {"carrier_role_listed", "tank", 1}} {
		t.Run(tc.name, func(t *testing.T) {
			c := withRetiredGharalis(t, config(t))
			for i := range c.Encounters.Encounters {
				if c.Encounters.Encounters[i].ID != fbGharalis {
					continue
				}
				for j := range c.Encounters.Encounters[i].Mechanics {
					if m := &c.Encounters.Encounters[i].Mechanics[j]; m.Charge == cfg.ChargeCarrier {
						m.Roles = []string{tc.role}
					}
				}
			}
			f := fbFight(fbGharalis, fbAura(1000, model.AuraApplied, fbP(3), fbMiasmaAura), fbHit(6000, fbP(3), fbP(1), fbMiasma, 361), fbDied(6010, fbP(1)))
			p := fbCountsWith(t, f, c, 3, true)
			fbWant(t, p, "carrier_splash_hits", tc.want)
			fbWant(t, p, "owned_deaths", tc.want)
		})
	}
}

// (g) A pool tick on a dead player is no warning for his next life: after
// the resurrection his first live tick is a new warning, not charged.
func TestFalseBlameCorpseTickIsNoWarning(t *testing.T) {
	f := fbFight(fbGharalis, fbDied(2000, fbP(1)), fbHit(4000, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbEvent(4100, model.Resurrect, fbP(4), fbP(1), fbResurrectID), fbHit(4900, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbDied(4910, fbP(1)))
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "avoidable_damage", 0)
	fbWant(t, p, "owned_deaths", 0)
}

// (h) An admitted hit with no damage amount: the measure is unmeasured, not
// a clean 100. The same hit with its amount is charged.
func TestFalseBlameMissingAmountIsUnmeasured(t *testing.T) {
	for _, tc := range []struct {
		name     string
		missing  bool
		measured int64
	}{{"amount", false, 1}, {"missing_amount", true, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			second := fbHit(3000, fbBoss(fbGharalis), fbP(1), fbPool, 900)
			if tc.missing {
				second.Amount, second.Overkill = model.Opt{}, model.Opt{}
			}
			f := fbFight(fbGharalis, fbHit(2000, fbBoss(fbGharalis), fbP(1), fbPool, 900), second)
			fbWant(t, fbCounts(t, f, 1, false), "measured.avoidable", tc.measured)
		})
	}
}

// The wipe-call cutoff is strict, as for the deaths and aggro: a hit at the
// call's own millisecond is still charged, one after it is not. P4, the only
// healer, dies at 2000: the wipe is called there.
func TestFalseBlameAvoidableCutoffAtWipeCallMs(t *testing.T) {
	for _, tc := range []struct {
		name string
		at   int64
		want int64
	}{{"at the call ms", 2000, 900}, {"after the call", 2001, 0}} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbHit(1500, fbBoss(fbGharalis), fbP(1), fbPool, 900), fbDied(2000, fbP(4)), fbHit(tc.at, fbBoss(fbGharalis), fbP(1), fbPool, 900))
			f.Success = model.Some(0)
			fbWant(t, fbCounts(t, f, 1, true), "avoidable_damage", tc.want)
		})
	}
}
