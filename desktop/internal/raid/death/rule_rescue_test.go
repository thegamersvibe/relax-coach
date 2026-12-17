package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Scoring 1.10.5 section 3: the unhealed charge needs a realistic rescue.
// The fixtures copy the shapes of the 16 Dec verdicts with synthetic units.

func rescueConfig() cfg.Config {
	c := config()
	c.Scoring.GCDMs = ptr(1500)
	c.Scoring.Death.RescueReactionMs = ptr(1000)
	c.Scoring.Death.HealRangeYd = ptr(40)
	c.Scoring.Death.RescuePositionMs = ptr(3000)
	half := .5
	c.Scoring.Healer.LowHealthFraction = &half
	return c
}

func at(ms int64, who model.Actor, xYd, yYd int64) model.Event {
	return model.Event{TimeMs: ms, InfoUnit: who.ID, X: model.Some(xYd * 100), Y: model.Some(yYd * 100)}
}

func unitSample(ms int64, who model.Actor, hp, hpMax int64) model.Event {
	return model.Event{TimeMs: ms, InfoUnit: who.ID, HP: model.Some(hp), HPMax: model.Some(hpMax)}
}

// bleed is the A1 shape: a 9 s bleed of 100 a second on a 1000 health
// player, no heal, every healer in range in the last 3 s.
func bleed(extra ...model.Event) model.Fight {
	events := []model.Event{sample(500, 1000, 1000)}
	for ms := int64(1000); ms <= 9000; ms += 1000 {
		events = append(events, hit(ms, boss, victim, 81, 100))
	}
	events = append(events, sample(2500, 800, 1000), sample(4500, 600, 1000), sample(6500, 400, 1000), sample(8500, 200, 1000),
		modeltest.At(9400).Src(boss).Dst(victim).Spell(81, "Synthetic ability").Damage(300, 200).Build(),
		at(8000, victim, 0, 0), at(8000, healer, 10, 0), at(8000, healer2, 30, 0))
	events = append(events, extra...)
	events = append(events, died(9500, victim))
	return chronological(fight(events...))
}

// T5: the bleed stays a charge on every eligible healer.
func TestRescueBleedChargesHealersInRange(t *testing.T) {
	d := forVictim(t, bleed(), rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
}

// T5: a healer dead in the rescue window is not an owner.
func TestRescueDeadHealerIsNotOwner(t *testing.T) {
	d := forVictim(t, bleed(died(7000, healer2)), rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
}

// T2: a healer dead at the start of the window and rezzed inside it is not
// an owner (he was not alive throughout).
func TestRescueRezzedHealerIsNotOwner(t *testing.T) {
	rez := modeltest.At(5000).Src(other).Dst(healer2).Build()
	rez.Kind = model.Resurrect
	d := forVictim(t, bleed(died(3000, healer2), rez, unitSample(5100, healer2, 500, 1000)), rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
}

// T4: a healer seen at 0 health in the window (the post-lethal casting
// state) is not an owner.
func TestRescueZeroHealthHealerIsNotOwner(t *testing.T) {
	d := forVictim(t, bleed(unitSample(8000, healer2, 0, 1000)), rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
}

// A healer out of range (over 40 yards) or busy (a resurrection, or healing
// another player at or below half health) is not an owner.
func TestRescueRangeAndBusy(t *testing.T) {
	far := bleed()
	for i, e := range far.Events {
		if e.InfoUnit == healer2.ID && e.X.Present {
			far.Events[i].X = model.Some(4100)
		}
	}
	wantDeath(t, forVictim(t, far, rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
	rez := modeltest.At(7000).Src(healer2).Dst(tank).Build()
	rez.Kind = model.Resurrect
	wantDeath(t, forVictim(t, bleed(rez), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
	// Triage that leaves no free stretch of gcd + reaction (2.5 s) in the
	// window [3000, 9500]: heals on a player at 30% at 4500, 6500 and 8500.
	var triage []model.Event
	for _, ms := range []int64{4500, 6500, 8500} {
		triage = append(triage, unitSample(ms-100, other, 300, 1000), modeltest.At(ms).Src(healer2).Dst(other).Heal(400, 0).Build())
	}
	wantDeath(t, forVictim(t, bleed(triage...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
	// The A1 shape: one heal on a low tank 6.5 s before the death leaves him
	// 6.5 s free: not busy, charged.
	once := []model.Event{unitSample(2900, other, 300, 1000), modeltest.At(3000).Src(healer2).Dst(other).Heal(400, 0).Build()}
	wantDeath(t, forVictim(t, bleed(once...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
	topUp := []model.Event{unitSample(6900, other, 900, 1000), modeltest.At(7000).Src(healer2).Dst(other).Heal(50, 0).Build()}
	wantDeath(t, forVictim(t, bleed(topUp...), rescueConfig()), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
}

// T6: with positions missing, range is unknown: no owner, an incident that
// says so.
func TestRescueRangeUnknownIsAnIncident(t *testing.T) {
	f := bleed()
	kept := f.Events[:0]
	for _, e := range f.Events {
		if !e.X.Present {
			kept = append(kept, e)
		}
	}
	f.Events = kept
	d := forVictim(t, f, rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerNobody, "")
	if d.Note != "range unknown" {
		t.Fatalf("note %q", d.Note)
	}
}

// A death the last 2.5 s decided (gcd 1.5 s + reaction 1 s): before then a
// full heal would not have saved him. No charge: an incident with its reason.
func TestRescueNoWindowIsAnIncident(t *testing.T) {
	f := chronological(fight(sample(500, 1000, 1000), hit(4000, boss, victim, 81, 50),
		hit(6600, boss, victim, 81, 400), hit(7200, boss, victim, 81, 400), sample(7300, 150, 1000),
		modeltest.At(8800).Src(boss).Dst(victim).Spell(81, "Synthetic ability").Damage(400, 250).Build(),
		at(8000, victim, 0, 0), at(8000, healer, 10, 0), at(8000, healer2, 30, 0), died(9000, victim)))
	if d := forVictim(t, f, config()); d.Cause != model.CauseUnhealed || d.OwnerKind != model.OwnerHealers {
		t.Fatalf("control: 1.10.4 charges it: %+v", d)
	}
	d := forVictim(t, f, rescueConfig())
	wantDeath(t, d, model.CauseUnhealed, "high", model.OwnerNobody, "")
	if d.Note != "no rescue window" {
		t.Fatalf("note %q", d.Note)
	}
}

// T1: the burst. Two hits of 4507 and 4508 in 0.25 s on 7229 max health,
// most of the second one overkill: the raw amount reaches max health, so
// the death is unavoidable (one-shot), with no owner, for every role.
func TestOneShotReadsTheRawAmount(t *testing.T) {
	f := chronological(fight(sample(500, 7229, 7229), hit(4000, boss, victim, 81, 1229), sample(4100, 6000, 7229),
		hit(9750, boss, victim, 83, 4507),
		modeltest.At(9999).Src(boss).Dst(victim).Spell(83, "Synthetic boulder").Damage(4508, 3015).Build(),
		died(10000, victim)))
	wantDeath(t, forVictim(t, f, config()), model.CauseUnavoidable, "medium" /* the unhealed run matches too */, model.OwnerNobody, "")
}
