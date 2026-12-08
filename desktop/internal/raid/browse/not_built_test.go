package browse

import (
	"encoding/json"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
	"reflect"
	"testing"
)

func TestNotBuiltBrowseMetadata(t *testing.T) {
	n := r10Night(t)
	file, err := result.Encode(n)
	if err != nil {
		t.Fatal(err)
	}
	for _, version := range []int{1, 2} {
		pack, err := Encode(Input{Config: activityConfig(t), IncludeCoverageDetail: true, Result: n, NightFile: file, Engine: "test", AdvancedLogging: true, DeathWindowMs: 10000, FormatVersion: version})
		if err != nil {
			t.Fatal(err)
		}
		var doc struct {
			FormatVersion int
			Players       []struct {
				Name           string
				ExcludedParts  []string
				UnrankedReason string
			}
		}
		if err := json.Unmarshal(pack.Parts[0].JSON, &doc); err != nil {
			t.Fatal(err)
		}
		if doc.FormatVersion != version {
			t.Fatal("format changed")
		}
		for _, s := range n.Scores {
			if len(s.Fights) == 0 {
				continue
			}
			name := ""
			for _, p := range n.Roster {
				if p.ID == s.PlayerID {
					name = p.Name
				}
			}
			found := false
			for _, p := range doc.Players {
				if p.Name != name {
					continue
				}
				found = true
				if !reflect.DeepEqual(p.ExcludedParts, []string{"utility"}) || p.UnrankedReason != s.UnrankedReason {
					t.Fatal("browse omitted score exclusions/reason")
				}
			}
			if !found {
				t.Fatal("missing player")
			}
		}
	}
}
