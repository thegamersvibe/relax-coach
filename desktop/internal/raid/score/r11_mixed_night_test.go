package score_test

import (
	"fmt"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// R11 (1.9.13): ranking is decided from the night's raid fights, not from
// its last fight. A night whose raid boss pulls (instance 99, inferred raid
// by group size) are followed by a boss reporting the listed dungeon 329
// used to skip rank() entirely: every player, including an off-tank-only
// player who missed the last boss, ended with no rank and no reason.

const r11DungeonInstance = 329 // Stratholme, listed as a dungeon

// r11Night builds raid boss pulls in instance 99 where player 1 is marked
// off-tank on every pull, then (when lastDungeon) a dungeon boss in 329 that
// player 1 missed.
func r11Night(t *testing.T, raidBosses int, partialOT, lastDungeon bool) []model.Fight {
	t.Helper()
	var fights []model.Fight
	for i := 0; i < raidBosses; i++ {
		f := fixture("tank", "dps", "dps", "dps")
		f.ID, f.EncounterID = fmt.Sprintf("r11-raid-%d", i), int64(7+i)
		markOffTank(t, &f, f.Players[1].ID)
		f.Partial = partialOT && i == 0
		fights = append(fights, f)
	}
	if lastDungeon {
		f := fixture("tank", "dps", "dps", "dps")
		f.ID, f.EncounterID = "r11-dungeon", 99
		f.InstanceID = r11DungeonInstance
		missed := f.Players[1].ID
		players := f.Players[:0:0]
		for _, p := range f.Players {
			if p.ID != missed {
				players = append(players, p)
			}
		}
		f.Players = players
		fights = append(fights, f)
	}
	return fights
}

func r11Kind(t *testing.T, f model.Fight, c cfg.Config) model.RunKind {
	t.Helper()
	k, _ := f.AdmissionKind(c.InstanceKind)
	return k
}

// r11Score is the producers' path: NewNight with the segmentation label
// raid (pipeline and raid worker), streamed a fight at a time. The cleanup
// then checks that Score (admission label) gives the same night.
func r11Score(t *testing.T, fights []model.Fight, c cfg.Config) []model.NightScore {
	t.Helper()
	n := score.NewNight(model.RunRaid, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	t.Cleanup(func() { checkStream(t, model.RunRaid, fights, c) })
	return n.Result()
}

// Never silence: every scored or unscored player on a night with raid boss
// pulls has a rank or an explicit reason.
func r11NoSilence(t *testing.T, got []model.NightScore) {
	t.Helper()
	for _, n := range got {
		if !n.Rank.Present && n.UnrankedReason == "" {
			t.Errorf("player %s: score=%v coverage=%d rank=none reason=none (silence)", n.PlayerID, n.Tenths, n.Coverage)
		}
	}
}

func TestR11MixedNightPremise(t *testing.T) {
	c := config(t)
	fights := r11Night(t, 2, false, true)
	if k := r11Kind(t, fights[0], c); k != model.RunRaid {
		t.Fatalf("raid boss admission = %v, want raid", k)
	}
	if k := r11Kind(t, fights[len(fights)-1], c); k != model.RunDungeon {
		t.Fatalf("last boss admission = %v, want dungeon", k)
	}
}

// The off-tank-only player, complete pulls: he has a score, and a rank or a
// reason; the whole night is ranked as on a raid-last night.
func TestR11MixedNightOffTankOnlyRankedOrReasoned(t *testing.T) {
	c := config(t)
	fights := r11Night(t, 2, false, true)
	got := r11Score(t, fights, c)
	r11NoSilence(t, got)
	ot := playerScore(t, got, fights[0].Players[1])
	if !ot.Tenths.Present {
		t.Fatalf("off-tank-only player has no score: %+v", ot)
	}
	ranked := 0
	for _, n := range got {
		if n.Rank.Present {
			ranked++
		}
	}
	if ranked == 0 {
		t.Fatal("mixed night with raid boss pulls ranked nobody")
	}
	// The ranking equals the same raid pulls without the trailing dungeon
	// boss, for every player of those pulls (ranks among the raid pulls'
	// players may shift only by the extra dungeon-only rows; here the
	// dungeon boss has the same players minus the off-tank, so compare the
	// off-tank's reason/rank presence).
	raidOnly := score.Score(r11Night(t, 2, false, false), nil, nil, c)
	ro := playerScore(t, raidOnly, fights[0].Players[1])
	if ro.Rank.Present != ot.Rank.Present || (!ot.Rank.Present && ro.UnrankedReason != ot.UnrankedReason) {
		t.Fatalf("off-tank rank/reason %v/%q, raid-only night %v/%q", ot.Rank, ot.UnrankedReason, ro.Rank, ro.UnrankedReason)
	}
}

// buiden's #229 repro: the off-tank's only boss pull is incomplete (no
// score). He gets the explicit not-enough-measured-data reason.
func TestR11MixedNightUnscoredOffTankGetsReason(t *testing.T) {
	c := config(t)
	fights := r11Night(t, 1, true, true)
	got := r11Score(t, fights, c)
	r11NoSilence(t, got)
	ot := playerScore(t, got, fights[0].Players[1])
	if ot.Tenths.Present || ot.Rank.Present || ot.UnrankedReason != model.ReasonNotEnoughData {
		t.Fatalf("off-tank: score=%v rank=%v reason=%q, want no score, no rank, %q", ot.Tenths, ot.Rank, ot.UnrankedReason, model.ReasonNotEnoughData)
	}
}

// Order does not matter: the dungeon boss first, the raid pull last, gives
// the same judgement (this order already ranked before R11).
func TestR11MixedNightOrderIndependent(t *testing.T) {
	c := config(t)
	last := r11Night(t, 1, true, true)
	first := append([]model.Fight{last[1]}, last[0])
	a, b := r11Score(t, last, c), r11Score(t, first, c)
	for _, p := range last[0].Players {
		x, y := playerScore(t, a, p), playerScore(t, b, p)
		if x.Rank != y.Rank || x.UnrankedReason != y.UnrankedReason || x.Tenths != y.Tenths {
			t.Errorf("player %s: dungeon-last %v/%v/%q, dungeon-first %v/%v/%q", p.ID, x.Tenths, x.Rank, x.UnrankedReason, y.Tenths, y.Rank, y.UnrankedReason)
		}
	}
}

// Control: a night of dungeon boss pulls only stays unranked with no reason
// (dungeons carry no ranking and no unranked reason).
func TestR11DungeonOnlyNightStaysUnranked(t *testing.T) {
	c := config(t)
	var fights []model.Fight
	for i := 0; i < 2; i++ {
		f := fixture("tank", "dps", "dps", "dps")
		f.ID, f.EncounterID, f.InstanceID = fmt.Sprintf("r11-dng-%d", i), int64(7+i), r11DungeonInstance
		fights = append(fights, f)
	}
	for _, n := range score.Score(fights, nil, nil, c) {
		if n.Rank.Present || n.UnrankedReason != "" {
			t.Fatalf("dungeon night player %s: rank=%v reason=%q, want none", n.PlayerID, n.Rank, n.UnrankedReason)
		}
	}
}

// Control: raid trash in instance 99 with no admitted boss, then a dungeon
// boss: no raid boss pull, so no ranking (the raid label needs an admitted
// raid boss pull).
func TestR11RaidTrashThenDungeonBossStaysUnranked(t *testing.T) {
	c := config(t)
	trash := fixture("tank", "dps", "dps", "dps")
	trash.ID, trash.Boss = "r11-trash", false
	trash.ObservedGroupSize = 10
	dng := fixture("tank", "dps", "dps", "dps")
	dng.ID, dng.InstanceID = "r11-dng", r11DungeonInstance
	fights := []model.Fight{trash, dng}
	if k := r11Kind(t, trash, c); k != model.RunRaid {
		t.Skipf("trash premise: admission %v, want raid", k)
	}
	for _, n := range score.Score(fights, nil, nil, c) {
		if n.Rank.Present || n.UnrankedReason != "" {
			t.Fatalf("player %s: rank=%v reason=%q, want none", n.PlayerID, n.Rank, n.UnrankedReason)
		}
	}
}
