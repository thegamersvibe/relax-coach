package result

import (
	"reflect"
	"testing"
)

func TestNotBuiltPublicationGuard(t *testing.T) {
	in := syntheticNight(t)
	for i := range in.Scores {
		for j := range in.Scores[i].Fights {
			for k := range in.Scores[i].Fights[j].Parts {
				p := &in.Scores[i].Fights[j].Parts[k]
				if !p.Tenths.Present {
					continue
				}
				p.NotBuilt = true
				if file, err := Encode(in); err == nil || len(file.Bytes) != 0 {
					t.Fatal("measured not-built part published")
				}
				return
			}
		}
	}
	t.Fatal("fixture needs a measured part")
}

func TestNotBuiltNightMetadata(t *testing.T) {
	in := syntheticNight(t)
	in.IncludeCoverageDetail = true
	file, err := Encode(in)
	doc := decodeFile(t, file, err)
	if doc["formatVersion"] != float64(1) {
		t.Fatal("format changed")
	}
	for _, n := range in.Scores {
		if len(n.Fights) == 0 {
			continue
		}
		name := ""
		for _, p := range in.Roster {
			if p.ID == n.PlayerID {
				name = p.Name
			}
		}
		player := obj(obj(doc["players"])[name])
		if !reflect.DeepEqual(player["excludedParts"], []any{"utility"}) {
			t.Fatal("night did not list excluded utility")
		}
		for _, fs := range n.Fights {
			row := obj(obj(player["fights"])[fs.FightID])
			if !reflect.DeepEqual(row["excludedParts"], []any{"utility"}) || obj(row["parts"])["utility"] != nil || obj(row["parts"])["preparation"] != nil {
				t.Fatal("not-built vs unmeasured metadata lost")
			}
		}
		if n.UnrankedReason != "" && obj(player["night"])["unrankedReason"] != n.UnrankedReason {
			t.Fatal("unranked reason missing")
		}
	}
}
