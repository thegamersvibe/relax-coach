package pipeline

import (
	"regexp"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// COMPILED D14 (REVIEW-A06 REQUIRED-2): Utility can only add points for every
// role, so the card says so for every role and never shows it as a loss.
func TestD14UtilityCanOnlyHelpEveryRole(t *testing.T) {
	const notCounted = "Utility didn't count: it would have lowered your score. It can only help."
	for _, role := range []string{"dps", "tank", "healer"} {
		// The 16 Dec fight-21 shape: a DPS's Utility was built, then dropped
		// because it would have lowered the score.
		in := dpsInput(t)
		in.Summary.Role = role
		in.Night.Fights[0].Role = role
		in.Night.Fights[0].Parts[3] = model.Part{Name: "utility", NotBuilt: true, Evidence: model.Evidence{Counts: counts("utility_not_counted.lowered", 1)}}
		why, next := raiderCard(nil, in)
		all := strings.Join(append(append([]string{}, why...), next...), "\n")
		if !strings.Contains(all, notCounted) {
			t.Errorf("%s: dropped Utility not explained as can-only-help:\n%s", role, all)
		}
		if strings.Contains(all, "Utility: not measured") {
			t.Errorf("%s: dropped Utility called not measured:\n%s", role, all)
		}

		// A kept Utility below 100 must never print as a loss.
		in = dpsInput(t)
		in.Summary.Role = role
		in.Night.Fights[0].Role = role
		in.Night.Fights[0].Parts[3] = part("utility", 913, counts("dispels_done", 1))
		in.Summary.Parts["utility"] = rat(913)
		in.Summary.ExcludedParts = nil
		why, next = raiderCard(nil, in)
		seen := false
		for _, line := range append(why, next...) {
			// A10 prefixes a one-pull card's loss lines with "Pull N: " (COMPILED D14c).
			if d14PartLine("Utility").MatchString(line) && strings.Contains(line, "weighted points") {
				t.Errorf("%s: Utility shown as a loss: %q", role, line)
			}
			seen = seen || d14PartLine("Output").MatchString(line)
		}
		if !seen {
			t.Errorf("%s: control: the matcher sees no Output loss line: %q", role, why)
		}
	}
}

// d14PartLine matches a card line about part, with or without A10's "Pull N: " prefix.
func d14PartLine(part string) *regexp.Regexp {
	return regexp.MustCompile(`^(Pull [0-9]+: )?` + regexp.QuoteMeta(part) + ` `)
}
