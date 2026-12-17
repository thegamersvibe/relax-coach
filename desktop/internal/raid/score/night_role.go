package score

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// MajorityNightRole chooses the role held in the most boss fights, using total
// fight count only to break a boss-count tie. With no bosses, total count alone
// decides. An unresolved positive tie returns no role and varies=true. Counts
// are not score-, coverage-, outcome- or duration-weighted; inputs are read only.
func MajorityNightRole(bossCounts, allCounts map[string]int) (role string, varies bool) {
	bestBoss, bestAll := 0, 0
	for _, candidate := range []string{"dps", "healer", "tank"} {
		bosses, all := bossCounts[candidate], allCounts[candidate]
		if all <= 0 {
			continue
		}
		if bosses > bestBoss || bosses == bestBoss && all > bestAll {
			role, varies, bestBoss, bestAll = candidate, false, bosses, all
		} else if bosses == bestBoss && all == bestAll {
			varies = true
		}
	}
	if varies {
		role = ""
	}
	return
}

// electNightRole is the one night-role election, shared by the night score
// and the officer page: it counts the player's fight rows by role, boss fights
// separately, and applies MajorityNightRole. Only rows in the night score
// (counts: the Kills only filter) vote; a player with none left (no kill
// counted, so no score) keeps the election over all his rows, for display.
func electNightRole(rows []model.FightScore, boss, counts func(fightID string) bool) (role string, varies bool) {
	voting := make([]model.FightScore, 0, len(rows))
	for _, fs := range rows {
		if counts(fs.FightID) {
			voting = append(voting, fs)
		}
	}
	if len(voting) == 0 {
		voting = rows
	}
	bossCounts, allCounts := map[string]int{}, map[string]int{}
	for _, fs := range voting {
		allCounts[fs.Role]++
		if boss(fs.FightID) {
			bossCounts[fs.Role]++
		}
	}
	return MajorityNightRole(bossCounts, allCounts)
}
