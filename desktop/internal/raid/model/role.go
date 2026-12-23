package model

// AbsorbedSwingCopies identifies SWING_MISSED ABSORB rows paired with a
// zero-damage landed roll. Keep the landed row (it carries hit flags).
// Only pair equal positive amounts on the same units within one clock tick,
// one-to-one. Neither a spell absorb nor a partial block proves a copy.
func AbsorbedSwingCopies(events []Event, skip map[int]bool) map[int]bool {
	type key struct {
		src, dst   string
		amount, ms int64
	}
	var landed map[key]int
	for i := range events {
		e := &events[i]
		if e.Kind != Damage || e.Stream != SwingLanded || e.Amount != Some(0) || !e.Absorbed.Present || e.Absorbed.V <= 0 || skip[i] {
			continue
		}
		if landed == nil {
			landed = map[key]int{}
		}
		landed[key{e.Src.ID, e.Dst.ID, e.Absorbed.V, e.TimeMs}]++
	}
	if len(landed) == 0 {
		return nil
	}
	copies := map[int]bool{}
	for i := range events {
		e := &events[i]
		if e.Kind != Missed || e.Sub != SubSwingMissed || e.MissType != "ABSORB" || !e.Absorbed.Present || e.Absorbed.V <= 0 || skip[i] {
			continue
		}
		for _, ms := range [...]int64{e.TimeMs, e.TimeMs - 1, e.TimeMs + 1} {
			k := key{e.Src.ID, e.Dst.ID, e.Absorbed.V, ms}
			if landed[k] > 0 {
				landed[k]--
				copies[i] = true
				break
			}
		}
	}
	return copies
}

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
