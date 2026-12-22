package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// buiden's #197 round-2 follow-ups (#202, #203, #204): the wipe call, the
// pulled-aggro rule and the carrier read the shared corpse state
// (cfg.Revivals / cfg.Corpses / cfg.CorpseHits), not raw RESURRECT lines or
// hits on a corpse. Shipped rules, death.Review + score.Score, P1-P6 (P3
// tank, P4 healer).

// csContradicted is a RESURRECT on p at `at` that his next sample (at+100,
// 0 HP) contradicts and nothing later accepts.
func csContradicted(at int64, p model.Actor) []model.Event {
	return []model.Event{fbRez(at, p), fbHPAt(at+100, p, 0)}
}

// csAccepted is a RESURRECT on p at `at` that his next sample accepts.
func csAccepted(at int64, p model.Actor) []model.Event {
	return []model.Event{fbRez(at, p), fbHPAt(at+100, p, 5000)}
}

// fbDeaths returns every death death.Review finds in f.
func fbDeaths(t *testing.T, f model.Fight) []model.Death {
	t.Helper()
	ds, _, _, err := death.Review(f, f.EndMs+60000, noRescueConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func csJoin(parts ...[]model.Event) []model.Event {
	var out []model.Event
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

// #202: P5 dies at 500 and a contradicted RESURRECT names him at 1500; P2
// and P6 die at 2000 and 3000. Three of six are dead at 3000 (0.4 share), so
// the wipe is called at 103000 and P1's Boiling Water death at 4010 comes
// after it: not charged. Reading the raw RESURRECT line moved the call to
// 104010 and charged that death.
func TestCorpseStateWipeCallIgnoresContradictedRez(t *testing.T) {
	tail := []model.Event{fbDied(2000, fbP(2)), fbDied(3000, fbP(6)), fbHit(4000, fbP(1), fbP(1), fbWater, 3093), fbDied(4010, fbP(1))}
	f := fbFight(fbGharalis, csJoin([]model.Event{fbDied(500, fbP(5))}, csContradicted(1500, fbP(5)), tail)...)
	f.Success = model.Some(0)
	if got := cfg.WipeCall(f, config(t).Scoring.Death); got != model.Some(fbStart+3000) {
		t.Errorf("wipe call=%v, want %d", got, fbStart+3000)
	}
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "owned_deaths", 0)
	fbWant(t, p, "avoidable_damage", 0)
}

// #202 control: an accepted resurrection (positive sample) still clears the
// dead status, so only P2, P6 and P1 make the call at 104010 and the Boiling
// Water death before it stays P1's own.
func TestCorpseStateWipeCallAcceptedRezControl(t *testing.T) {
	tail := []model.Event{fbDied(2000, fbP(2)), fbDied(3000, fbP(6)), fbHit(4000, fbP(1), fbP(1), fbWater, 3093), fbDied(4010, fbP(1))}
	f := fbFight(fbGharalis, csJoin([]model.Event{fbDied(500, fbP(5))}, csAccepted(1500, fbP(5)), tail)...)
	f.Success = model.Some(0)
	if got := cfg.WipeCall(f, config(t).Scoring.Death); got != model.Some(fbStart+4010) {
		t.Errorf("wipe call=%v, want %d", got, fbStart+4010)
	}
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "owned_deaths", 1)
	fbWant(t, p, "avoidable_damage", 3093)
}

// #203: P1 opens on the boss at 50 (before the tank at 100), dies at 2000,
// and the boss swings at his corpse at 9800, inside the 10000 ms opener.
// The resurrection at 10000 is accepted; the boss kills him with swings at
// 12000 and 12500. The corpse swing starts no killing run, so the run starts
// at 12000 (11950 ms after his opener): no pulled aggro, owned_deaths 0, as
// in the same fight without the corpse swing.
func TestCorpseStatePulledAggroIgnoresCorpseSwing(t *testing.T) {
	boss := fbBoss(fbBandalar)
	swing := func(at int64) model.Event {
		e := fbHit(at, boss, fbP(1), 0, 900)
		e.Stream = model.SwingLanded
		return e
	}
	head := []model.Event{fbHit(50, fbP(1), boss, fbOther, 100), fbHit(100, fbP(3), boss, fbOther, 100), fbHit(1990, boss, fbP(1), fbOther, 9000), fbDied(2000, fbP(1))}
	tail := csJoin(csAccepted(10000, fbP(1)), []model.Event{swing(12000), swing(12500), fbDied(12510, fbP(1))})
	control := fbFight(fbBandalar, csJoin(head, tail)...)
	fbWant(t, fbCounts(t, control, 1, true), "owned_deaths", 0)
	f := fbFight(fbBandalar, csJoin(head, []model.Event{swing(9800)}, tail)...)
	fbWant(t, fbCounts(t, f, 1, true), "owned_deaths", 0)
	for _, d := range fbDeaths(t, f) {
		if d.Cause == model.CausePulledAggro {
			t.Errorf("death at %d: pulled aggro from a corpse swing", d.TimeMs)
		}
	}
}

// #203 control: the same swing at 9800 on a living P1 (no earlier death)
// still starts the killing run inside the opener: pulled aggro, his death.
func TestCorpseStatePulledAggroLiveSwingControl(t *testing.T) {
	boss := fbBoss(fbBandalar)
	swing := func(at int64) model.Event {
		e := fbHit(at, boss, fbP(1), 0, 900)
		e.Stream = model.SwingLanded
		return e
	}
	f := fbFight(fbBandalar, fbHit(50, fbP(1), boss, fbOther, 100), fbHit(100, fbP(3), boss, fbOther, 100), swing(9800), swing(12000), swing(12500), fbDied(12510, fbP(1)))
	fbWant(t, fbCounts(t, f, 1, true), "owned_deaths", 1)
}

// #204: P1 dies at 1000; a RESURRECT at 1500 is contradicted (0 HP) and never
// accepted. A Miasma aura applied to his corpse at 2000 makes him no carrier:
// the pulse on P2 at 6000 (and P2's death) is charged to nobody.
func TestCorpseStateCarrierAuraOnCorpse(t *testing.T) {
	tail := []model.Event{fbAura(2000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2))}
	f := fbFight(fbGharalis, csJoin([]model.Event{fbDied(1000, fbP(1))}, csContradicted(1500, fbP(1)), tail)...)
	p1 := fbCounts(t, f, 1, true)
	fbWant(t, p1, "carrier_splash_hits", 0)
	fbWant(t, p1, "owned_deaths", 0)
}

// #204 control: with the resurrection accepted the aura makes him a carrier
// again: the pulse after the grace is charged, and so is P2's death.
func TestCorpseStateCarrierAuraAcceptedRezControl(t *testing.T) {
	tail := []model.Event{fbAura(2000, model.AuraApplied, fbP(1), fbMiasmaAura), fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2))}
	f := fbFight(fbGharalis, csJoin([]model.Event{fbDied(1000, fbP(1))}, csAccepted(1500, fbP(1)), tail)...)
	p1 := fbCounts(t, f, 1, true)
	fbWant(t, p1, "carrier_splash_hits", 1)
	fbWant(t, p1, "owned_deaths", 1)
}

// r2 F2: P1 dies at 1000; a RESURRECT at 1500 has no sample until after P2's
// death, and that sample (7000, 0 HP) contradicts it: P1 stays a corpse. The
// Miasma aura on him at 2000 makes no carrier in the score (whole fight), and
// the death review agrees: P2's death at 6010 is not P1's. Control: the
// resurrection accepted by a later positive sample charges both.
func TestCorpseStateCarrierDeathAgreesWithScore(t *testing.T) {
	for _, tc := range []struct {
		name string
		hp   int64
		want int64
	}{{"contradicted_after_the_death", 0, 0}, {"accepted_control", 5000, 1}} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbGharalis, fbDied(1000, fbP(1)), fbRez(1500, fbP(1)), fbAura(2000, model.AuraApplied, fbP(1), fbMiasmaAura),
				fbHit(6000, fbP(1), fbP(2), fbMiasma, 361), fbDied(6010, fbP(2)), fbHPAt(7000, fbP(1), tc.hp))
			p1 := fbCounts(t, f, 1, true)
			fbWant(t, p1, "carrier_splash_hits", tc.want)
			fbWant(t, p1, "owned_deaths", tc.want)
		})
	}
}
