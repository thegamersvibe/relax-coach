package compare

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// 1.9.12 r3: an officer-named player whose dps night has no rank because
// every candidate pull was form-unclear gets the exact all-unclear status;
// every other no-rank night keeps "no rank: N% measured".
func TestCompareNoRankFormUnclear(t *testing.T) {
	ns, roster, fights := fixture(6)
	na := model.Part{Name: "output", Evidence: model.Evidence{Text: model.OutputFormUnclear, Counts: map[string]int64{"druid_form_unclear": 1}}}
	ns[5].Rank, ns[5].Coverage, ns[5].UnrankedReason = model.Opt{}, 61, model.CorePartReason("output")
	ns[5].Fights[0].Parts = []model.Part{na}
	ns[4].Rank, ns[4].Coverage, ns[4].UnrankedReason = model.Opt{}, 61, model.CorePartReason("output")
	ns[4].Fights[0].Parts = []model.Part{{Name: "output", Evidence: model.Evidence{Text: "Measured values only; unavailable measures are excluded.", Counts: map[string]int64{}}}}
	got, err := Compare(ns, roster, config(t), OfficerFile{Version: 1, Top: []string{roster[5].Name, roster[4].Name}, Bottom: []string{roster[0].Name}}, model.RunRaid, fights)
	if err != nil {
		t.Fatal(err)
	}
	if got.Top[0].Status != "No rank: output couldn't be scored on any pull (form unclear)" || got.Top[0].Verdict != "" {
		t.Fatalf("all-unclear status %q verdict %q", got.Top[0].Status, got.Top[0].Verdict)
	}
	if got.Top[1].Status != "no rank: 61% measured" {
		t.Fatalf("other no-rank status %q", got.Top[1].Status)
	}
}
