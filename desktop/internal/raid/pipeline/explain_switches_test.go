package pipeline

import (
	"slices"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func healerExplainInput(t *testing.T) ExplainInput {
	in := dpsInput(t)
	in.Summary.Role = "healer"
	in.Night.Fights[0].Role = "healer"
	return in
}

func hasLine(why []string, pred func(string) bool) bool { return slices.ContainsFunc(why, pred) }

// D9 (second opinion #7): the answered-Output and need-aware Activity driver
// lines render through the public, page-facing ExplainPlayer.
func TestExplainHealerDriversRender(t *testing.T) {
	in := healerExplainInput(t)
	in.Night.Fights[0].Parts[0] = part("output", 500, counts("answered_effective", 1000, "answered_absorb", 500, "team_answered", 6000, "baseline_players", 4))
	in.Night.Fights[0].Parts[1] = part("activity", 500, counts("need_ms", 40000, "need_active_ms", 15000, "forced_idle_ms", 10000, "fight_ms", 60000, "alive_ms", 60000))
	in.Summary.Parts["output"], in.Summary.Parts["activity"] = rat(500), rat(500)
	in.Config.Scoring.Healer.OutputMethod = "answered"
	why, _ := ExplainPlayer(in)
	if !hasLine(why, func(l string) bool {
		return strings.HasPrefix(l, "Output 50.0 (") && strings.Contains(l, "25.0% of the healers' answered healing")
	}) {
		t.Fatalf("no answered Output line: %q", why)
	}
	if !hasLine(why, func(l string) bool {
		return strings.HasPrefix(l, "Activity 50.0 (") && strings.Contains(l, "active 50.0% of the time someone needed healing (10 s dry")
	}) {
		t.Fatalf("no need-aware Activity line: %q", why)
	}
}

// D9 (second opinion #8c): the Why names every switch that changed a score:
// team charge, Utility measures, each disabled debuff (id, and name when the
// log has it), and all mana signals off.
func TestExplainNamesEverySwitch(t *testing.T) {
	in := healerExplainInput(t)
	out := part("output", 1000, counts("team_charge_off", 1))
	out.Evidence.Text = "Team charge turned off by officers."
	util := part("utility", 1000, counts("utility_off.dispels", 1, "dispel_auras_off", 2, "dispel_off_aura.1258971", 1, "dispel_off_aura.77", 1))
	util.Evidence.Text = "Dispels turned off by officers."
	in.Night.Fights[0].Parts[0], in.Night.Fights[0].Parts[3] = out, util
	f := in.Fights["f1"]
	f.Events = []model.Event{{Kind: model.AuraApplied, AuraType: "DEBUFF", SpellID: 1258971, SpellName: "Withering Rot"}}
	in.Fights["f1"] = f
	in.Config.Scoring.Healer.ManaOff = []string{"capacity", "dry_recovery", "wasted_mana"}
	why, _ := ExplainPlayer(in)
	for _, want := range []string{
		"Team charge turned off by officers.",
		"Dispels turned off by officers.",
		"Dispels of debuff 77 and Withering Rot (1258971) turned off by officers.",
		"Mana: every mana signal turned off by officers.",
	} {
		if !slices.Contains(why, want) {
			t.Errorf("missing %q in %q", want, why)
		}
	}
}
