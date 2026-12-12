package pipeline

import (
	"regexp"
	"strings"
	"testing"
)

// Ruling on factcheck2 at dc1d172: a pooled night diagnostic is not an
// explanation. A part's Why line is a per-pull fact (pull number, measured
// value, the same reference, the points that pull lost) or nothing; the
// part's number stays in the night parts table.
var (
	partWhy    = regexp.MustCompile(`^(Output|Activity|Mechanics|Preparation|Utility) \d`)
	perPullWhy = regexp.MustCompile(`^Pull \d+ \((kill|wipe)\): .*\d.* against .*\d.*, −\d+\.\d$`)
	activityAt = regexp.MustCompile(`active \d+(\.\d)?%`)
)

func TestRulingNoWhyLineIsANightDiagnostic(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, _ := ExplainPlayer(in)
		for _, l := range why {
			if strings.Contains(l, "Night diagnostic") || strings.Contains(l, "pooled over") {
				t.Errorf("%s: night diagnostic as a Why line: %q", name, l)
			}
			if partWhy.MatchString(l) {
				t.Errorf("%s: part line without a per-pull fact: %q", name, l)
			}
		}
	}
}

func TestRulingPerPullLinesCarryPullValueReferencePoints(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, _ := ExplainPlayer(in)
		for _, l := range why {
			if strings.HasPrefix(l, "Pull ") && !perPullWhy.MatchString(l) {
				t.Errorf("%s: per-pull line lacks pull, value, reference or points: %q", name, l)
			}
		}
	}
}

// The score's activity window is the time alive in the pull. An activity
// share is rendered only with that window named.
func TestRulingActivityUsesTheScoresWindow(t *testing.T) {
	for name, in := range explainVariants(t) {
		why, next := ExplainPlayer(in)
		for _, l := range append(why, next...) {
			if activityAt.MatchString(l) && !strings.Contains(l, "of the time alive in the pull") {
				t.Errorf("%s: activity share without the score's window: %q", name, l)
			}
		}
	}
}
