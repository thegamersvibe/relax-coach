package raidworker

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
)

var (
	d20WhyLoss  = regexp.MustCompile(`(?:^|: )(Output|Activity|Mechanics|Preparation|Utility|Managing mana)\b[^(]*\(−([0-9]+\.[0-9])(?: weighted points)?\)`)
	d20NextLoss = regexp.MustCompile(`\(−([0-9]+\.[0-9]) points\)$|overall gap: ([0-9]+\.[0-9]) weighted points`)
)

// cardOneBasis (COMPILED D20, REVIEW-A10 finding 1) returns every way a card
// breaks the one-basis rule: mana named in both Why and Next must carry the
// same number, and the Why and Next losses must be sorted largest first. The
// other fixes carry the night points of one mistake, not their part's loss.
func cardOneBasis(explain json.RawMessage) []string {
	var card struct{ Why, Next []string }
	if err := json.Unmarshal(explain, &card); err != nil {
		return []string{"unreadable explain: " + err.Error()}
	}
	var bad []string
	why := map[string]string{}
	last := -1.0
	for _, l := range card.Why {
		m := d20WhyLoss.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		part := strings.TrimPrefix(m[1], "Managing ")
		why[strings.ToLower(part)] = m[2]
		v, _ := strconv.ParseFloat(m[2], 64)
		if last >= 0 && v > last {
			bad = append(bad, "Why not sorted largest first at: "+l)
		}
		last = v
	}
	last = -1.0
	for _, l := range card.Next {
		for _, m := range d20NextLoss.FindAllStringSubmatch(l, -1) {
			mana := m[2] != ""
			if mana {
				m[1] = m[2]
			}
			// COMPILED D22b: Next is largest first too.
			if v, _ := strconv.ParseFloat(m[1], 64); last >= 0 && v > last {
				bad = append(bad, "Next not sorted largest first at: "+l)
			} else {
				last = v
			}
			if w, ok := why["mana"]; mana && ok && w != m[1] {
				bad = append(bad, "Mana: Why −"+w+", Next −"+m[1])
			}
		}
	}
	return bad
}
