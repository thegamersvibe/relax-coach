package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Scoring 1.10.5 section 4: healer Utility is opportunity based, each measure
// capped at a fair share, and it can only add to the fight score. Synthetic
// fixtures copy the 16 Dec shapes (a disease bleed cured in stacks, a Mana
// Tide with low-mana healers, a battle rez).

const rotAura = 900001 // a synthetic disease debuff

func utilityFight(classes ...string) model.Fight {
	roles := make([]string, len(classes))
	for i := range classes {
		roles[i] = "healer"
	}
	f := fixture(append(roles, "dps")...)
	f.Classes = map[string]string{f.Players[len(classes)].ID: "WARRIOR"}
	for i, class := range classes {
		f.Classes[f.Players[i].ID] = class
	}
	return f
}

func debuffOn(at int64, src, dst model.Actor, aura int64) model.Event {
	return mt.At(at).Src(src).Dst(dst).Spell(aura, "Rot").Aura(model.AuraApplied, "DEBUFF").Build()
}

func curedBy(at int64, healer, dst model.Actor, spell, aura int64) model.Event {
	e := mt.At(at).Src(healer).Dst(dst).Spell(spell, "Cure").Build()
	e.Kind, e.ExtraSpellID, e.AuraType = model.Dispel, model.Some(aura), "DEBUFF"
	return e
}

func utilityPart(t *testing.T, ns []model.NightScore, p model.Actor) model.Part {
	t.Helper()
	return part(t, playerScore(t, ns, p), "utility")
}

// U1: six applications shared by two priests (3 opportunities each); the
// healer who cures four of them (one application cured in three doses counts
// once) earns the full dispel measure.
func TestUtilityDispelsFairShare(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, _, dps := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura))
		if i < 3 {
			f.Events = append(f.Events, curedBy(at+500, a, dps, 528, rotAura))
		}
	}
	// The last application is cured in three doses: one removal.
	f.Events = append(f.Events, curedBy(122500, a, dps, 528, rotAura), curedBy(122600, a, dps, 528, rotAura), curedBy(122700, a, dps, 528, rotAura))
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	u := utilityPart(t, ns, a)
	if !u.Tenths.Present || u.Evidence.Counts["dispels_done"] != 4 || u.Evidence.Counts["points_tenths.dispels"] != 1000 {
		t.Fatalf("dispel measure %+v", u)
	}
	if u.Evidence.Counts["dispel_opportunity_hundredths"] != 300 {
		t.Fatalf("opportunity %v, want 300 hundredths", u.Evidence.Counts)
	}
}

// U1, as the log writes it: the disease is logged as the player's own aura
// (source = target), and SPELL_AURA_REMOVED comes before SPELL_DISPEL at the
// same millisecond.
func TestUtilityDispelsLogOrder(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, dps := f.Players[0], f.Players[2]
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		gone := mt.At(at+500).Src(dps).Dst(dps).Spell(rotAura, "Rot").Aura(model.AuraRemoved, "DEBUFF").Build()
		f.Events = append(f.Events, debuffOn(at, dps, dps, rotAura), gone, curedBy(at+500, a, dps, 528, rotAura))
	}
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a)
	if c := u.Evidence.Counts; c["dispels_done"] != 6 || c["dispel_opportunity_hundredths"] != 300 || c["points_tenths.dispels"] != 1000 {
		t.Fatalf("log order: %+v", u)
	}
}

// U2: the priest who cured nothing has a dispel measure of 0; Utility would
// lower his fight, so it is not counted and the evidence says so.
func TestUtilityCanOnlyAdd(t *testing.T) {
	f := utilityFight("PRIEST", "PRIEST")
	a, b, dps := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		at := 112000 + i*2000
		f.Events = append(f.Events, debuffOn(at, boss, dps, rotAura), curedBy(at+500, a, dps, 528, rotAura))
	}
	ns := score.Score([]model.Fight{f}, nil, nil, config(t))
	u := utilityPart(t, ns, b)
	if u.Tenths.Present || !u.NotBuilt || u.Evidence.Counts["utility_not_counted.lowered"] != 1 {
		t.Fatalf("a lowering Utility must be dropped: %+v", u)
	}
	// Without the debuffs the fight is the same.
	plain := utilityFight("PRIEST", "PRIEST")
	want := playerScore(t, score.Score([]model.Fight{plain}, nil, nil, config(t)), b).Fights[0].Tenths
	if got := playerScore(t, ns, b).Fights[0].Tenths; got != want {
		t.Fatalf("fight %v, want %v without Utility", got, want)
	}
}

// U6: an aura no removal shows the type of is never an opportunity; with no
// opportunity Utility is null and the fight equals 1.10.4.
func TestUtilityNoOpportunityIsNull(t *testing.T) {
	f := utilityFight("PRIEST", "PALADIN")
	a, dps := f.Players[0], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	for i := int64(0); i < 6; i++ {
		f.Events = append(f.Events, debuffOn(112000+i*2000, boss, dps, rotAura))
	}
	// Cleanse removes magic, disease or poison: the type stays unknown.
	f.Events = append(f.Events, curedBy(125000, f.Players[1], dps, 4987, rotAura))
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a)
	if u.Tenths.Present || !u.NotBuilt || u.Evidence.Counts["utility_not_counted.lowered"] != 0 {
		t.Fatalf("no opportunity: %+v", u)
	}
}

// U4: Mana Tide. Another healer at 30% mana while the tide was ready is an
// opportunity; no cast scores 0 (dropped: can only add). A cast answers it,
// and only mana returned to others is evidence.
func TestUtilityManaTide(t *testing.T) {
	f := utilityFight("SHAMAN", "PRIEST")
	a, b := f.Players[0], f.Players[1]
	f.Events = append(f.Events, mt.At(120000).Src(b).Power(300, 1000, 0).Build())
	f.Events[len(f.Events)-1].InfoUnit = b.ID
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a)
	if u.Evidence.Counts["mana_opportunities"] != 1 || u.Evidence.Counts["utility_not_counted.lowered"] != 1 {
		t.Fatalf("missed tide: %+v", u)
	}
	totem := mt.Creature("Tide Totem", 10467)
	f.Owners = map[string]string{totem.ID: a.ID}
	f.Events = append(f.Events,
		mt.At(121000).Src(a).Spell(1325256, "Mana Tide Totem").Build(),
		mt.At(124000).Src(totem).Dst(b).Spell(1325257, "Mana Tide").Build(),
		mt.At(124000).Src(totem).Dst(a).Spell(1325257, "Mana Tide").Build(),
	)
	n := len(f.Events)
	f.Events[n-3].Kind = model.CastSuccess
	for _, i := range []int{n - 2, n - 1} {
		f.Events[i].Kind, f.Events[i].Amount = model.Energize, model.Some(500)
	}
	u = utilityPart(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a)
	c := u.Evidence.Counts
	if !u.Tenths.Present || c["mana_uses"] != 1 || c["points_tenths.mana"] != 1000 || c["mana_returned_others"] != 500 {
		t.Fatalf("answered tide: %+v", u)
	}
}

// U5: a druid's accepted Rebirth on a player who died while it was ready.
func TestUtilityBattleRez(t *testing.T) {
	f := utilityFight("DRUID", "PRIEST")
	a, dps := f.Players[0], f.Players[2]
	rez := mt.At(125000).Src(a).Dst(dps).Spell(20748, "Rebirth").Build()
	rez.Kind = model.Resurrect
	f.Events = append(f.Events, mt.At(120000).Dst(dps).Died(0).Build(), rez, sample(130000, dps, 3000, 7000))
	u := utilityPart(t, score.Score([]model.Fight{f}, nil, nil, config(t)), a)
	c := u.Evidence.Counts
	if !u.Tenths.Present || c["battle_rez_opportunities"] != 1 || c["battle_rez_accepted"] != 1 || c["points_tenths.battle_rez"] != 1000 {
		t.Fatalf("battle rez: %+v", u)
	}
}
