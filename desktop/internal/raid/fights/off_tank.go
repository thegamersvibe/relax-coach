package fights

import (
	"cmp"
	"slices"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// tankMarks is the live tank-marker state of a boss pull's players (1.9.11
// R2): a stance marker seeded from COMBATANT_INFO and moved by aura
// applied/removed on the player, or a span of his bear time.
type tankMarks struct {
	f      model.Fight
	p      Params
	stance map[string]bool
	bear   map[string][][2]int64
}

func newTankMarks(f model.Fight, p Params) *tankMarks {
	m := &tankMarks{f: f, p: p, stance: map[string]bool{}, bear: map[string][][2]int64{}}
	if !f.Boss {
		return m
	}
	for _, c := range f.Combatants {
		for _, a := range c.Auras {
			if slices.Contains(p.TankStanceMarkers, a.SpellID) {
				m.stance[c.PlayerID] = true
			}
		}
	}
	return m
}

func (m *tankMarks) update(e model.Event) {
	if (e.Kind == model.AuraApplied || e.Kind == model.AuraRemoved) && slices.Contains(m.p.TankStanceMarkers, e.SpellID) {
		m.stance[e.Dst.ID] = e.Kind == model.AuraApplied
	}
}

func (m *tankMarks) at(id string, t int64) bool {
	if m.stance[id] {
		return true
	}
	if m.p.BearSpans == nil {
		return false
	}
	spans, ok := m.bear[id]
	if !ok {
		spans = m.p.BearSpans(m.f, id)
		m.bear[id] = spans
	}
	for _, s := range spans {
		if s[0] <= t && t < s[1] {
			return true
		}
	}
	return false
}

// setUpTanks lists a boss pull's players who are set up as a tank (scoring
// 1.14.0): tank talents, or known talents of a tank-capable spec with a tank
// stance, bear form or Righteous Fury for at least 80% of the pull up to his
// first death. A player whose talents are not in the log stays on the older
// rules. The values are false: markOffTanks sets the ones it makes a tank.
func setUpTanks(f model.Fight, p Params) map[string]bool {
	out := map[string]bool{}
	if !f.Boss {
		return out
	}
	for _, a := range f.Players {
		spec := ""
		if p.SpecFor != nil {
			spec = p.SpecFor(f, a.ID)
		}
		if spec != "" && slices.Contains(p.PrimaryTankSpecs, spec) {
			out[a.ID] = false
			continue
		}
		if !slices.Contains(p.TankCapableSpecs, spec) { // unknown talents: today's rules decide
			continue
		}
		if on, all := markedTime(f, p, a.ID); all > 0 && 100*on >= setUpPercent*all {
			out[a.ID] = false
		}
	}
	return out
}

// setUpPercent: in the raids this was set on, players who tanked had a tank
// marker for 84% or more of a pull, the nearest one who did not had 52%.
const setUpPercent = 80

// markedTime is how long player id was under a tank marker, and the time that
// could have been: the pull up to his first death.
func markedTime(f model.Fight, p Params, id string) (on, all int64) {
	end := f.StartMs + max(int64(0), f.DurationMs.V)
	m := newTankMarks(f, p)
	var spans [][2]int64
	since := f.StartMs
	for _, e := range f.Events {
		if e.TimeMs >= end {
			break
		}
		if e.IsDeath() && e.Dst.ID == id && e.TimeMs >= f.StartMs {
			end = e.TimeMs
			break
		}
		was := m.stance[id]
		m.update(e)
		if now := m.stance[id]; now != was {
			if was {
				spans = append(spans, [2]int64{since, e.TimeMs})
			}
			since = e.TimeMs
		}
	}
	if m.stance[id] {
		spans = append(spans, [2]int64{since, end})
	}
	if p.BearSpans != nil {
		spans = append(spans, p.BearSpans(f, id)...)
	}
	slices.SortFunc(spans, func(a, b [2]int64) int { return cmp.Compare(a[0], b[0]) })
	at := f.StartMs
	for _, s := range spans {
		from, to := max(s[0], at), min(s[1], end)
		if to > from {
			on, at = on+to-from, to
		}
	}
	return on, end - f.StartMs
}

// canTank is the tank-capable gate of the boss rule: a known spec must be tank
// capable; an unknown spec needs a tank-capable class.
func canTank(f model.Fight, id string, p Params) bool {
	if p.SpecFor != nil {
		if spec := p.SpecFor(f, id); spec != "" {
			return slices.Contains(p.TankCapableSpecs, spec) || slices.Contains(p.PrimaryTankSpecs, spec)
		}
	}
	return slices.Contains(p.TankCapableClasses, f.Classes[id])
}

// markOffTanks settles a raid boss pull's tanks who held no boss, once roles
// and classes are final. A dps-role player set up as a tank becomes a tank
// (scoring 1.14.0); healers and the boss's tanks stay what they are. Then the
// add tanks (1.9.11 R2): a dps-role or set-up player whose add melee taken
// under a tank marker is at least TankMinMeleeDamageShare of all the pull's
// add melee, or a set-up player with that share of the add swings. It edits
// f.Roles and f.OffTanks in place and may run twice.
func markOffTanks(f model.Fight, d Detail, p Params) {
	if f.OffTanks == nil {
		return
	}
	clear(f.OffTanks)
	if !f.Boss {
		return
	}
	for id := range d.setUp {
		if f.Roles[id] == "dps" {
			f.Roles[id] = "tank"
			d.setUp[id] = true
		}
		if d.setUp[id] && d.addSwingTotal > 0 && float64(d.addSwings[id])/float64(d.addSwingTotal) >= p.TankMinMeleeDamageShare {
			f.OffTanks[id] = true
		}
	}
	if d.addTotal <= 0 {
		return
	}
	for id, n := range d.addMelee {
		if f.Roles[id] != "dps" && !d.setUp[id] || n <= 0 || float64(n)/float64(d.addTotal) < p.TankMinMeleeDamageShare {
			continue
		}
		if canTank(f, id, p) {
			f.OffTanks[id] = true
		}
	}
}
