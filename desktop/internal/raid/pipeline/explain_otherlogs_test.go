package pipeline

import (
	"regexp"
	"testing"
)

// Other-logs audit (40 real lines): pooled damage measured over boss pulls,
// adds included, was called "boss damage", and activity references used a
// different weighting from the player's own percentage. No rendered line
// carries either claim: a part's pooled comparison is not rendered.
var mislabelled = regexp.MustCompile(`boss damage|active \d+(\.\d)?%|role median of \d`)

func TestOtherLogsNoBossDamageOrActivityClaimRendered(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, next := ExplainPlayer(in)
		for _, l := range append(why, next...) {
			if mislabelled.MatchString(l) {
				t.Errorf("%s: rendered line %q", name, l)
			}
		}
	}
}
