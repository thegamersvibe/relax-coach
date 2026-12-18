package result

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// The file keeps wipe detail, but its no-rank cause and exclusions come
// from kills alone.
func TestA09EncodedCountedForm(t *testing.T) {
	in := naNight(map[string]int64{"druid_form_bear_ms": 2000, "druid_form_cat_ms": 3000, "druid_form_unknown_ms": 55000, "druid_form_unclear": 1})
	in.IncludeCoverageDetail, in.IncludePartReasons = true, true
	f := in.Fights[0]
	f.ID = strings.Repeat("b", 64)
	f.StartMs += 120000
	f.EndMs += 120000
	f.Success = model.Some(0)
	in.Fights = append(in.Fights, f)
	n := &in.Scores[0]
	fs := n.Fights[0]
	fs.FightID = f.ID
	fs.Parts = []model.Part{fs.Parts[0], {Name: "output", Evidence: model.Evidence{Text: "Other"}}, {Name: "utility", NotBuilt: true}}
	n.Fights = append(n.Fights, fs)
	n.MetadataSkipped = map[string]bool{f.ID: true}
	file, err := Encode(in)
	doc := decodeFile(t, file, err)
	p := obj(obj(doc["players"])[in.Roster[0].Name])
	night := obj(p["night"])
	if night["noRankCause"] != "form_unclear" || p["excludedParts"] != nil || obj(obj(p["fights"])[f.ID])["excludedParts"] == nil {
		t.Fatal(p)
	}
}

// The site gets a night exclusion only when the night has no value. A
// single fight still publishes its own independent exclusion.
func TestA09EncodedExclusions(t *testing.T) {
	in := example()
	in.IncludeCoverageDetail = true
	f := in.Fights[0]
	f.ID = strings.Repeat("a", 64)
	f.StartMs += 120000
	f.EndMs += 120000
	in.Fights = append(in.Fights, f)
	n := &in.Scores[0]
	n.Fights[0].Parts[1].NotBuilt = true
	fs := n.Fights[0]
	fs.FightID = f.ID
	fs.Parts = []model.Part{{Name: "utility", Coverage: 100, Tenths: model.Some(1000), Evidence: model.Evidence{Text: "Measured.", Counts: map[string]int64{}}}}
	n.Fights = append(n.Fights, fs)
	file, err := Encode(in)
	doc := decodeFile(t, file, err)
	p := obj(obj(doc["players"])[in.Roster[0].Name])
	fights := obj(p["fights"])
	if obj(fights[n.Fights[0].FightID])["excludedParts"] == nil || obj(fights[f.ID])["excludedParts"] != nil {
		t.Fatal("fight exclusions lost")
	}
	if p["excludedParts"] != nil {
		t.Errorf("night hides a measurement: %v", p["excludedParts"])
	}
}
