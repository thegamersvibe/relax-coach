package score_test

import (
	"sort"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

func i64(v int64) *int64 { return &v }

// withRule enters the fixture's encounter 7 with the given mechanics.
func withRule(c cfg.Config, mechanics ...cfg.Mechanic) cfg.Config {
	c.Encounters.Encounters = append(c.Encounters.Encounters, cfg.EncounterRule{ID: 7, Name: "Training", Source: "synthetic", Mechanics: mechanics})
	return c
}

func perSpell(id int64, roles ...string) cfg.Mechanic {
	return cfg.Mechanic{ID: "synthetic-hit", Spell: cfg.Spell{Name: "Synthetic hit", ID: id}, Avoidable: true, Roles: roles}
}

func carrierMechanic(grace, linger int64, capAt *int64) cfg.Mechanic {
	return cfg.Mechanic{ID: "synthetic-carrier", Spell: cfg.Spell{Name: "Synthetic splash", ID: 502}, Charge: cfg.ChargeCarrier, CarrierAura: 501, CarrierSpellIDs: []int64{502}, GraceMs: &grace, LingerMs: &linger, MaxChargePerApplication: capAt}
}

func maxHealth(p model.Actor, ms, hp int64) model.Event {
	e := mt.At(ms).Src(p).Dst(p).Heal(1, 0).Build()
	e.InfoUnit, e.HPMax = p.ID, model.Some(hp)
	return e
}

func avoidableCounts(t *testing.T, f model.Fight, c cfg.Config, p model.Actor) model.Part {
	t.Helper()
	// The tests append lines after the fixture's activity at 110000; a log is
	// in time order (a backward step leaves the avoidable measure unmeasured).
	f.Events = append([]model.Event(nil), f.Events...)
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	return part(t, playerScore(t, score.Score([]model.Fight{f}, nil, nil, c), p), "mechanics")
}

// E1a: effective avoidable damage over the highest max health seen, at
// avoidable_per_maxhp points per health bar. Environmental hits, overkill,
// other spells and other victims are not charged.
func TestAvoidableFractionOfMaxHealth(t *testing.T) {
	f := fixture("dps", "dps")
	a, b := f.Players[0], f.Players[1]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 80000), maxHealth(a, 102000, 100000), maxHealth(b, 101000, 50000),
		mt.At(103000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(20000, 0).Build(),
		mt.At(104000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(15000, 5000).Build(), // 10000 effective
		mt.At(105000).Dst(a).Spell(900, "Synthetic hit").Damage(50000, 0).Build(),              // no source: environmental
		mt.At(106000).Src(boss).Dst(a).Spell(901, "Other").Damage(50000, 0).Build(),
		mt.At(107000).Src(boss).Dst(b).Spell(900, "Synthetic hit").Damage(100000, 75000).Build(), // b: 25000 of 50000
		maxHealth(a, 107500, 60000), // a lower later reading: the fight maximum is kept
	)
	c := withRule(config(t), perSpell(900))
	p := avoidableCounts(t, f, c, a)
	// avoidable 100 - 50*0.3 = 85; deaths 100; boss swings 100 (none):
	// (100*50 + 85*30 + 100*20) / 100 = 95.5
	if p.Evidence.Counts["avoidable_damage"] != 30000 || p.Evidence.Counts["avoidable_max_health"] != 100000 || p.Evidence.Counts["points_tenths.avoidable"] != 850 || p.Coverage != 100 || p.Tenths != model.Some(955) {
		t.Fatalf("a %+v", p)
	}
	if q := avoidableCounts(t, f, c, b); q.Evidence.Counts["points_tenths.avoidable"] != 750 {
		t.Fatalf("b %+v", q)
	}
	// More than two health bars floors at 0.
	f.Events = append(f.Events, mt.At(108000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(180000, 0).Build())
	if p := avoidableCounts(t, f, c, a); p.Evidence.Counts["points_tenths.avoidable"] != 0 || p.Evidence.Counts["measured.avoidable"] != 1 {
		t.Fatalf("floor %+v", p)
	}
}

// E1a/E6: no enabled mechanic for the role, no spell id, no max health or no
// penalty leaves avoidable unmeasured, never 100.
func TestAvoidableUnmeasured(t *testing.T) {
	f := fixture("dps")
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 100000), mt.At(103000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(20000, 0).Build())
	noPenalty := withRule(config(t), perSpell(900))
	delete(noPenalty.Scoring.CountPenalties, "avoidable_per_maxhp")
	noHP := f
	noHP.Events = append([]model.Event(nil), f.Events...)
	noHP.Events[len(noHP.Events)-2].HPMax = model.Opt{}
	for name, tc := range map[string]struct {
		f model.Fight
		c cfg.Config
	}{
		"no_rule":       {f, config(t)},
		"no_mechanic":   {f, withRule(config(t))},
		"other_role":    {f, withRule(config(t), perSpell(900, "healer"))},
		"name_only":     {f, withRule(config(t), perSpell(0))},
		"not_avoidable": {f, withRule(config(t), cfg.Mechanic{ID: "x", Spell: cfg.Spell{Name: "x", ID: 900}})},
		"no_max_health": {noHP, withRule(config(t), perSpell(900))},
		"no_penalty":    {f, noPenalty},
	} {
		t.Run(name, func(t *testing.T) {
			p := avoidableCounts(t, tc.f, tc.c, a)
			if _, ok := p.Evidence.Counts["points_tenths.avoidable"]; ok || p.Evidence.Counts["measured.avoidable"] != 0 || p.Coverage != 70 {
				t.Fatalf("%+v", p)
			}
		})
	}
	if p := avoidableCounts(t, f, withRule(config(t), perSpell(900, "dps")), a); p.Evidence.Counts["points_tenths.avoidable"] != 900 {
		t.Fatalf("role match %+v", p)
	}
}

// E1b: a splash hit on a non-holder is charged to the aura holder (the hit's
// source when it holds the aura); the holder's own hit is free; hits within
// the grace are free and an application's charges stop at its cap; the
// holder still counts LingerMs after the aura's removal.
func TestCarrierSplashCharged(t *testing.T) {
	f := fixture("dps", "dps", "healer", "tank")
	a, b, h, tank := f.Players[0], f.Players[1], f.Players[2], f.Players[3]
	boss := model.Actor{ID: f.BossUnits[0]}
	splash := func(ms int64, src, dst model.Actor) model.Event {
		return mt.At(ms).Src(src).Dst(dst).Spell(502, "Synthetic splash").Damage(5000, 0).Build()
	}
	f.Events = append(f.Events,
		mt.At(101000).Src(boss).Dst(a).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		splash(101500, a, b),    // within 1 s grace: free
		splash(102000, a, a),    // own hit: free
		splash(102100, a, b),    // charged 1
		splash(102200, a, h),    // charged 2
		splash(102300, a, tank), // cap 2: not charged
		mt.At(103000).Src(boss).Dst(a).Spell(501, "Mark").Aura(model.AuraRemoved, "DEBUFF").Build(),
		mt.At(110000).Src(boss).Dst(b).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(112000).Src(boss).Dst(b).Spell(501, "Mark").Aura(model.AuraRemoved, "DEBUFF").Build(),
		splash(112050, b, a),    // within 100 ms linger: charged to b
		splash(112200, b, a),    // after linger: nobody
		splash(112300, boss, a), // boss source: nobody (no fallback)
	)
	c := withRule(config(t), carrierMechanic(1000, 100, i64(2)))
	want := map[model.Actor]int64{a: 2, b: 1, h: 0, tank: 0}
	for p, hits := range want {
		got := avoidableCounts(t, f, c, p)
		if got.Evidence.Counts["carrier_splash_hits"] != hits || got.Evidence.Counts["points_tenths.avoidable"] != 1000-100*hits || got.Evidence.Counts["measured.avoidable"] != 1 {
			t.Errorf("%s: %+v", p.Name, got)
		}
	}
	// No cap: a pays for the tank hit too. No penalty: unmeasured.
	if got := avoidableCounts(t, f, withRule(config(t), carrierMechanic(1000, 100, nil)), a); got.Evidence.Counts["carrier_splash_hits"] != 3 {
		t.Errorf("uncapped %+v", got)
	}
	nc := withRule(config(t), carrierMechanic(1000, 100, nil))
	delete(nc.Scoring.CountPenalties, "carrier_splash_hit")
	if got := avoidableCounts(t, f, nc, a); got.Evidence.Counts["measured.avoidable"] != 0 {
		t.Errorf("no penalty %+v", got)
	}
}

// E1b: with two holders and a source holding neither aura, nobody is charged;
// a pet's hit is charged to its holding owner.
func TestCarrierAmbiguousAndPet(t *testing.T) {
	f := fixture("dps", "dps", "healer")
	a, b, h := f.Players[0], f.Players[1], f.Players[2]
	boss := model.Actor{ID: f.BossUnits[0]}
	pet := mt.Pet("Wolf", a)
	f.Owners = map[string]string{pet.ID: a.ID}
	f.Events = append(f.Events,
		mt.At(101000).Src(boss).Dst(a).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(101000).Src(boss).Dst(b).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(102000).Src(boss).Dst(h).Spell(502, "Synthetic splash").Damage(5000, 0).Build(),
		mt.At(102100).Src(pet).Dst(h).Spell(502, "Synthetic splash").Damage(5000, 0).Build(),
	)
	c := withRule(config(t), carrierMechanic(0, 0, nil))
	if got := avoidableCounts(t, f, c, a); got.Evidence.Counts["carrier_splash_hits"] != 1 {
		t.Errorf("a %+v", got)
	}
	if got := avoidableCounts(t, f, c, b); got.Evidence.Counts["carrier_splash_hits"] != 0 {
		t.Errorf("b %+v", got)
	}
}

// E1a+E1b: both terms apply to one avoidable value.
func TestAvoidableAndCarrierCombine(t *testing.T) {
	f := fixture("dps", "dps")
	a, b := f.Players[0], f.Players[1]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 100000),
		mt.At(103000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(20000, 0).Build(),
		mt.At(104000).Src(boss).Dst(a).Spell(501, "Mark").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(105000).Src(a).Dst(b).Spell(502, "Synthetic splash").Damage(5000, 0).Build(),
	)
	got := avoidableCounts(t, f, withRule(config(t), perSpell(900), carrierMechanic(0, 0, nil)), a)
	if got.Evidence.Counts["points_tenths.avoidable"] != 800 {
		t.Fatalf("%+v", got)
	}
}

// E1c: boss melee on a non-tank while a tank lives is one episode per run of
// swings closer than death.pulled_aggro_ms; swings within the threat-reset
// window after a reset spell, or with every tank dead, are not episodes.
func TestAggroEpisodes(t *testing.T) {
	f := fixture("dps", "tank")
	a, tank := f.Players[0], f.Players[1]
	boss := model.Actor{ID: f.BossUnits[0]}
	swing := func(ms int64) model.Event { return mt.At(ms).Src(boss).Dst(a).Damage(1000, 0).Landed().Build() }
	f.Events = append(f.Events,
		swing(101000), swing(105000), swing(110999), // one episode (gaps < 10 s)
		swing(121000), // second episode
		mt.At(130000).Src(boss).Dst(tank).Spell(777, "Reset").Damage(1, 0).Build(), // threat reset
		swing(133000), // within 3 s: skipped
		swing(132500), // skipped
		mt.At(140000).Dst(tank).Died(0).Build(),
		swing(150000), // tank dead: not an episode
	)
	c := config(t)
	c.Scoring.Death.PulledAggroMs = 10000
	c.Encounters.Encounters = append(c.Encounters.Encounters, cfg.EncounterRule{ID: 7, Name: "Training", Source: "synthetic", ThreatResetSpellIDs: []int64{777}, ThreatResetMs: i64(3000)})
	got := avoidableCounts(t, f, c, a)
	if got.Evidence.Counts["aggro_episodes"] != 2 || got.Evidence.Counts["points_tenths.boss_swings"] != 700 || got.Evidence.Counts["boss_swings_taken"] != 7 {
		t.Fatalf("%+v", got)
	}
	// Without the reset the 133 s swings are a third episode.
	c.Encounters.Encounters = c.Encounters.Encounters[:len(c.Encounters.Encounters)-1]
	if got := avoidableCounts(t, f, c, a); got.Evidence.Counts["aggro_episodes"] != 3 {
		t.Fatalf("no reset %+v", got)
	}
	// A resurrected tank makes swings episodes again. The lone tank's death
	// calls the wipe under the shipped rules (nothing is charged after it), so
	// the call is switched off here to reach the resurrection.
	c.Scoring.Death.WipeAllTanksDead, c.Scoring.Death.WipeDeadShare = false, 0.9
	f.Events = append(f.Events, model.Event{TimeMs: 145000, Kind: model.Resurrect, Src: a, Dst: tank})
	if got := avoidableCounts(t, f, c, a); got.Evidence.Counts["aggro_episodes"] != 4 {
		t.Fatalf("resurrected %+v", got)
	}
	// A healer is not a tank: with no tank alive, nothing is aggro.
	healOnly := fixture("dps", "healer")
	healOnly.Events = append(healOnly.Events, swing(101000))
	if got := avoidableCounts(t, healOnly, config(t), healOnly.Players[0]); got.Evidence.Counts["aggro_episodes"] != 0 {
		t.Fatalf("healer is not a tank %+v", got)
	}
	// No tank in the fight: nothing is aggro.
	solo := fixture("dps")
	solo.Events = append(solo.Events, swing(101000))
	if got := avoidableCounts(t, solo, config(t), solo.Players[0]); got.Evidence.Counts["aggro_episodes"] != 0 {
		t.Fatalf("no tank %+v", got)
	}
}

// E7: only admitted hits count as avoidable damage: reaction_ms frees the
// first hit of each stay, exempt_aura frees the dip that washes an aura off.
func TestAvoidableHitAdmission(t *testing.T) {
	f := fixture("dps")
	a := f.Players[0]
	boss := model.Actor{ID: f.BossUnits[0]}
	f.Events = append(f.Events, maxHealth(a, 101000, 100000),
		mt.At(103000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(20000, 0).Build(), // first of a stay
		mt.At(104000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(10000, 0).Build(), // stayed: counts
		mt.At(108000).Src(boss).Dst(a).Spell(900, "Synthetic hit").Damage(30000, 0).Build(), // new stay
	)
	m := perSpell(900)
	m.ReactionMs = i64(2000)
	if p := avoidableCounts(t, f, withRule(config(t), m), a); p.Evidence.Counts["avoidable_damage"] != 10000 || p.Evidence.Counts["points_tenths.avoidable"] != 950 {
		t.Fatalf("reaction %+v", p)
	}
	f.Events = append(f.Events,
		mt.At(102000).Src(boss).Dst(a).Spell(701, "Washable").Aura(model.AuraApplied, "DEBUFF").Build(),
		mt.At(107000).Src(boss).Dst(a).Spell(701, "Washable").Aura(model.AuraRemoved, "DEBUFF").Build(),
	)
	sort.SliceStable(f.Events, func(i, j int) bool { return f.Events[i].TimeMs < f.Events[j].TimeMs })
	m = perSpell(900)
	m.ExemptAura, m.ExemptAfterMs = 701, i64(1000)
	// 103000 and 104000 are held, 108000 is 1000 ms after the removal: all free.
	if p := avoidableCounts(t, f, withRule(config(t), m), a); p.Evidence.Counts["avoidable_damage"] != 0 || p.Evidence.Counts["points_tenths.avoidable"] != 1000 {
		t.Fatalf("exempt %+v", p)
	}
	m.ExemptAfterMs = i64(999)
	if p := avoidableCounts(t, f, withRule(config(t), m), a); p.Evidence.Counts["avoidable_damage"] != 30000 {
		t.Fatalf("exempt window %+v", p)
	}
}
