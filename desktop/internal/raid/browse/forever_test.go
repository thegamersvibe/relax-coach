package browse

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestForeverPackReaderGate(t *testing.T) {
	for _, version := range []int{1, 2} {
		for _, enabled := range []bool{false, true} {
			for _, baseline := range []string{"role", "external:forever-logs:2026-01-02"} {
				in := sample(t)
				in.FormatVersion = version
				in.IncludeSpecs = enabled
				in.Result.IncludeSpecs = enabled
				f := in.Result.Fights[0]
				p := f.Players[0]
				part := model.Part{Name: "output", Tenths: model.Some(700), Coverage: 100, Baseline: baseline, Evidence: model.Evidence{Text: "Synthetic measured output", Counts: map[string]int64{}}}
				if baseline != "role" {
					part.BaselineEntries = model.Some(15)
				}
				in.Result.Scores = []model.NightScore{{PlayerID: p.ID, Fights: []model.FightScore{{PlayerID: p.ID, FightID: f.ID, Role: "dps", Parts: []model.Part{part}}}}}
				rebind(t, &in)
				pack, err := Encode(in)
				if err != nil {
					t.Fatal(err)
				}
				row := obj(t, pack.Parts[1].JSON)["players"].([]any)[0].(map[string]any)
				got, present := row["outputBaseline"]
				entries, countPresent := row["baselineEntries"]
				if version == 2 && enabled {
					if !present || got != baseline {
						t.Fatal("pack baseline lost", got)
					}
					if countPresent != (baseline != "role") || countPresent && entries != float64(15) {
						t.Fatal("pack count lost or invented")
					}
				} else if present || countPresent {
					t.Fatal("reader gate bypassed")
				}
			}
		}
	}
}
