package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"sort"
)

type metric struct {
	total     int64
	series    []int64
	abilities map[abilityKey]*ability
}
type abilityKey struct {
	id           int64
	name, source string
}
type ability struct {
	key                         abilityKey
	total, hits, crits, maximum int64
	over                        model.Opt
}
type playerTotals struct {
	player  any
	metrics [3]metric
	deaths  int
	active  any
	// Shield absorbs credited to this row as the shield's caster. Filled only
	// behind Input.IncludeAbsorbs; never part of healing or the raid series.
	absorbs absorbTotals
}
type absorbTotals struct {
	total     int64
	abilities map[abilityKey]*ability
}

var metricNames = []string{"damage", "healing", "damageTaken"}

func newPlayer(index any, buckets int) *playerTotals {
	p := &playerTotals{player: index}
	for k := range p.metrics {
		p.metrics[k] = metric{series: make([]int64, buckets), abilities: map[abilityKey]*ability{}}
	}
	return p
}
func spellName(e model.Event) string {
	if e.SpellID == 0 {
		return "Melee"
	}
	if e.SpellName != "" {
		return e.SpellName
	}
	return fmt.Sprintf("Spell %d", e.SpellID)
}
func add(row *playerTotals, k int, e model.Event, amount, at, raidMs, playerMs int64, raid [3][]int64) {
	m := &row.metrics[k]
	m.total += amount
	rb := min(int(at/raidMs), len(raid[k])-1)
	pb := min(int(at/playerMs), len(m.series)-1)
	raid[k][rb] += amount
	m.series[pb] += amount
	key := abilityKey{id: e.SpellID, name: spellName(e)}
	if k == 2 {
		key.source = e.Src.Name
		if key.source == "" {
			key.source = "Unknown"
		}
	}
	a := m.abilities[key]
	if a == nil {
		a = &ability{key: key, over: model.Some(0)}
		m.abilities[key] = a
	}
	a.total += amount
	a.hits++
	if e.Crit {
		a.crits++
	}
	a.maximum = max(a.maximum, amount)
	if k == 1 {
		if !e.Overheal.Present {
			a.over.Present = false
		}
		a.over.V += max(int64(0), e.Overheal.V)
	}
}

// addAbsorb credits one SPELL_ABSORBED line to the shield caster's row, keyed
// by the shield spell (ExtraSpellID), not the attacking spell. A line without
// a shield id and one with shield id 0 share one row: spellId 0, "Unknown".
// So does a shield id the reader's spellId range cannot hold (negative or
// above 2^53-1): the amount is still credited, the pack is never refused.
func addAbsorb(row *playerTotals, e model.Event, amount int64, names map[int64]string) {
	m := &row.absorbs
	if m.abilities == nil {
		m.abilities = map[abilityKey]*ability{}
	}
	m.total += amount
	key := abilityKey{name: "Unknown"}
	if e.ExtraSpellID.Present && e.ExtraSpellID.V > 0 && e.ExtraSpellID.V <= maxSafe {
		key.id = e.ExtraSpellID.V
		key.name = names[key.id]
		if key.name == "" {
			key.name = fmt.Sprintf("Spell %d", key.id)
		}
	}
	a := m.abilities[key]
	if a == nil {
		a = &ability{key: key}
		m.abilities[key] = a
	}
	a.total += amount
	a.hits++
	if e.Crit {
		a.crits++
	}
	a.maximum = max(a.maximum, amount)
}

// absorbAbilityRows uses the same ordering and top-20-plus-Other folding as the
// healing ability list. Every row carries kind "absorb".
func absorbAbilityRows(m absorbTotals) []any {
	ordered := []*ability{}
	for _, a := range m.abilities {
		ordered = append(ordered, a)
	}
	sortAbilities(ordered)
	const limit = 20
	if len(ordered) > limit {
		other := &ability{key: abilityKey{name: "Other"}}
		for _, a := range ordered[limit:] {
			other.total += a.total
			other.hits += a.hits
			other.crits += a.crits
			other.maximum = max(other.maximum, a.maximum)
		}
		ordered = append(ordered[:limit], other)
	}
	list := []any{}
	for i, a := range ordered {
		var id any = a.key.id
		if i == limit {
			id = nil
		}
		list = append(list, object{"spellId": id, "name": a.key.name, "total": a.total, "hits": a.hits, "crits": a.crits, "max": a.maximum, "kind": "absorb"})
	}
	return list
}
func sortAbilities(ordered []*ability) {
	sort.Slice(ordered, func(i, j int) bool {
		a, b := ordered[i], ordered[j]
		if a.total != b.total {
			return a.total > b.total
		}
		if a.key.id != b.key.id {
			return a.key.id < b.key.id
		}
		if a.key.name != b.key.name {
			return a.key.name < b.key.name
		}
		return a.key.source < b.key.source
	})
}
func playerObject(p *playerTotals) object {
	series, abilities := object{}, object{}
	row := object{"player": p.player, "deaths": p.deaths, "activeMs": p.active, "series": series, "abilities": abilities}
	over := model.Some(0)
	for k, name := range metricNames {
		m := p.metrics[k]
		row[name] = m.total
		pairs := []any{}
		for i, n := range m.series {
			if n != 0 {
				pairs = append(pairs, i, n)
			}
		}
		series[name] = pairs
		ordered := []*ability{}
		for _, a := range m.abilities {
			ordered = append(ordered, a)
			if k == 1 {
				over.V += a.over.V
				over.Present = over.Present && a.over.Present
			}
		}
		sortAbilities(ordered)
		limit := 20
		if k == 2 {
			limit = 10
		}
		if len(ordered) > limit {
			other := &ability{key: abilityKey{name: "Other", source: "Other"}, over: model.Some(0)}
			for _, a := range ordered[limit:] {
				other.total += a.total
				other.hits += a.hits
				other.crits += a.crits
				other.maximum = max(other.maximum, a.maximum)
				other.over.V += a.over.V
				other.over.Present = other.over.Present && a.over.Present
			}
			ordered = append(ordered[:limit], other)
		}
		list := []any{}
		for i, a := range ordered {
			var id any = a.key.id
			if i == limit {
				id = nil
			}
			entry := object{"spellId": id, "name": a.key.name, "total": a.total, "hits": a.hits, "crits": a.crits, "max": a.maximum}
			if k == 1 {
				entry["overheal"] = optional(a.over)
			}
			if k == 2 {
				entry["source"] = a.key.source
			}
			list = append(list, entry)
		}
		abilities[name] = list
	}
	row["overheal"] = optional(over)
	return row
}
func optional(v model.Opt) any {
	if !v.Present {
		return nil
	}
	return v.V
}
func ints(values []int64) []any {
	out := make([]any, len(values))
	for i, n := range values {
		out[i] = n
	}
	return out
}
