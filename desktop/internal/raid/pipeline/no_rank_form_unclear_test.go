package pipeline

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 r3: the card's no-rank line. The all-unclear case shows its exact
// text instead of "Unranked: core part not measured: output"; every other
// reason keeps the Unranked line; a non-raid run shows neither.
func TestRankStatusFormUnclear(t *testing.T) {
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: map[string]int64{"druid_form_unclear": 1}}}
	n := model.NightScore{Tenths: model.Some(500), UnrankedReason: model.CorePartReason("output"), Fights: []model.FightScore{{Role: "dps", Parts: []model.Part{na}}}}
	if u, nr := RankStatus(n, model.RunRaid); u != "" || nr != "No rank: output couldn't be scored on any pull (form unclear)" {
		t.Fatalf("all-unclear: unranked %q no-rank %q", u, nr)
	}
	other := n
	other.Fights = []model.FightScore{{Role: "dps", Parts: []model.Part{{Name: "output", Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: map[string]int64{}}}}}}
	if u, nr := RankStatus(other, model.RunRaid); u != model.CorePartReason("output") || nr != "" {
		t.Fatalf("other core reason: unranked %q no-rank %q", u, nr)
	}
	if u, nr := RankStatus(n, model.RunDungeon); u != "" || nr != "" {
		t.Fatalf("dungeon: unranked %q no-rank %q", u, nr)
	}
}
