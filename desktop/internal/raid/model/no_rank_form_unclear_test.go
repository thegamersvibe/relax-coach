package model_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 r3: the all-unclear no-rank case is exactly "output is a missing core
// part, and every pull where output was tried was form-unclear".
func TestOutputFormUnclearOnEveryPull(t *testing.T) {
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: map[string]int64{"druid_form_unclear": 1}}}
	tried := model.Part{Name: "output", Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: map[string]int64{"baseline_players": 1}}}
	untried := model.Part{Name: "output"} // partial or unobserved pull: nothing was tried
	night := func(reason string, parts ...model.Part) model.NightScore {
		n := model.NightScore{Tenths: model.Some(500), UnrankedReason: reason}
		for _, p := range parts {
			n.Fights = append(n.Fights, model.FightScore{Role: "dps", Parts: []model.Part{p}})
		}
		return n
	}
	core := model.CorePartReason("output")
	for _, tc := range []struct {
		what string
		n    model.NightScore
		want bool
	}{
		{"one unclear pull", night(core, na), true},
		{"two unclear pulls and an untried pull", night(core, na, untried, na), true},
		{"unclear and a tried unmeasured pull", night(core, na, tried), false},
		{"no unclear pull", night(core, tried), false},
		{"only untried pulls", night(core, untried), false},
		{"another reason", night(model.ReasonLowCoverage, na), false},
		{"ranked", night("", na), false},
	} {
		if got := tc.n.OutputFormUnclearOnEveryPull(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.what, got, tc.want)
		}
	}
}
