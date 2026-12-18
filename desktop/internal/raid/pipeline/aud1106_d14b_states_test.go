package pipeline

import (
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// COMPILED D14b (REVIEW-A10 finding 2): one state, one word, on every role.
// A dropped dps or tank Utility is stored as notCounted, and a part that is
// not built reads "not scored for you tonight", never "measures were built".
func TestD14bOneStateOneWord(t *testing.T) {
	for _, role := range []string{"dps", "tank", "healer"} {
		in := dpsInput(t)
		fs := &in.Night.Fights[0]
		fs.Role = role
		fs.Parts[3] = model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("utility_not_counted.lowered", 1)}}
		fights := []model.Fight{in.Fights[fs.FightID]}
		summary, err := score.NightRoleParts(in.RunKind, fights, in.Night, in.Config)
		if err != nil {
			t.Fatal(err)
		}
		b, err := nightBreakdown(fights, in.Night, summary, in.Config)
		if err != nil {
			t.Fatal(err)
		}
		state := ""
		for _, p := range b.Parts {
			if p.Part == "utility" {
				state = p.State
			}
		}
		if state != "notCounted" {
			t.Errorf("%s: dropped Utility stored as %q, want notCounted", role, state)
		}
	}

	in := dpsInput(t)
	delete(in.Summary.Parts, "preparation")
	in.Summary.ExcludedParts = append(in.Summary.ExcludedParts, "preparation")
	why, next := raiderCard(nil, in)
	all := strings.Join(append(append([]string{}, why...), next...), "\n")
	if !strings.Contains(all, "Preparation: not scored for you tonight. It cost you 0 points.") {
		t.Errorf("notBuilt sentence missing:\n%s", all)
	}
	if strings.Contains(all, "measures were built") || strings.Contains(all, "was excluded") {
		t.Errorf("internal wording on the card:\n%s", all)
	}
}
