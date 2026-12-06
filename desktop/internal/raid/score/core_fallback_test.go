package score_test

import (
	"reflect"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	mt "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Never drop a score: a night whose core part was measured only in fights too
// thin to carry a night score (here one trash pull, 5% share) keeps the score
// from every fight's measured parts, exactly as if no core rule applied, and
// is shown unranked with the core reason. Before the fix, the core-less boss
// kept its weight with no coverage and the night fell to 0.04, no score.
func TestThinCoreNightKeepsMeasuredPartsScore(t *testing.T) {
	c := config(t)
	noCore := config(t)
	noCore.Scoring.CoreParts["dps"] = nil
	measured := fixture("dps", "dps")
	trash := measured
	trash.ID, trash.Boss = "trash-pull", false
	boss := coreless(measured, "boss-coreless")
	// A death in the core-less boss makes its mechanics differ from the pull's,
	// so the table check below sees whether that fight is read.
	deaths := []model.Death{mt.DeathOf(boss.Players[0], boss.ID, 130000, model.CauseAvoidable).Owner(model.OwnerPlayer, boss.Players[0].Name).Build()}
	for _, kind := range []model.RunKind{model.RunRaid, model.RunDungeon} {
		for _, fights := range [][]model.Fight{{boss, trash}, {trash, boss}} {
			night := score.NewNight(kind, fights, nil, c)
			ruleless := score.NewNight(kind, fights, nil, noCore)
			for _, f := range fights {
				night.Fight(f, deaths)
				ruleless.Fight(f, deaths)
			}
			p := measured.Players[0]
			n, want := playerScore(t, night.Result(), p), playerScore(t, ruleless.Result(), p)
			var coreRows int
			for _, fs := range n.Fights {
				if fs.UnrankedReason != "" {
					coreRows++
				}
			}
			if coreRows != 1 || !want.Tenths.Present || want.Coverage < 15 {
				t.Fatalf("fixture: core-less rows=%d control score=%v coverage=%d", coreRows, want.Tenths, want.Coverage)
			}
			if n.Tenths != want.Tenths || n.Coverage != want.Coverage || n.Rank.Present || n.UnrankedReason != model.CorePartReason("output") {
				t.Fatalf("kind %v: score=%v coverage=%d rank=%v reason=%q, want score=%v coverage=%d unranked with the core reason", kind, n.Tenths, n.Coverage, n.Rank, n.UnrankedReason, want.Tenths, want.Coverage)
			}
			// The officer table reads the same fights as the score.
			got, err := score.NightRoleParts(fights, n, c)
			if err != nil {
				t.Fatal(err)
			}
			ref, err := score.NightRoleParts(fights, want, noCore)
			if err != nil {
				t.Fatal(err)
			}
			var trashRows []model.FightScore
			for _, fs := range n.Fights {
				if fs.FightID == trash.ID {
					trashRows = append(trashRows, fs)
				}
			}
			if pull, _ := score.NightRoleParts(fights, model.NightScore{Fights: trashRows}, c); reflect.DeepEqual(pull.Parts, ref.Parts) {
				t.Fatal("fixture: the core-less boss does not change the table")
			}
			if !reflect.DeepEqual(got.Parts, ref.Parts) {
				t.Fatalf("table parts %v, want the score's fights %v", got.Parts, ref.Parts)
			}
		}
	}
}

// The reason of a night scored from every fight names the core part no fight
// measured, not the first core-less fight's missing part: utility is never
// measured, output only in the second boss.
func TestFallbackReasonNamesPartUnmeasuredAllNight(t *testing.T) {
	c := config(t)
	c.Scoring.CoreParts["dps"] = []string{"output", "utility"}
	measured := fixture("dps", "dps")
	missing := coreless(measured, "boss-without-output")
	n := playerScore(t, score.Score([]model.Fight{missing, measured}, nil, nil, c), measured.Players[0])
	if n.Fights[0].UnrankedReason != model.CorePartReason("output") || n.Fights[1].UnrankedReason != model.CorePartReason("utility") {
		t.Fatalf("fixture: fight reasons %q, %q", n.Fights[0].UnrankedReason, n.Fights[1].UnrankedReason)
	}
	if !n.Tenths.Present || n.Rank.Present || n.UnrankedReason != model.CorePartReason("utility") {
		t.Fatalf("night score=%v rank=%v reason=%q, want a score unranked with the part no fight measured", n.Tenths, n.Rank, n.UnrankedReason)
	}
}
