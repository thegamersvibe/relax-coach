package raidworker

import (
	"encoding/json"
	"regexp"
	"strconv"
	"testing"
)

var (
	d20WhyLoss  = regexp.MustCompile(`(?:^|: )(Output|Activity|Mechanics|Preparation|Utility|Managing mana)\b[^(]*\(−([0-9]+\.[0-9])(?: weighted points)?\)`)
	d20NextLoss = regexp.MustCompile(`\(−([0-9]+\.[0-9]) points\)(?:$|\. For example: )`)
)

// cardOneBasis (COMPILED D20, REVIEW-A10 finding 1) returns every way a card
// breaks the one-basis rule: the Why and Next losses must be sorted largest
// first, and every Next line must carry one number. Those are the night
// points of one mistake, not their part's loss.
func cardOneBasis(explain json.RawMessage) []string {
	var card struct{ Why, Next []string }
	if err := json.Unmarshal(explain, &card); err != nil {
		return []string{"unreadable explain: " + err.Error()}
	}
	var bad []string
	last := -1.0
	for _, l := range card.Why {
		m := d20WhyLoss.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		v, _ := strconv.ParseFloat(m[2], 64)
		if last >= 0 && v > last {
			bad = append(bad, "Why not sorted largest first at: "+l)
		}
		last = v
	}
	last = -1.0
	for _, l := range card.Next {
		m := d20NextLoss.FindStringSubmatch(l)
		if m == nil {
			bad = append(bad, "Next without a readable number: "+l)
			continue
		}
		// COMPILED D22b: Next is largest first too.
		if v, _ := strconv.ParseFloat(m[1], 64); last >= 0 && v > last {
			bad = append(bad, "Next not sorted largest first at: "+l)
		} else {
			last = v
		}
	}
	return bad
}

// The check reads the number of a line that goes on with an example, and
// finds a wrong one there (PR 271 review).
func TestCardOneBasisReadsLinesWithAnExample(t *testing.T) {
	const enchant = "Before the first pull, enchant back (−2.0 points)"
	for _, x := range []struct {
		name, line, wrong string
	}{
		{"carrier splash", "Keep carrier splash off the raid: 2 carrier splash hits (−1.5 points). For example: Training Tower.", "Keep carrier splash off the raid: 2 carrier splash hits (−7.5 points). For example: Training Tower."},
		{"aggro", "Stay off the boss's threat: 2 aggro episodes (−1.5 points). For example: Training Tower.", "Stay off the boss's threat: 2 aggro episodes (−7.5 points). For example: Training Tower."},
		{"mana", "Use a mana recovery if available when you run dry (−1.5 points). For example: on Training Tower you spent 41 s dry with one off cooldown.", "Use a mana recovery if available when you run dry (−7.5 points). For example: on Training Tower you spent 41 s dry with one off cooldown."},
		{"at the end", "Move out of Boiling Water: 2 hits (−1.5 points)", "Move out of Boiling Water: 2 hits (−7.5 points)"},
		{"no number", "Move out of Boiling Water: 2 hits (−1.5 points)", "Move out of Boiling Water: 2 hits"},
	} {
		t.Run(x.name, func(t *testing.T) {
			card := func(line string) []string {
				b, err := json.Marshal(map[string][]string{"why": {}, "next": {enchant, line}})
				if err != nil {
					t.Fatal(err)
				}
				return cardOneBasis(b)
			}
			if bad := card(x.line); len(bad) != 0 {
				t.Errorf("a right card: %q", bad)
			}
			if bad := card(x.wrong); len(bad) != 1 {
				t.Errorf("%q: found %q, want one finding", x.wrong, bad)
			}
		})
	}
}
