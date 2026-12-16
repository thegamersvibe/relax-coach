package result

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// D4 through the collector, not on a hand-built playerReasons: reasonsOf must
// record which kept fights carry a present output, so validate can refuse a
// noRankCause beside a scored output. Fight f1 is an N3 pull (output not
// applicable, form unclear); fight f2 carries a PRESENT output part without
// evidence text, which OutputFormUnclearOnEveryPull skips, so the night still
// gets noRankCause. The collector's output map is the only thing that tells
// validate that f2 is scored. A collector that recorded every output as null
// would publish noRankCause on a night with a scored pull.
func TestPartReasons_CollectorRefusesCauseBesideScoredOutput(t *testing.T) {
	player := model.Actor{ID: "Player-8888-0000CE01", Name: "Collectorone-Example"}
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: map[string]int64{
		"druid_form_bear_ms": 31200, "druid_form_cat_ms": 27600, "druid_form_unknown_ms": 1200, "druid_form_unclear": 1}}}
	scored := model.Part{Name: "output", Tenths: model.Some(640)}
	night := model.NightScore{
		PlayerID:       player.ID,
		UnrankedReason: model.CorePartReason("output"),
		Fights: []model.FightScore{
			{FightID: "f1", PlayerID: player.ID, Parts: []model.Part{na}},
			{FightID: "f2", PlayerID: player.ID, Parts: []model.Part{scored}},
		},
	}
	fights := []model.Fight{{ID: "f1", Players: []model.Actor{player}}, {ID: "f2", Players: []model.Actor{player}}}
	in := Input{Kind: model.RunRaid, IncludeCoverageDetail: true, IncludePartReasons: true}
	if !night.OutputFormUnclearOnEveryPull() {
		t.Fatal("fixture: the night must qualify for noRankCause")
	}

	r := reasonsOf(player, night, in, fights)
	if r.noRankCause != NoRankCauseFormUnclear || len(r.entries) != 1 || r.entries[0].fightID != "f1" {
		t.Fatalf("fixture: collector gave cause %q, %d entries", r.noRankCause, len(r.entries))
	}
	err := r.validate()
	if err == nil || !strings.Contains(err.Error(), "beside a scored output") {
		t.Fatalf("collected noRankCause beside f2's scored output: got %v, want the refusal", err)
	}

	// Control: the same night without the scored pull is valid.
	night.Fights = night.Fights[:1]
	if err := reasonsOf(player, night, in, fights[:1]).validate(); err != nil {
		t.Fatalf("control refused: %v", err)
	}
}
