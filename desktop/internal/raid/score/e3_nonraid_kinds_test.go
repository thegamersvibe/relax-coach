package score_test

import (
	"math/big"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// #186: E3 is raid-only for every run kind that is not a raid, not only for
// dungeons. RunUnknown is a run segmentation left unlabelled (its fights may
// still be admitted and scored, TestLoneTankReasonOnlyInRaids): it keeps the
// flat wipe weight, no farm wipes and every pull's coverage weight.

var nonRaidKinds = []struct {
	name string
	kind model.RunKind
	run  func(...model.Fight) []model.Fight
}{
	{"dungeon", model.RunDungeon, inDungeon},
	{"unknown", model.RunUnknown, func(f ...model.Fight) []model.Fight { return f }},
}

func TestE3NonRaidKindsKeepTheFlatWipeWeight(t *testing.T) {
	c := config(t)
	for _, k := range nonRaidKinds {
		t.Run(k.name, func(t *testing.T) {
			if score.ProgressWeights(k.kind, c) {
				t.Fatal("progress weights on a non-raid run")
			}
			progress := k.run(e3Wipe(0, "a"), e3Kill(200000, "b"))
			e3Check(t, kindNight(t, k.kind, c, progress...), map[string]*big.Rat{progress[0].ID: r(1, 2), progress[1].ID: r(1, 1)})
			farm := k.run(e3Kill(0, "b"), e3Wipe(200000, "c"), e3Wipe(400000, "d"), e3Wipe(600000, "e"))
			if got := score.FarmWipes(k.kind, farm, c); len(got) != 0 {
				t.Fatalf("farm wipes %v", got)
			}
			e3Check(t, kindNight(t, k.kind, c, farm...), map[string]*big.Rat{farm[0].ID: r(1, 1), farm[1].ID: r(1, 2), farm[2].ID: r(1, 2), farm[3].ID: r(1, 2)})
		})
	}
	if !score.ProgressWeights(model.RunRaid, c) {
		t.Fatal("raid control: no progress weights")
	}
}

func TestE3NonRaidKindsKeepShortPullCoverage(t *testing.T) {
	c := config(t)
	off := c
	off.Scoring.Night.MinCoveragePullMs = 0
	for _, k := range nonRaidKinds {
		t.Run(k.name, func(t *testing.T) {
			kill := k.run(e3Kill(0, "b"))
			short := k.run(e3Kill(0, "b"), e3ShortWipe(200000, "a", 1210))
			base := kindNight(t, k.kind, c, kill...).Coverage
			got := kindNight(t, k.kind, c, short...).Coverage
			if want := kindNight(t, k.kind, off, short...).Coverage; got != want || got >= base {
				t.Fatalf("a 1.21 s unmeasured pull gave coverage %d, want %d as before E3 (kill alone %d)", got, want, base)
			}
		})
	}
}

// score.go folds every fight row into the player's all-roles totals (sums),
// which carry the night when the night role is split. A split night in a
// non-raid run must weigh its wipes flat there too: one progress wipe as dps
// and one kill as healer give a tie, so the night is read from sums.
func TestE3NonRaidSplitRoleNightKeepsTheFlatWipeWeight(t *testing.T) {
	c := config(t)
	healerKill := func(dt int64, id string) model.Fight {
		return at(fixture("healer", "dps", "dps", "dps", "dps"), dt, id, 1)
	}
	for _, k := range nonRaidKinds {
		t.Run(k.name, func(t *testing.T) {
			fights := k.run(e3Wipe(0, "a"), healerKill(200000, "b"))
			ns := kindNight(t, k.kind, c, fights...)
			if ns.UnrankedReason != model.ReasonRoleVaries {
				t.Fatalf("precondition: night reason %q, want a split role", ns.UnrankedReason)
			}
			// The raid-weighted night differs here (progress wipe at 1, not 1/2).
			raid := kindNight(t, model.RunRaid, c, fights...)
			off := kindNight(t, k.kind, flat(c), fights...)
			if raid.Tenths == off.Tenths {
				t.Fatalf("fixture: raid and flat weights give the same night %v", off.Tenths)
			}
			if ns.Tenths != off.Tenths || ns.Coverage != off.Coverage {
				t.Fatalf("split-role night %v/%d, want the flat-weight night %v/%d (raid weights give %v)", ns.Tenths, ns.Coverage, off.Tenths, off.Coverage, raid.Tenths)
			}
		})
	}
}
