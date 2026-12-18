package result

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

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
