package score_test

import (
	"slices"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The corpse-state audit after #202-#204: every other rule or score reader
// of a raw RESURRECT line or of damage on a dead player reads the shared
// state (cfg.Revivals for who is alive, cfg.CorpseHits for lines on a
// corpse). Shipped rules, death.Review + score.Score, P1-P6 (P3 tank, P4
// healer).

func csSwing(at int64, src, dst model.Actor) model.Event {
	e := fbHit(at, src, dst, 0, 900)
	e.Stream = model.SwingLanded
	return e
}

func csCause(t *testing.T, f model.Fight, p model.Actor, at int64) model.Death {
	t.Helper()
	for _, d := range fbDeaths(t, f) {
		if d.Player.ID == p.ID && d.TimeMs == fbStart+at {
			return d
		}
	}
	t.Fatalf("no death of %s at %d", p.Name, at)
	return model.Death{}
}

// Score aggro (aggroEpisodes): a boss swing on P1's corpse (he died at 2000,
// a RESURRECT at 9000 is accepted) is no aggro episode while the tank is up.
// The swing stays a logged boss swing (boss_swings_taken, a count that is not
// priced). Control: the same swing on a living P1 is one episode.
func TestCorpseStateAggroEpisodeIgnoresCorpseSwing(t *testing.T) {
	boss := fbBoss(fbBandalar)
	f := fbFight(fbBandalar, csJoin([]model.Event{fbHit(1990, boss, fbP(1), fbOther, 9000), fbDied(2000, fbP(1)), csSwing(5000, boss, fbP(1))}, csAccepted(9000, fbP(1)))...)
	p := fbCounts(t, f, 1, true)
	fbWant(t, p, "aggro_episodes", 0)
	fbWant(t, p, "boss_swings_taken", 1)
	t.Run("live_control", func(t *testing.T) {
		p := fbCounts(t, fbFight(fbBandalar, csSwing(5000, boss, fbP(1))), 1, true)
		fbWant(t, p, "aggro_episodes", 1)
		fbWant(t, p, "boss_swings_taken", 1)
	})
}

// Unhealed owners (context.alive): P4 and P5 heal. P4 died at 500 and a
// contradicted RESURRECT names him at 1000: he is still a corpse at P1's
// death after a long unhealed stretch, so only the living P5 owns it and P4
// is not charged. (With every healer dead the wipe call ends the fight
// first, so the healer-alive test itself is reached only through the owner
// list.) Control: with P4's resurrection accepted both healers own it.
func TestCorpseStateUnhealedOwnersAreLivingHealers(t *testing.T) {
	boss := fbBoss(fbBandalar)
	stretch := []model.Event{fbHit(3200, boss, fbP(1), fbOther, 2000), fbHPAt(3200, fbP(1), 3000), fbHit(5000, boss, fbP(1), fbOther, 2000), fbHPAt(5000, fbP(1), 1000),
		fbHit(7500, boss, fbP(1), fbOther, 1000), fbDied(7510, fbP(1))}
	for _, tc := range []struct {
		name   string
		rez    []model.Event
		owners []string
		p4     int64
	}{
		{"contradicted", csContradicted(1000, fbP(4)), []string{"P5"}, 0},
		{"accepted_control", csAccepted(1000, fbP(4)), []string{"P4", "P5"}, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbBandalar, csJoin([]model.Event{fbDied(500, fbP(4))}, tc.rez, stretch)...)
			f.Roles[fbP(5).ID] = "healer"
			if d := csCause(t, f, fbP(1), 7510); d.Cause != model.CauseUnhealed || !slices.Equal(d.Owners, tc.owners) {
				t.Errorf("P1 death cause=%q owners=%v, want %q %v", d.Cause, d.Owners, model.CauseUnhealed, tc.owners)
			}
			for n, want := range map[int]int64{4: tc.p4, 5: 1} {
				_, out := fbReview(t, f, n, "output")
				if got := out.Evidence.Counts["unhealed_deaths"]; got != want {
					t.Errorf("P%d unhealed_deaths=%d, want %d", n, got, want)
				}
			}
		})
	}
}

// Raid-wide (fightView.alive): P5 died at 500 and a contradicted RESURRECT
// names him at 1000, so he is not alive when a non-mechanic boss spell hits
// P1, P2 and P3 at 5000: 3 of the 5 living players (0.6), raid-wide, and
// P1's death is unavoidable. Control: with P5's resurrection accepted the
// same hits are 3 of 6 (0.5): not raid-wide (unresolved).
func TestCorpseStateRaidwideCountsOnlyTheLiving(t *testing.T) {
	boss := fbBoss(fbBandalar)
	hits := []model.Event{fbHit(5000, boss, fbP(1), fbOther, 6000), fbHit(5000, boss, fbP(2), fbOther, 6000), fbHit(5000, boss, fbP(3), fbOther, 6000), fbDied(5010, fbP(1))}
	for _, tc := range []struct {
		name  string
		rez   []model.Event
		cause string
	}{
		{"contradicted", csContradicted(1000, fbP(5)), model.CauseUnavoidable},
		{"accepted_control", csAccepted(1000, fbP(5)), model.CauseUnresolved},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbBandalar, csJoin([]model.Event{fbDied(500, fbP(5))}, tc.rez, hits)...)
			if d := csCause(t, f, fbP(1), 5010); d.Cause != tc.cause {
				t.Errorf("P1 death cause=%q, want %q", d.Cause, tc.cause)
			}
		})
	}
}

// Raid-wide (hit players): a hit on a corpse (P5 died at 500, his
// resurrection at 9000 is accepted later) is no raid-wide evidence: P1 and P2
// are the only living players hit, fewer than 3, so P1's death is not
// raid-wide. Control: the third hit on a living P3 makes it raid-wide (3 of 5
// alive).
func TestCorpseStateRaidwideIgnoresCorpseHits(t *testing.T) {
	boss := fbBoss(fbBandalar)
	for _, tc := range []struct {
		name  string
		third model.Actor
		cause string
	}{
		{"corpse_hit", fbP(5), model.CauseUnresolved},
		{"live_control", fbP(3), model.CauseUnavoidable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ev := csJoin([]model.Event{fbDied(500, fbP(5)), fbHit(5000, boss, fbP(1), fbOther, 6000), fbHit(5000, boss, fbP(2), fbOther, 6000), fbHit(5000, boss, tc.third, fbOther, 6000), fbDied(5010, fbP(1))},
				csAccepted(9000, fbP(5)))
			if d := csCause(t, fbFight(fbBandalar, ev...), fbP(1), 5010); d.Cause != tc.cause {
				t.Errorf("P1 death cause=%q, want %q", d.Cause, tc.cause)
			}
		})
	}
}

// One-shot (oneShot): P1 died at 2000; a 4500 hit on his corpse at 4500 sits
// inside the 1500 ms one-shot window of his next death (5810), before his
// accepted resurrection at 5000. Only the live 6000 hit counts: less than
// his 10000 max health, no one-shot. Control: the same 4500 hit on the
// living P1 (no earlier death) makes 10500 in the window: one-shot.
func TestCorpseStateOneShotIgnoresCorpseDamage(t *testing.T) {
	boss := fbBoss(fbBandalar)
	tail := []model.Event{fbHit(4500, boss, fbP(1), fbOther, 4500), fbHit(5800, boss, fbP(1), fbOther, 6000), fbDied(5810, fbP(1))}
	f := fbFight(fbBandalar, csJoin([]model.Event{fbHit(1990, boss, fbP(1), fbOther, 9000), fbDied(2000, fbP(1))}, csAccepted(5000, fbP(1)), tail)...)
	if d := csCause(t, f, fbP(1), 5810); d.Cause == model.CauseUnavoidable {
		t.Errorf("P1 death cause=%q: one-shot from a corpse hit", d.Cause)
	}
	t.Run("live_control", func(t *testing.T) {
		if d := csCause(t, fbFight(fbBandalar, tail...), fbP(1), 5810); d.Cause != model.CauseUnavoidable {
			t.Errorf("P1 death cause=%q, want %q", d.Cause, model.CauseUnavoidable)
		}
	})
}

// Time alive (score view): P1 died at 2000 and a contradicted RESURRECT at
// 3000 is never accepted: he is alive 2000 ms of the 60000 ms pull. Control:
// accepted (positive sample at 3100) he is alive again from the RESURRECT
// line at 3000: 2000 + 57000.
func TestCorpseStateTimeAliveEndsAtTheEffectiveRevival(t *testing.T) {
	for _, tc := range []struct {
		name  string
		rez   []model.Event
		alive int64
	}{
		{"contradicted", csContradicted(3000, fbP(1)), 2000},
		{"accepted_control", csAccepted(3000, fbP(1)), 2000 + 60000 - 3000},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := fbFight(fbBandalar, csJoin([]model.Event{fbDied(2000, fbP(1))}, tc.rez)...)
			_, out := fbReview(t, f, 1, "output")
			if got := out.Evidence.Counts["alive_ms"]; got != tc.alive {
				t.Errorf("P1 alive_ms=%d, want %d", got, tc.alive)
			}
		})
	}
}
