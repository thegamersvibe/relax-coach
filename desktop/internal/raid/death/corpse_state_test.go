package death_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// #203 and the corpse-state audit at the death rules: the pulled-aggro
// killing run, the raid-wide check, the one-shot window and the unhealed
// owners read the shared corpse state (c.view.corpse = cfg.CorpseHits,
// c.view.revive = cfg.Revivals), never the raw RESURRECT line or a hit on a
// corpse.

func rezOf(at int64, who model.Actor) model.Event {
	e := modeltest.At(at).Src(tank).Dst(who).Spell(20748, "Synthetic resurrection").Build()
	e.Kind = model.Resurrect
	return e
}
func sampleOf(at int64, who model.Actor, hp int64) model.Event {
	return model.Event{TimeMs: at, InfoUnit: who.ID, HP: model.Some(hp), HPMax: model.Some(10000)}
}

// #203: the victim opens on the boss at 50 (the tank at 100), dies at 2000,
// and the boss swings at his corpse at 9800, inside the 10000 ms opener. His
// resurrection at 10000 is accepted; swings at 12000 and 12500 kill him. The
// corpse swing starts no killing run: no pulled aggro. Control: the same
// swing on a living victim starts it (pulled aggro). Since 1.12.0 the revival
// clears the opener of the first life, so two more cases need the check: the
// revived victim's own pull starts at the live swing, and a tank who was idle
// at the corpse swing but hit the boss before the live one lost nothing.
func TestPulledAggroCorpseSwingStartsNoRun(t *testing.T) {
	opener := []model.Event{hit(50, victim, boss, cmOther, 100), hit(100, tank, boss, cmOther, 100)}
	kill := []model.Event{swing(12000, boss, victim, 900), swing(12500, boss, victim, 900), died(12510, victim)}
	corpse := append(append(append([]model.Event{}, opener...), hit(1990, boss, victim, cmOther, 9000), died(2000, victim), swing(9800, boss, victim, 900), rezAt(10000), sample(10100, 5000, 10000)), kill...)
	if d := lastDeath(t, fight(corpse...), 12510); d.Cause == model.CausePulledAggro {
		t.Fatalf("cause=%q owners=%v: pulled aggro from a corpse swing", d.Cause, d.Owners)
	}
	live := append(append(append([]model.Event{}, opener...), swing(9800, boss, victim, 900)), kill...)
	if d := lastDeath(t, fight(live...), 12510); d.Cause != model.CausePulledAggro {
		t.Fatalf("live control: cause=%q, want %q", d.Cause, model.CausePulledAggro)
	}
	dead := func(es ...model.Event) model.Fight {
		return fight(sorted(append(append([]model.Event{died(2000, victim), swing(9800, boss, victim, 900), rezAt(10000), sample(10100, 5000, 10000)}, es...), kill...)...)...)
	}
	pull := dead(hit(10500, victim, boss, cmOther, 100), hit(10600, tank, boss, cmOther, 100))
	wantDeath(t, lastDeath(t, pull, 12510), model.CausePulledAggro, "high", model.OwnerPlayer, "", victim.Name)
	idle := func(back int64) model.Fight {
		return dead(hit(1000, tank, boss, cmOther, 100), swing(9000, boss, tank, 1), hit(back, tank, boss, cmOther, 100))
	}
	if d := lastDeath(t, idle(11000), 12510); d.Cause != model.CauseUnresolved || len(d.Owners) != 0 {
		t.Fatalf("tank hit 1 s before the live turn: cause=%q owners=%v, want nobody", d.Cause, d.Owners)
	}
	wantDeath(t, lastDeath(t, idle(7000), 12510), model.CauseLostBoss, "high", model.OwnerPlayer, "", tank.Name)
}

// Raid-wide, the living (fightView.alive): `other` died at 500 and a
// RESURRECT at 1000 is contradicted (0 HP at 1100): he is not alive when a
// boss spell hits the victim, the tank and a healer at 5000, so 3 of the 4
// living players are hit (0.75 >= 0.7): raid-wide, unavoidable. Control:
// accepted, 3 of 5 (0.6 < 0.7): not raid-wide.
func TestRaidwideAliveReadsTheEffectiveRevival(t *testing.T) {
	c := corpseMaskConfig()
	c.Scoring.Death.RaidwideShare = .7
	for _, tc := range []struct {
		name   string
		hp     int64
		raidwd bool
	}{
		{"contradicted", 0, true},
		{"accepted_control", 5000, false},
	} {
		f := fight(died(500, other), rezOf(1000, other), sampleOf(1100, other, tc.hp),
			hit(5000, boss, victim, cmOther, 6000), hit(5000, boss, tank, cmOther, 6000), hit(5000, boss, healer, cmOther, 6000), died(5010, victim))
		if d := forVictim(t, f, c); (d.Cause == model.CauseUnavoidable) != tc.raidwd {
			t.Errorf("%s: cause=%q, raid-wide want %v", tc.name, d.Cause, tc.raidwd)
		}
	}
}

// Raid-wide, the hit players: `other` died at 500 (his resurrection at 9000
// is accepted, after the window), so a hit on him at 5000 is on his corpse
// and no raid-wide evidence: 2 living players hit, not raid-wide. Control:
// the third hit on the living healer makes 3 of 4: raid-wide.
func TestRaidwideIgnoresCorpseHits(t *testing.T) {
	for _, tc := range []struct {
		name   string
		third  model.Actor
		raidwd bool
	}{
		{"corpse_hit", other, false},
		{"live_control", healer, true},
	} {
		f := fight(died(500, other), hit(5000, boss, victim, cmOther, 6000), hit(5000, boss, tank, cmOther, 6000), hit(5000, boss, tc.third, cmOther, 6000), died(5010, victim),
			rezOf(9000, other), sampleOf(9100, other, 5000))
		if d := forVictim(t, f, corpseMaskConfig()); (d.Cause == model.CauseUnavoidable) != tc.raidwd {
			t.Errorf("%s: cause=%q, raid-wide want %v", tc.name, d.Cause, tc.raidwd)
		}
	}
}

// One-shot: the victim died at 2000; a 4500 hit on his corpse at 4500 lies in
// the 1500 ms one-shot window of his death at 5810, before his accepted
// resurrection at 5000. Only the live 6000 counts (max health 10000): no
// one-shot. Control: the same hits on a living victim make 10500: one-shot.
func TestOneShotIgnoresCorpseDamage(t *testing.T) {
	tail := []model.Event{hit(4500, boss, victim, cmOther, 4500), hit(5800, boss, victim, cmOther, 6000), died(5810, victim)}
	corpse := append([]model.Event{hit(1990, boss, victim, cmOther, 9000), died(2000, victim), rezAt(5000), sample(5100, 10000, 10000)}, tail...)
	if d := lastDeath(t, fight(sorted(corpse...)...), 5810); d.Cause == model.CauseUnavoidable {
		t.Fatalf("cause=%q: one-shot from a corpse hit", d.Cause)
	}
	live := append([]model.Event{sample(100, 10000, 10000)}, tail...)
	if d := lastDeath(t, fight(live...), 5810); d.Cause != model.CauseUnavoidable {
		t.Fatalf("live control: cause=%q, want %q", d.Cause, model.CauseUnavoidable)
	}
}

// Unhealed owners (context.alive): the healer died at 500 and a RESURRECT at
// 1000 is contradicted (0 HP at 1100): at the victim's death after a long
// unhealed stretch only healer2 is alive, so only healer2 owns it. Control:
// accepted, both healers own it.
func TestUnhealedOwnersReadTheEffectiveRevival(t *testing.T) {
	stretch := []model.Event{hit(3200, boss, victim, cmOther, 2000), sample(3200, 3000, 10000), hit(5000, boss, victim, cmOther, 2000), sample(5000, 1000, 10000),
		hit(7500, boss, victim, cmOther, 1000), died(7510, victim)}
	for _, tc := range []struct {
		name   string
		hp     int64
		owners []string
	}{
		{"contradicted", 0, []string{healer2.Name}},
		{"accepted_control", 5000, []string{healer.Name, healer2.Name}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fight(append([]model.Event{sample(100, 8000, 10000), died(500, healer), rezOf(1000, healer), sampleOf(1100, healer, tc.hp)}, stretch...)...)
			wantDeath(t, lastDeath(t, f, 7510), model.CauseUnhealed, "high", model.OwnerHealers, "", tc.owners...)
		})
	}
}

// Lost-boss evidence (the boss swings listed on an aggro death): a swing on
// the victim's corpse (died at 3000, swung at 4000, his resurrection at 6000
// accepted) is no evidence; the death keeps the two live swings. Control:
// without the earlier death the same 4000 swing is listed.
func TestLostBossEvidenceIgnoresCorpseSwings(t *testing.T) {
	live := []model.Event{hit(7000, tank, boss, 91, 1), hit(7100, victim, boss, 92, 1), modeltest.At(7500).Src(healer).Dst(victim).Heal(1, 0).Build(),
		sample(8000, 800, 1000), swing(9000, boss, victim, 100), sample(9500, 500, 1000), swing(9900, boss, victim, 100), died(10000, victim)}
	for _, tc := range []struct {
		name string
		head []model.Event
		want []int64
	}{
		{"corpse_swing", []model.Event{died(3000, victim), swing(4000, boss, victim, 100), rezAt(6000), sample(6100, 500, 1000)}, []int64{9000, 9900}},
		{"live_control", []model.Event{swing(4000, boss, victim, 100)}, []int64{4000, 9000, 9900}},
	} {
		d := lastDeath(t, fight(append(append([]model.Event{}, tc.head...), live...)...), 10000)
		if d.Cause != model.CauseUnresolved || !slices.Equal(d.Evidence, tc.want) {
			t.Errorf("%s: cause=%q evidence=%v, want unresolved %v", tc.name, d.Cause, d.Evidence, tc.want)
		}
	}
}

// Unhealed, no healer alive (#197 r4 follow-up, Astra 5): both healers died
// before the stretch and the first one's RESURRECT at 1000 is contradicted
// (0 HP at 1100), so no healer was alive through it and the death is not the
// healers'. Control: accepted, the revived healer owns it.
func TestUnhealedNeedsALivingHealerAfterAContradictedRez(t *testing.T) {
	stretch := []model.Event{hit(3200, boss, victim, cmOther, 2000), sample(3200, 3000, 10000), hit(5000, boss, victim, cmOther, 2000), sample(5000, 1000, 10000),
		hit(7500, boss, victim, cmOther, 1000), died(7510, victim)}
	head := func(hp int64) []model.Event {
		return []model.Event{sample(100, 8000, 10000), died(500, healer), died(600, healer2), rezOf(1000, healer), sampleOf(1100, healer, hp)}
	}
	if d := lastDeath(t, fight(append(head(0), stretch...)...), 7510); d.Cause == model.CauseUnhealed || d.OwnerKind == model.OwnerHealers {
		t.Fatalf("contradicted: cause/owner = %s/%s %v, want no healer death", d.Cause, d.OwnerKind, d.Owners)
	}
	wantDeath(t, lastDeath(t, fight(append(head(5000), stretch...)...), 7510), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name)
}

// Unhealed after a revival (#197 r4 follow-up, Astra 4, intended): a heal on
// the corpse (2600, after a corpse hit at 2500) is not a heal of the live run
// that starts at 3200 after the accepted resurrection, so a long unhealed live
// run is still the healers'. Control: the same heal inside the live run
// (4000) clears it.
func TestUnhealedCorpseHealDoesNotClearTheLiveRun(t *testing.T) {
	heal := func(at int64) model.Event { return modeltest.At(at).Src(healer).Dst(victim).Heal(500, 0).Build() }
	live := []model.Event{rezAt(2900), sample(3000, 5000, 10000), hit(3200, boss, victim, cmOther, 2000), sample(3200, 3000, 10000),
		hit(5000, boss, victim, cmOther, 2000), sample(5000, 1000, 10000), hit(7500, boss, victim, cmOther, 1000), died(7510, victim)}
	corpse := []model.Event{died(2000, victim), hit(2500, boss, victim, cmSlash, 900), heal(2600)}
	wantDeath(t, lastDeath(t, fight(append(corpse, live...)...), 7510), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
	inRun := append(append([]model.Event{died(2000, victim)}, live[:4]...), append([]model.Event{heal(4000)}, live[4:]...)...)
	if d := lastDeath(t, fight(inRun...), 7510); d.Cause == model.CauseUnhealed {
		t.Fatalf("live-run heal control: cause %s, want not unhealed", d.Cause)
	}
}

// Lost boss, holder (r2 F1): the tank died at 7000; the boss's last swing
// before its turn to the victim lands on his corpse at 8000; he is revived at
// 8500 (accepted, alive before the turn). A swing on a corpse holds no boss,
// so no tank lost it. The same when he has been up and idle for longer than
// the gap (revived at 4000, scoring 1.12.0): the boss was never his in this
// life. Control: the same swing on the living tank (no death, no rez) is the
// tank's lost boss.
func TestLostBossHolderIgnoresCorpseSwing(t *testing.T) {
	tail := []model.Event{swing(9000, boss, victim, 1), died(10000, victim)}
	for _, at := range []int64{7000, 2500} {
		corpse := reviewFight(append([]model.Event{hit(1000, tank, boss, 91, 1), died(at, tank), swing(at+1000, boss, tank, 1), res(at+1500, tank)}, tail...)...)
		if d := forVictim(t, corpse, config()); d.Cause == death.TankLostBoss || len(d.Owners) != 0 {
			t.Fatalf("dead at %d, corpse swing: cause=%s owners=%v, want no lost boss", at, d.Cause, d.Owners)
		}
	}
	live := reviewFight(append([]model.Event{hit(1000, tank, boss, 91, 1), swing(8000, boss, tank, 1)}, tail...)...)
	wantDeath(t, forVictim(t, live, config()), death.TankLostBoss, "high", model.OwnerPlayer, "", tank.Name)
}

// Unhealed, absorbs (r2 N1): a hit on the corpse that an absorb soaked
// (logged at 2900 before the accepted resurrection at the same millisecond)
// is not protection of the live run that starts at 2900, so the long
// unhealed stretch is still the healers'. Control: the same absorbed hit
// after the resurrection clears it.
func TestUnhealedCorpseAbsorbDoesNotClearTheLiveRun(t *testing.T) {
	absorbed := func(at int64) model.Event {
		e := hit(at, boss, victim, cmOther, 100)
		e.Absorbed = model.Some(500)
		return e
	}
	live := []model.Event{rezAt(2900), sample(2900, 5000, 10000), hit(2900, boss, victim, cmOther, 1000), sample(2900, 4000, 10000),
		hit(5000, boss, victim, cmOther, 2000), sample(5000, 2000, 10000), hit(7500, boss, victim, cmOther, 2000), died(7510, victim)}
	corpse := append([]model.Event{died(2000, victim), absorbed(2900)}, live...)
	wantDeath(t, lastDeath(t, fight(corpse...), 7510), model.CauseUnhealed, "high", model.OwnerHealers, "", healer.Name, healer2.Name)
	inRun := append(append([]model.Event{died(2000, victim)}, live[:4]...), append([]model.Event{absorbed(3000)}, live[4:]...)...)
	if d := lastDeath(t, fight(inRun...), 7510); d.Cause == model.CauseUnhealed {
		t.Fatalf("live absorbed-hit control: cause %s, want not unhealed", d.Cause)
	}
}

// Carrier, death side (r2 F2): the carrier died at 500; a RESURRECT at 700
// has no sample of his until after the victim's death at 10000, and that one
// (11000, 0 HP) contradicts it, so his mark at 1000 sits on a corpse
// (cfg.Corpses over the whole fight, as the score reads it) and the splash at
// 9900 is no carrier's. Control: a positive sample accepts the resurrection
// and the splash is his.
func TestCarrierDeathReadsTheWholeFight(t *testing.T) {
	c := carrierConfig(3000)
	f := func(hp int64) model.Fight {
		return fight(died(500, other), rezOf(700, other), mark(1000, other, model.AuraApplied), sample(8000, 800, 1000), sample(9000, 500, 1000),
			hit(9900, other, victim, 502, 600), died(10000, victim), sampleOf(11000, other, hp))
	}
	wantDeath(t, forChronologicalVictim(t, f(0), c), model.CauseUnresolved, "low", model.OwnerUndecided, "")
	wantDeath(t, forChronologicalVictim(t, f(5000), c), model.CauseAvoidable, "high", model.OwnerPlayer, "", other.Name)
}
