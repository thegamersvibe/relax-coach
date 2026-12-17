package score_test

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// SurvivalPooled is the pull set W3 pools per measure (the tank's Why swing
// facts read it): a raid boss pull on his tank row with a melee cell for his
// profile and that metric. Each condition alone leaves the pull out.
func TestSurvivalPooled(t *testing.T) {
	f := w3Pull("a", 1, 1, 0)
	id := f.Players[0].ID
	avoidedOnly := w3Config(t, cfg.MeleeCell{EncounterID: 7, Profile: "WARRIOR.protection", Metric: "avoided", Median: .5, Kills: 20})
	trash := f
	trash.Boss = false
	noPolicy := w3Config(t)
	noPolicy.Scoring.TankSurvival = nil
	for _, c := range []struct {
		name   string
		c      cfg.Config
		run    model.RunKind
		f      model.Fight
		role   string
		metric string
		want   bool
	}{
		{"both cells, avoided", w3Config(t), model.RunRaid, f, "tank", cfg.MeleeMetricAvoided, true},
		{"both cells, crit+crush", w3Config(t), model.RunRaid, f, "tank", cfg.MeleeMetricCritCrush, true},
		{"avoided cell only, avoided", avoidedOnly, model.RunRaid, f, "tank", cfg.MeleeMetricAvoided, true},
		{"avoided cell only, crit+crush", avoidedOnly, model.RunRaid, f, "tank", cfg.MeleeMetricCritCrush, false},
		{"no cells", config(t), model.RunRaid, f, "tank", cfg.MeleeMetricAvoided, false},
		{"no tank_survival", noPolicy, model.RunRaid, f, "tank", cfg.MeleeMetricAvoided, false},
		{"dungeon", w3Config(t), model.RunDungeon, f, "tank", cfg.MeleeMetricAvoided, false},
		{"trash", w3Config(t), model.RunRaid, trash, "tank", cfg.MeleeMetricAvoided, false},
		{"dps row", w3Config(t), model.RunRaid, f, "dps", cfg.MeleeMetricAvoided, false},
	} {
		if got := score.SurvivalPooled(c.c, c.run, c.f, id, c.role, c.metric); got != c.want {
			t.Errorf("%s: pooled = %v, want %v", c.name, got, c.want)
		}
	}
}
