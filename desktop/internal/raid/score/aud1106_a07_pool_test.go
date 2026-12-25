package score_test

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"reflect"
	"testing"
)

func TestA07SurvivalCountedSwap(t *testing.T) {
	c := w3Config(t)
	c.Scoring.Night.KillsOnly = true
	kill, wipe, idle := w3Pull("kill", 8, 4, 1), w3Pull("wipe", 0, 12, 5), w3Pull("idle", 0, 0, 0)
	wipe.Success = model.Some(0)
	p := kill.Players[0]
	fs := []model.Fight{kill, wipe, idle}
	if !reflect.DeepEqual(w3Night(t, c, false, fs...), w3Night(t, cfgWithoutCellsA07(c), true, fs...)) {
		t.Fatal("no-cell fallback differs from off")
	}
	on := w3Night(t, c, true, fs...)
	if got, ctl := w3Mechanics(t, on, p, 0), w3Mechanics(t, w3Night(t, c, true, kill), p, 0); !reflect.DeepEqual(got, ctl) || !got.Tenths.Present {
		t.Fatal("non-counted wipe leaked into kill")
	}
	for _, i := range []int{1, 2} {
		m := w3Mechanics(t, on, p, i)
		if !m.Tenths.Present || m.Evidence.Counts["measured.boss_avoided"] != 0 {
			t.Errorf("fallback %d %v", i, m.Tenths)
		}
	}
	for _, metric := range []string{cfg.MeleeMetricAvoided, cfg.MeleeMetricCritCrush} {
		for i, f := range fs[:2] {
			if score.SurvivalPooled(true, c, model.RunRaid, f, p.ID, "tank", metric) != (i == 0) {
				t.Errorf("pool eligibility mismatch %s %s", metric, f.ID)
			}
		}
	}
}

func cfgWithoutCellsA07(c cfg.Config) cfg.Config { c.Melee = nil; return c }
