package pipeline

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// d30aUtilityScoped is the card COMPILED D30a names, after AST1106S's
// regression sketch (RESULT-AST1106S.md:310-311): the kill's Utility was
// measured and dropped because it would have lowered the score, the wipe's
// had too few opportunities to be compared at all.
const d30aUtilityScoped = "On the pulls where Utility could be scored, it would have lowered your score, so it didn't count. It can only help."

func TestD30aUtilitySentenceClaimsOnlyScoredPulls(t *testing.T) {
	in := dpsInput(t)
	in.Night.Fights[0].Parts[3] = model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("utility_not_counted.lowered", 1, "dispels_done", 2)}}
	wipe := explainFight("f2", false)
	in.Fights["f2"] = wipe
	fs2 := in.Night.Fights[0]
	fs2.FightID = "f2"
	fs2.Parts = append([]model.Part(nil), fs2.Parts...)
	fs2.Parts[3] = model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("dispels_done", 1)}} // under-sample: never compared
	in.Night.Fights = append(in.Night.Fights, fs2)
	why, next := raiderCard(nil, in)
	all := strings.Join(append(append([]string{}, why...), next...), "\n")
	if strings.Contains(all, "Utility didn't count: it would have lowered your score.") {
		t.Errorf("blames every pull on lowering:\n%s", all)
	}
	if !strings.Contains(all, d30aUtilityScoped) {
		t.Errorf("want %q:\n%s", d30aUtilityScoped, all)
	}
}
