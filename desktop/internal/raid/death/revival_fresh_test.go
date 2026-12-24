package death_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Scoring 1.12.0, fix 1: time a player spent dead is not held against him.
// Lost boss: the tank's 4 s without a hit start again at his revival. The
// tank last hit at 3900, was dead 4000 to 8000 and the boss turned at 9000.
// Controls: never dead he is charged; revived 4000 ms before the turn he is
// free, 4001 ms before it he is charged; a hit after the revival frees him
// and a hit from before his death does not shorten the gap after it.
func TestLostBossGapStartsAtTheRevival(t *testing.T) {
	for _, tc := range []struct {
		name string
		es   []model.Event
		lost bool
	}{
		{"revived_1s_before", []model.Event{hit(3900, tank, boss, 91, 1), died(4000, tank), res(8000, tank), swing(8500, boss, tank, 1)}, false},
		{"alive_and_idle", []model.Event{hit(3900, tank, boss, 91, 1), swing(8500, boss, tank, 1)}, true},
		{"revived_exactly_the_gap_before", []model.Event{hit(3900, tank, boss, 91, 1), died(4000, tank), res(5000, tank), swing(8500, boss, tank, 1)}, false},
		{"revived_1ms_longer_before", []model.Event{hit(3900, tank, boss, 91, 1), died(4000, tank), res(4999, tank), swing(8500, boss, tank, 1)}, true},
		{"revived_and_hit", []model.Event{hit(1000, tank, boss, 91, 1), died(2000, tank), res(3000, tank), hit(6000, tank, boss, 91, 1), swing(8500, boss, tank, 1)}, false},
		{"someone_else_revived", []model.Event{hit(3900, tank, boss, 91, 1), died(4000, other), res(8000, other), swing(8500, boss, tank, 1)}, true},
		{"revived_after_the_turn", []model.Event{hit(3900, tank, boss, 91, 1), swing(8500, boss, tank, 1), swing(9000, boss, victim, 1), died(9100, tank), res(9200, tank)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := reviewFight(append(tc.es, swing(9000, boss, victim, 1), swing(9900, boss, victim, 1), died(10000, victim))...)
			d := forChronologicalVictim(t, f, config())
			if tc.lost {
				wantDeath(t, d, model.CauseLostBoss, "high", model.OwnerPlayer, "", tank.Name)
			} else {
				wantDeath(t, d, model.CauseUnresolved, "low", model.OwnerUndecided, "")
			}
		})
	}
}

// Pulled aggro: a hit from an earlier life is not the pull of this one. The
// victim opened at 50, the tank at 100; he died at 2000 and was revived at
// 6000. Controls: without that death the opener is his pull; a tank who hit
// first in the whole fight keeps the revived player free; another player's
// revival changes nothing.
func TestPulledAggroStartsAtTheRevival(t *testing.T) {
	end := []model.Event{swing(8000, boss, victim, 1), swing(8500, boss, victim, 1), died(8510, victim)}
	open := []model.Event{hit(50, victim, boss, 91, 1), hit(100, tank, boss, 92, 1)}
	for _, tc := range []struct {
		name   string
		es     []model.Event
		pulled bool
	}{
		{"idle_after_the_revival", []model.Event{died(2000, victim), res(6000, victim)}, false},
		{"hits_after_the_revival", []model.Event{died(2000, victim), res(6000, victim), hit(6500, victim, boss, 91, 1)}, false},
		{"never_dead", nil, true},
		{"someone_else_revived", []model.Event{died(2000, other), res(6000, other)}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ds, _, _ := review(t, chronological(fight(append(append(append([]model.Event{}, open...), tc.es...), end...)...)), 100000, config())
			d := ds[len(ds)-1]
			if tc.pulled {
				wantDeath(t, d, model.CausePulledAggro, "high", model.OwnerPlayer, "", victim.Name)
			} else if d.Cause == model.CausePulledAggro || d.OwnerKind == model.OwnerPlayer {
				t.Fatalf("cause=%q owners=%v: charged with a hit from an earlier life", d.Cause, d.Owners)
			}
		})
	}
}
