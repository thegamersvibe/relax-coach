package fights

import (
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

// markOffTanks settles a raid boss pull's off-tanks once roles and classes
// are final (1.9.11 R2): a dps-role player whose add melee taken under a tank
// marker is at least TankMinMeleeDamageShare of all the pull's add melee,
// through the same tank-capable gate as the boss rule (a known spec must be
// tank capable; an unknown spec needs a tank-capable class). Healers and the
// boss's tanks never are. It edits f.OffTanks in place.
func markOffTanks(f model.Fight, d Detail, p Params) {
	if f.OffTanks == nil {
		return
	}
	clear(f.OffTanks)
	if !f.Boss || d.addTotal <= 0 {
		return
	}
	for id, n := range d.addMelee {
		if f.Roles[id] != "dps" || n <= 0 || float64(n)/float64(d.addTotal) < p.TankMinMeleeDamageShare {
			continue
		}
		spec := ""
		if p.SpecFor != nil {
			spec = p.SpecFor(f, id)
		}
		if spec != "" && !slices.Contains(p.TankCapableSpecs, spec) || spec == "" && !slices.Contains(p.TankCapableClasses, f.Classes[id]) {
			continue
		}
		f.OffTanks[id] = true
	}
}
