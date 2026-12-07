package model

// RoleMajority counts nonempty per-fight roles. Any boss participation selects
// boss votes only, even when all are unknown. With no boss rows, use all rows.
// Add only fights in which this player participated; a tied lead is unknown.
type RoleMajority struct {
	all, bosses map[string]int
	hasBoss     bool
}

func (m *RoleMajority) Add(boss bool, role string) {
	m.hasBoss = m.hasBoss || boss
	if role == "" {
		return
	}
	if m.all == nil {
		m.all, m.bosses = map[string]int{}, map[string]int{}
	}
	m.all[role]++
	if boss {
		m.bosses[role]++
	}
}

func (m RoleMajority) Role() string {
	counts := m.all
	if m.hasBoss {
		counts = m.bosses
	}
	role, most := "", 0
	for value, count := range counts {
		if count > most {
			role, most = value, count
		} else if count == most {
			role = ""
		}
	}
	return role
}
