package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// 1.9.12 bear lookup r3 (hermes ruling 15 Dec): a dps or healer night whose
// output was not scored on any pull because every candidate pull was
// form-unclear has no rank and says so exactly. A tank ranks on mechanics.

func unclearPull(d model.Actor, s, n int64) []model.Event {
	// 13 Dec 3483 shape: bear 52 / cat 46 / none 2.
	return []model.Event{cast(s+1000, d, abilityMaul), removed(s+n*52/100, d, formDireBearAura), applied(s+n*54/100, d, formCatAura), cast(s+n*60/100, d, abilityShred)}
}

func nightOf(t *testing.T, id string, c cfg.Config, fs ...model.Fight) model.NightScore {
	t.Helper()
	n := score.NewNight(model.RunRaid, fs, nil, c)
	for _, f := range fs {
		n.Fight(f, nil)
	}
	for _, s := range n.Result() {
		if s.PlayerID == id {
			return s
		}
	}
	t.Fatal("player has no night")
	return model.NightScore{}
}

func TestDruidForm_AllUnclearNightHasNoRankText(t *testing.T) {
	f := druidFight("DRUID.feral", unclearPull)
	got := nightOf(t, f.Players[0].ID, druidConfig(t, ""), f)
	if got.Rank.Present || got.UnrankedReason != model.CorePartReason("output") || !got.Tenths.Present {
		t.Fatalf("all-unclear dps night: rank %v reason %q score %v", got.Rank, got.UnrankedReason, got.Tenths)
	}
	if !got.OutputFormUnclearOnEveryPull() {
		t.Fatal("all-unclear dps night not recognised")
	}
	if model.NoRankFormUnclear != "No rank: output couldn't be scored on any pull (form unclear)" {
		t.Fatalf("text %q", model.NoRankFormUnclear)
	}

	// One decided pull beside the unclear one: output is scored, the night ranks
	// on the usual rules and the all-unclear text does not apply.
	g := druidFight("DRUID.feral", func(d model.Actor, s, n int64) []model.Event {
		return []model.Event{applied(s, d, formCatAura), cast(s+1000, d, abilityShred)}
	})
	g.ID = "fight-cat"
	mixed := nightOf(t, f.Players[0].ID, druidConfig(t, ""), f, g)
	if mixed.OutputFormUnclearOnEveryPull() || mixed.UnrankedReason == model.CorePartReason("output") {
		t.Fatalf("a night with a decided pull marked all-unclear: reason %q", mixed.UnrankedReason)
	}
}

// Tank control: a bear tank with every kill unclear ranks as any tank with
// unmeasured output does (tank core part is mechanics); no all-unclear text.
func TestDruidForm_AllUnclearBearTankStillRanks(t *testing.T) {
	f := druidFight("DRUID.feral", unclearPull)
	tank := fixture("tank", "tank")
	tank.EncounterID, tank.Specs = f.EncounterID, map[string]string{tank.Players[0].ID: "DRUID.feral", tank.Players[1].ID: "WARRIOR.protection"}
	tank.Events = append(tank.Events, unclearPull(tank.Players[0], tank.StartMs, tank.DurationMs.V)...)
	c := druidConfig(t, "")
	got := nightOf(t, tank.Players[0].ID, c, tank)
	if !part(t, got, "output").OutputNotApplicable() {
		t.Fatalf("tank fixture's output is not N/A: %+v", part(t, got, "output"))
	}
	if got.OutputFormUnclearOnEveryPull() || got.UnrankedReason != "" || !got.Rank.Present {
		t.Fatalf("all-unclear bear tank: rank %v reason %q", got.Rank, got.UnrankedReason)
	}
}
