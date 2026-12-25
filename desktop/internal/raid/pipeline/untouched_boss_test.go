package pipeline

import (
	"bytes"
	"encoding/json"
	"testing"
)

// Nobody hits the boss, all three damage dealers do the same damage to listed
// adds: equal Output, and none of it is boss damage. listedLog lets everybody
// hit its "boss", which is a listed add here. Every shipped encounter that
// lists adds and leaves the boss to the health rule.
func TestUntouchedBossAddsStayAdds(t *testing.T) {
	c, ran := testConfig(t), 0
	for _, e := range c.Snapshot().Encounters.Encounters {
		if e.TargetRule == nil || len(e.TargetRule.Units) == 0 || len(e.BossUnits) > 0 {
			continue
		}
		ran++
		units := e.TargetRule.Units
		first, last := units[0].ID, units[len(units)-1].ID
		raw := listedLog(t, e.ID, first, []addHit{{multiDps, first, 5000, ""}, {listedDpsB, last, 5000, ""}, {listedDpsC, last, 5000, ""}})
		nights, err := Build(bytes.NewReader(raw), nil, c, Options{Engine: "test", PackFormats: []int{}})
		if err != nil || len(nights) != 1 || nights[0].Status != StatusPublished {
			t.Fatalf("%d: nights %d, %v", e.ID, len(nights), err)
		}
		var night struct {
			Players map[string]struct {
				Fights map[string]struct {
					Role  string
					Parts map[string]*struct {
						Score    *float64
						Evidence struct{ Counts map[string]int64 }
					}
				}
			}
		}
		if err := json.Unmarshal(nights[0].File.Bytes, &night); err != nil {
			t.Fatal(err)
		}
		var scores []float64
		for _, a := range []string{multiDps.Name, listedDpsB.Name, listedDpsC.Name} {
			want := int64(6000)
			if a == listedDpsC.Name {
				want++ // his pet's one hit
			}
			for _, f := range night.Players[a].Fights {
				o := f.Parts["output"]
				if o == nil || o.Score == nil {
					t.Errorf("%d: no Output for role %q", e.ID, f.Role)
					continue
				}
				if n := o.Evidence.Counts; n["boss_damage"] != 0 || n["add_damage"] != want {
					t.Errorf("%d: counts %v, want %d add damage and no boss damage", e.ID, n, want)
				}
				scores = append(scores, *o.Score)
			}
		}
		if len(scores) != 3 || scores[0] != scores[1] || scores[1] != scores[2] {
			t.Errorf("%d: Output %v for equal work", e.ID, scores)
		}
	}
	if ran < 8 {
		t.Errorf("only %d encounters checked", ran)
	}
}
