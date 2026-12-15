package pipeline

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// N3 (hermes ruling, 1.9.12): a DRUID.feral player's output on an unclear-form
// pull is not applicable. The card shows the exact label and the part is
// excluded from the weight, like a not-built part; no measures are listed.
func TestDruidForm_CardLabelForUnclearOutput(t *testing.T) {
	f := explainFight("f1", true)
	f.Specs = map[string]string{"p": "DRUID.feral"}
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: "Output not scored: form changed during this pull",
		Counts: counts("druid_form_bear_ms", 31200, "druid_form_cat_ms", 27600, "druid_form_unknown_ms", 1200, "druid_form_unclear", 1)}}
	night := model.NightScore{PlayerID: "p", Fights: []model.FightScore{{FightID: "f1", PlayerID: "p", Role: "dps", Parts: []model.Part{na}}}}
	views, _ := PlayerEvidence(night, []model.Fight{f}, testConfig(t))
	pv := views[0].Parts[0]
	if pv.Score != "Output not scored: form changed during this pull" || pv.Weight != "excluded" || len(pv.Measures) != 0 {
		t.Fatalf("unclear output card: score %q weight %q measures %v", pv.Score, pv.Weight, pv.Measures)
	}

	// Any other unmeasured output keeps "not measured" and its weight.
	night.Fights[0].Parts[0] = model.Part{Name: "output", Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: counts("boss_damage", 0)}}
	views, _ = PlayerEvidence(night, []model.Fight{f}, testConfig(t))
	if pv := views[0].Parts[0]; pv.Score != "not measured" || pv.Weight == "excluded" {
		t.Fatalf("plain unmeasured output card: score %q weight %q", pv.Score, pv.Weight)
	}
}
