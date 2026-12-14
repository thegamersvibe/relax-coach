package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// #186: E3 (progress and farm wipe weights, the farm-wipe cap and
// min_coverage_pull_ms) applies to raid runs only, as E4 does. A dungeon run
// keeps the pre-E3 night: every boss wipe weighs the flat wipe_weight and a
// short boss pull keeps its coverage weight.

// inDungeon puts a fixture fight in the listed dungeon 329 with five players.
func inDungeon(fights ...model.Fight) []model.Fight {
	out := make([]model.Fight, len(fights))
	for i, f := range fights {
		f.InstanceID, f.GroupSize = 329, 5
		out[i] = f
	}
	return out
}

// kindNight scores fights as one run of the given kind and returns the
// first player's night.
func kindNight(t *testing.T, kind model.RunKind, c cfg.Config, fights ...model.Fight) model.NightScore {
	t.Helper()
	n := score.NewNight(kind, fights, nil, c)
	for _, f := range fights {
		n.Fight(f, nil)
	}
	for _, ns := range n.Result() {
		if ns.PlayerID == fights[0].Players[0].ID {
			return ns
		}
	}
	t.Fatal("first player not scored")
	return model.NightScore{}
}

// flat is the same night under progress_rule "off" (the pre-E3 weights).
func flat(c cfg.Config) cfg.Config {
	c.Scoring.Night.ProgressRule = "off"
	return c
}

func TestE3DungeonProgressWipeKeepsTheFlatWeight(t *testing.T) {
	c := config(t)
	fights := inDungeon(e3Wipe(0, "a"), e3Kill(200000, "b"))
	ns := kindNight(t, model.RunDungeon, c, fights...)
	e3Check(t, ns, map[string]*big.Rat{fights[0].ID: r(1, 2), fights[1].ID: r(1, 1)})
	if off := kindNight(t, model.RunDungeon, flat(c), fights...); ns.Tenths != off.Tenths || ns.Coverage != off.Coverage {
		t.Fatalf("dungeon kill + progress wipe %v/%d, pre-E3 %v/%d", ns.Tenths, ns.Coverage, off.Tenths, off.Coverage)
	}
	// Raid control: the same pulls in a raid run weigh the progress wipe as
	// a kill.
	e3Check(t, kindNight(t, model.RunRaid, c, fights...), map[string]*big.Rat{fights[0].ID: r(1, 1), fights[1].ID: r(1, 1)})
}

func TestE3DungeonFarmWipesKeepTheFlatWeightUncapped(t *testing.T) {
	c := config(t)
	fights := inDungeon(e3Kill(0, "b"), e3Wipe(200000, "a"))
	ns := kindNight(t, model.RunDungeon, c, fights...)
	e3Check(t, ns, map[string]*big.Rat{fights[0].ID: r(1, 1), fights[1].ID: r(1, 2)})
	if off := kindNight(t, model.RunDungeon, flat(c), fights...); ns.Tenths != off.Tenths {
		t.Fatalf("dungeon kill + farm wipe %v, pre-E3 %v", ns.Tenths, off.Tenths)
	}
	// Three wipes after the kill: no farm cap in a dungeon (in a raid each
	// would scale to 1/12, TestE3FarmWipesAreCappedTogether).
	three := inDungeon(e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e"))
	e3Check(t, kindNight(t, model.RunDungeon, c, three...), map[string]*big.Rat{three[0].ID: r(1, 1), three[1].ID: r(1, 2), three[2].ID: r(1, 2), three[3].ID: r(1, 2)})
	e3Check(t, kindNight(t, model.RunRaid, c, three...), map[string]*big.Rat{three[0].ID: r(1, 1), three[1].ID: r(1, 12), three[2].ID: r(1, 12), three[3].ID: r(1, 12)})
}

// Score labels the run from its fights' admission: a dungeon's fights give a
// dungeon night with the flat weights.
func TestE3ScoreOfDungeonFightsKeepsTheFlatWeight(t *testing.T) {
	c := config(t)
	fights := inDungeon(e3Wipe(0, "a"), e3Kill(200000, "b"))
	for _, ns := range score.Score(fights, nil, nil, c) {
		if ns.PlayerID == fights[0].Players[0].ID {
			e3Check(t, ns, map[string]*big.Rat{fights[0].ID: r(1, 2), fights[1].ID: r(1, 1)})
			return
		}
	}
	t.Fatal("first player not scored")
}

func TestE3DungeonShortPullKeepsItsCoverage(t *testing.T) {
	c := config(t)
	kill := inDungeon(e3Kill(0, "b"))
	short := inDungeon(e3Kill(0, "b"), e3ShortWipe(200000, "a", 1210))
	base := kindNight(t, model.RunDungeon, c, kill...).Coverage
	got := kindNight(t, model.RunDungeon, c, short...).Coverage
	off := c
	off.Scoring.Night.MinCoveragePullMs = 0
	if want := kindNight(t, model.RunDungeon, off, short...).Coverage; got != want || got >= base {
		t.Fatalf("dungeon: a 1.21 s unmeasured pull gave coverage %d, want %d as before E3 (kill alone %d)", got, want, base)
	}
	// Raid control: the short pull carries no coverage weight there.
	if raid := kindNight(t, model.RunRaid, c, short...).Coverage; raid != kindNight(t, model.RunRaid, c, kill...).Coverage {
		t.Fatalf("raid: a 1.21 s pull moved coverage to %d", raid)
	}
}

func TestE3FarmWipesAreRaidOnly(t *testing.T) {
	c := config(t)
	fights := inDungeon(e3Kill(0, "b"), e3Wipe(200000, "a"))
	if got := score.FarmWipes(model.RunDungeon, fights, c); len(got) != 0 {
		t.Fatalf("dungeon farm wipes %v", got)
	}
	if got := score.FarmWipes(model.RunRaid, fights, c); !got[fights[1].ID] || len(got) != 1 {
		t.Fatalf("raid farm wipes %v", got)
	}
}

// The night table and EXPLAIN read the night again with the run kind it was
// scored with: in a dungeon they give the flat weights, as the score does.
func TestE3DungeonNightTableAndContributingFollowTheScore(t *testing.T) {
	c := config(t)
	for _, tc := range []struct {
		name   string
		fights []model.Fight
	}{
		{"progress", inDungeon(e3Wipe(0, "a"), e3Kill(200000, "b"))},
		{"farm", inDungeon(e3Kill(0, "b"), e3Wipe(200000, "a"))},
	} {
		ns := kindNight(t, model.RunDungeon, c, tc.fights...)
		off := kindNight(t, model.RunDungeon, flat(c), tc.fights...)
		got, err := score.NightRoleParts(model.RunDungeon, tc.fights, ns, c)
		if err != nil {
			t.Fatal(err)
		}
		want, err := score.NightRoleParts(model.RunDungeon, tc.fights, off, flat(c))
		if err != nil {
			t.Fatal(err)
		}
		for name, v := range want.Parts {
			if got.Parts[name] == nil || got.Parts[name].Cmp(v) != 0 {
				t.Fatalf("%s: night table %s %v, pre-E3 %v", tc.name, name, got.Parts[name], v)
			}
		}
		weights, capped := score.NightContributing(model.RunDungeon, tc.fights, ns, got.Role, c)
		for _, f := range tc.fights {
			w := r(1, 1)
			if f.Success == model.Some(0) {
				w = r(1, 2)
			}
			if weights[f.ID] == nil || weights[f.ID].Cmp(w) != 0 || capped {
				t.Fatalf("%s: contributing %s weight %v (capped %v), want %v", tc.name, f.ID[:1], weights[f.ID], capped, w)
			}
		}
	}
}
