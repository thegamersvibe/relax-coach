package browse

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// majorityRole uses the same boss-majority policy as fight role projection.
func majorityRole(p publishedPlayer, fights []publishedFight) any {
	var votes model.RoleMajority
	for _, f := range fights {
		row, present := p.Fights[f.ID]
		if !present {
			continue
		}
		role := ""
		if row.Role != nil {
			role = *row.Role
		}
		votes.Add(f.Type == "boss", role)
	}
	if role := votes.Role(); role != "" {
		return role
	}
	return nil
}
