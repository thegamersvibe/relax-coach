package compare

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The officer comparison reports the counted pull's form, not the wipe's.
func TestA09CompareCountedForm(t *testing.T) {
	ns, roster, fights := fixture(6)
	n := &ns[5]
	n.Rank = model.Opt{}
	n.UnrankedReason = model.CorePartReason("output")
	n.Fights[0].Parts = []model.Part{{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear}}}
	n.Fights = append(n.Fights, model.FightScore{FightID: "wipe", Parts: []model.Part{{Name: "output", Evidence: model.Evidence{Text: "Other"}}}})
	n.MetadataSkipped = map[string]bool{"wipe": true}
	got, err := Compare(ns, roster, config(t), OfficerFile{Version: 1, Top: []string{roster[5].Name}, Bottom: []string{roster[0].Name}}, model.RunRaid, fights)
	if err != nil || len(got.Top) != 1 || got.Top[0].Status != model.NoRankFormUnclear {
		t.Fatalf("%v %v", got.Top, err)
	}
}
