package browse

// majorityRole projects only published per-fight roles. Boss participation takes
// precedence even when every boss role is unknown; unknown is not a role vote.
// With no boss row for this player, use all their fights. A tied lead is unknown.
func majorityRole(p publishedPlayer, fights []publishedFight) any {
	all, bosses := map[string]int{}, map[string]int{}
	hasBoss := false
	for _, f := range fights {
		row, present := p.Fights[f.ID]
		if !present {
			continue
		}
		hasBoss = hasBoss || f.Type == "boss"
		if row.Role == nil {
			continue
		}
		all[*row.Role]++
		if f.Type == "boss" {
			bosses[*row.Role]++
		}
	}
	counts := all
	if hasBoss {
		counts = bosses
	}
	var role any
	most := 0
	for value, count := range counts {
		if count > most {
			role, most = value, count
		} else if count == most {
			role = nil
		}
	}
	return role
}
