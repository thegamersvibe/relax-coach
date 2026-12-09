package browse

import (
	"fmt"
	"sort"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Auras is the read-only Buffs extra writer; its zero value has no lists and
// no pull id set (pull, with each id's fallback name, is fixed by NewAuras).
// Register it on the caller-owned browse.Registry; it never feeds the score.
type Auras struct {
	consumables, raidBuffs []AuraSpell
	pull                   map[int64]string
}

func (Auras) Kind() string { return "auras" }
func (w Auras) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	return writeStreamed(w, night, fights)
}

// Begin streams one object per fight; auras carry no cross-fight state.
func (w Auras) Begin(night Night) FightStream { return auraStream{w, night} }

type auraStream struct {
	w     Auras
	night Night
}

func (s auraStream) Fight(f model.Fight) ([]ExtraObject, error) {
	v, lean, err := s.w.fight(s.night, f)
	if err != nil {
		return nil, err
	}
	return []ExtraObject{{FightID: f.ID, Seq: 0, Value: v, Lean: lean}}, nil
}
func (auraStream) Finish() ([]ExtraObject, error) { return nil, nil }

type auraKey struct {
	id   int64
	kind string
}
type auraSpan struct{ from, to int64 }
type auraSource struct {
	seen, on bool
	from     int64
}
type auraTrack struct {
	sources      map[string]*auraSource
	spans        []auraSpan
	applications int
	maxStacks    int64
	openAtStart  bool
}

func (a *auraTrack) source(caster string) *auraSource {
	if a.sources == nil {
		a.sources = map[string]*auraSource{}
	}
	s := a.sources[caster]
	if s == nil {
		s = &auraSource{}
		a.sources[caster] = s
	}
	return s
}

// snapshot records a COMBATANT_INFO pull aura: present from the snapshot on,
// with its logged stacks, without counting a new application.
func (a *auraTrack) snapshot(caster string, at, stacks int64) {
	s := a.source(caster)
	if !s.seen {
		a.openAtStart = true
	}
	s.seen = true
	a.maxStacks = max(a.maxStacks, 1, stacks)
	if !s.on {
		s.on = true
		s.from = at
	}
}

func (a *auraTrack) observe(e model.Event, at int64) {
	s := a.source(e.Src.ID)
	// Refresh and dose also prove pre-existing presence; a removal without an
	// earlier application proves presence from the observed window's start.
	if !s.seen && e.Kind != model.AuraApplied {
		s.on = true
		s.from = 0
		a.openAtStart = true
	}
	s.seen = true
	a.maxStacks = max(a.maxStacks, 1, e.Amount.V)
	switch e.Kind {
	case model.AuraApplied:
		a.applications++
		if !s.on {
			s.on = true
			s.from = at
		}
	case model.AuraRefresh, model.AuraDose:
		if e.Kind == model.AuraDose && e.Amount.Present && e.Amount.V == 0 {
			a.close(s, at)
		} else if !s.on {
			s.on = true
			s.from = at
		}
	case model.AuraRemoved, model.AuraBroken:
		a.close(s, at)
	}
}
func (a *auraTrack) close(s *auraSource, at int64) {
	if s.on && at > s.from {
		a.spans = append(a.spans, auraSpan{s.from, at})
	}
	s.on = false
}
func (a *auraTrack) finish(duration int64, spell int) object {
	for _, s := range a.sources {
		a.close(s, duration)
	}
	sort.Slice(a.spans, func(i, j int) bool {
		if a.spans[i].from != a.spans[j].from {
			return a.spans[i].from < a.spans[j].from
		}
		return a.spans[i].to < a.spans[j].to
	})
	merged := []auraSpan{}
	for _, s := range a.spans {
		if len(merged) > 0 && s.from <= merged[len(merged)-1].to {
			merged[len(merged)-1].to = max(merged[len(merged)-1].to, s.to)
		} else {
			merged = append(merged, s)
		}
	}
	var uptime int64
	pairs := []any{}
	for _, s := range merged {
		uptime += s.to - s.from
		pairs = append(pairs, s.from, s.to)
	}
	return object{"spell": spell, "uptimeMs": uptime, "applications": a.applications, "maxStacks": a.maxStacks, "openAtStart": a.openAtStart, "intervals": pairs}
}

// Combat-log unit flag fields (type, control, reaction) read by the enemy
// side decision.
const (
	unitTypeMask         = 0xfc00
	unitTypeNPC          = 0x0800
	unitControlMask      = 0x0300
	unitControlNPC       = 0x0200
	unitReactionMask     = 0x00f0
	unitReactionHostile  = 0x0040
	unitReactionFriendly = 0x0010
)

// hostileNPC reports positive enemy evidence for a unit: NPC type and no
// other type bit (pet, guardian, object), NPC control and not player control,
// and hostile reaction. TYPE_NPC alone says what the unit is, not who
// controls it.
func hostileNPC(flags uint32) bool {
	return flags&unitTypeMask == unitTypeNPC && flags&unitControlMask == unitControlNPC && flags&unitReactionMask == unitReactionHostile
}

func auraKind(k model.Kind) bool {
	return k == model.AuraApplied || k == model.AuraRemoved || k == model.AuraRefresh || k == model.AuraDose || k == model.AuraBroken
}

// fight writes one fight's object. lean, when not nil, is the object without
// its snapshot-only rows (pullRow): exactly what 1.9.5 wrote for the fight.
func (w Auras) fight(n Night, f model.Fight) (v, lean object, err error) {
	if !fightIDPattern.MatchString(f.ID) || f.StartMs < -maxSafe || f.EndMs > maxSafe || f.EndMs < f.StartMs {
		return nil, nil, fmt.Errorf("auras: invalid fight bounds")
	}
	index := map[string]int{}
	for i, p := range n.Players {
		if p.ID == "" {
			return nil, nil, fmt.Errorf("auras: missing player identity")
		}
		if _, ok := index[p.ID]; ok {
			return nil, nil, fmt.Errorf("auras: duplicate player")
		}
		index[p.ID] = i
	}
	members := map[string]bool{}
	for _, p := range f.Players {
		if _, ok := index[p.ID]; !ok || members[p.ID] {
			return nil, nil, fmt.Errorf("auras: invalid fight roster")
		}
		members[p.ID] = true
	}
	// Duration is server metadata, never the observed clock extent. Only retained
	// events establish the span; an unobserved EndMs cannot extend an aura.
	var duration any
	if f.DurationMs.Present {
		if f.DurationMs.V < 0 || f.DurationMs.V > maxSafe {
			return nil, nil, fmt.Errorf("auras: invalid duration")
		}
		duration = f.DurationMs.V
	}
	var span int64
	events := []model.Event{}
	for _, e := range f.Events {
		if e.TimeMs < -maxSafe || e.TimeMs > maxSafe || e.TimeMs-f.StartMs > maxSafe {
			return nil, nil, fmt.Errorf("auras: invalid event clock")
		}
		span = max(span, e.TimeMs-f.StartMs)
		pull := e.Kind == model.CombatantInfo && e.Info != nil
		if (auraKind(e.Kind) || pull) && e.TimeMs >= f.StartMs {
			events = append(events, e)
		}
	}
	if f.DurationMs.Present && span-f.DurationMs.V > limits.MaxTailMs {
		return nil, nil, fmt.Errorf("auras: fight span exceeds tail limit")
	}
	sort.SliceStable(events, func(i, j int) bool { return events[i].TimeMs < events[j].TimeMs })
	unowned := map[string]bool{}
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	tracks := map[string]map[auraKey]*auraTrack{}
	enemies := map[string]string{}
	names := map[auraKey]string{}
	track := func(id string, key auraKey) *auraTrack {
		if tracks[id] == nil {
			tracks[id] = map[auraKey]*auraTrack{}
		}
		if tracks[id][key] == nil {
			tracks[id][key] = &auraTrack{}
		}
		return tracks[id][key]
	}
	// A ticked buff listed in a member's COMBATANT_INFO pull snapshot is
	// present even when no later transition mentions it (as in 1.9.5).
	ticked := map[int64]bool{}
	for _, group := range [][]AuraSpell{w.consumables, w.raidBuffs} {
		for _, r := range group {
			ticked[r.SpellID] = ticked[r.SpellID] || r.Ticked
		}
	}
	// Any other buff of the pull id set the snapshot lists is tracked apart:
	// it becomes a snapshot-only row (pullRow) only where no event or ticked
	// snapshot wrote that member's row, and only in the room left by the
	// rows 1.9.5 writes. It never changes a row 1.9.5 writes.
	pulled := map[string]map[auraKey]*auraTrack{}
	// eligible is the one enemy-debuff predicate both passes share: a DEBUFF
	// on a non-member Creature-/Vehicle- unit with no resolved or event owner.
	// Only the per-unit decisions below stay outside it.
	eligible := func(e model.Event) bool {
		id := e.Dst.ID
		return e.Kind != model.CombatantInfo && e.AuraType == "DEBUFF" && !members[id] && f.Owners[id] == "" && e.Dst.OwnerID == "" && (strings.HasPrefix(id, "Creature-") || strings.HasPrefix(id, "Vehicle-"))
	}
	// Friendliness is decided once per unit, not per event: a unit is excluded
	// as REACTION_FRIENDLY (0x10, e.g. an escort) only when every one of its
	// eligible enemy-debuff events in the fight carries 0x10. One hostile or
	// zero (unknown) flag event keeps the creature fallback for the whole
	// fight, so a charmed or mind-controlled creature's debuff uptime is not
	// split by reaction flips.
	//
	// fights.Build lists a creature in Unowned after any pet- or guardian-type
	// observation without a player owner, which includes a side-switching
	// creature's friendly (0x1118) events. Such a creature keeps its row when
	// one of its eligible events is hostile NPC evidence (hostileNPC: NPC type,
	// NPC control and hostile reaction). TYPE_NPC alone says what the unit is,
	// not who controls it, so a player-controlled guardian or a neutral
	// creature never gets an enemy row. Unresolved pet-only or guardian-only
	// units have no such event and stay excluded.
	unfriendly, npc := map[string]bool{}, map[string]bool{}
	for _, e := range events {
		if !eligible(e) {
			continue
		}
		if e.Dst.Flags&unitReactionFriendly == 0 {
			unfriendly[e.Dst.ID] = true
		}
		if hostileNPC(e.Dst.Flags) {
			npc[e.Dst.ID] = true
		}
	}
	for _, e := range events {
		if e.Kind == model.CombatantInfo {
			if members[e.Info.PlayerID] {
				for _, a := range e.Info.Auras {
					if a.Stacks < 0 || a.Stacks > maxSafe {
						continue
					}
					key := auraKey{a.SpellID, "BUFF"}
					if ticked[a.SpellID] {
						track(e.Info.PlayerID, key).snapshot(a.CasterID, e.TimeMs-f.StartMs, a.Stacks)
					} else if _, ok := w.pull[a.SpellID]; ok {
						if pulled[e.Info.PlayerID] == nil {
							pulled[e.Info.PlayerID] = map[auraKey]*auraTrack{}
						}
						if pulled[e.Info.PlayerID][key] == nil {
							pulled[e.Info.PlayerID][key] = &auraTrack{}
						}
						pulled[e.Info.PlayerID][key].snapshot(a.CasterID, e.TimeMs-f.StartMs, a.Stacks)
					}
				}
			}
			continue
		}
		enemy := eligible(e) && unfriendly[e.Dst.ID] && (!unowned[e.Dst.ID] || npc[e.Dst.ID])
		if !members[e.Dst.ID] && !enemy {
			continue
		}
		if e.SpellID <= 0 || e.SpellID > maxSafe || !validText(e.SpellName) || (e.AuraType != "BUFF" && e.AuraType != "DEBUFF") || (e.Amount.Present && (e.Amount.V < 0 || e.Amount.V > maxSafe)) {
			return nil, nil, fmt.Errorf("auras: invalid aura metadata")
		}
		if enemy {
			if !validText(e.Dst.Name) {
				return nil, nil, fmt.Errorf("auras: invalid enemy name")
			}
			enemies[e.Dst.ID] = e.Dst.Name
		}
		key := auraKey{e.SpellID, e.AuraType}
		if old, ok := names[key]; !ok || e.SpellName < old {
			names[key] = e.SpellName
		}
		track(e.Dst.ID, key).observe(e, e.TimeMs-f.StartMs)
	}
	for _, group := range [][]AuraSpell{w.consumables, w.raidBuffs} {
		for _, r := range group {
			if r.Ticked {
				key := auraKey{r.SpellID, "BUFF"}
				if _, ok := names[key]; !ok {
					names[key] = r.Name
				}
			}
		}
	}
	keys := make([]auraKey, 0, len(names))
	for k := range names {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].id != keys[j].id {
			return keys[i].id < keys[j].id
		}
		return keys[i].kind < keys[j].kind
	})
	spells := []any{}
	spellIndex := map[auraKey]int{}
	for _, k := range keys {
		spellIndex[k] = len(spells)
		spells = append(spells, []any{k.id, names[k], k.kind})
	}
	rows := func(id string, enemy bool) []any {
		list := []object{}
		for k, a := range tracks[id] {
			list = append(list, a.finish(span, spellIndex[k]))
		}
		sort.Slice(list, func(i, j int) bool {
			if enemy && list[i]["uptimeMs"] != list[j]["uptimeMs"] {
				return list[i]["uptimeMs"].(int64) > list[j]["uptimeMs"].(int64)
			}
			return list[i]["spell"].(int) < list[j]["spell"].(int)
		})
		result := []any{}
		for _, r := range list {
			result = append(result, r)
		}
		return result
	}
	players := []any{}
	for i, p := range n.Players {
		if members[p.ID] {
			players = append(players, object{"player": i, "auras": rows(p.ID, false)})
		}
	}
	enemyIDs := []string{}
	for id := range enemies {
		enemyIDs = append(enemyIDs, id)
	}
	sort.Slice(enemyIDs, func(i, j int) bool {
		a, b := enemyIDs[i], enemyIDs[j]
		if enemies[a] != enemies[b] {
			return enemies[a] < enemies[b]
		}
		return a < b
	})
	enemyRows := []any{}
	for _, id := range enemyIDs {
		enemyRows = append(enemyRows, object{"name": enemies[id], "auras": rows(id, true)})
	}
	consumables, raidBuffs := w.coverage(f, n, players, spellIndex)
	value := object{"kind": "auras", "fightId": f.ID, "durationMs": duration, "spanMs": span, "spells": spells, "players": players, "enemies": enemyRows, "consumables": consumables, "raidBuffs": raidBuffs}
	clipAuras(value)
	if err := fitAuraBytes(value, limits.ExtraJSONBytes, limits.SliceBytes); err != nil {
		return nil, nil, err
	}
	// value is now 1.9.5's object for the fight. The snapshot-only rows join
	// it only in the room it leaves (addPullRows).
	pull := []pullRow{}
	for i, p := range n.Players {
		for key, a := range pulled[p.ID] {
			if !members[p.ID] || tracks[p.ID][key] != nil {
				continue
			}
			name, ok := names[key]
			if !ok {
				name = w.pull[key.id]
			}
			pull = append(pull, pullRow{player: i, key: key, name: name, row: a.finish(span, 0)})
		}
	}
	valid := func(v object) error {
		return validateAuraCounts(v["spells"].([]any), v["players"].([]any), v["enemies"].([]any), v["consumables"].([]any), v["raidBuffs"].([]any))
	}
	if err := valid(value); err != nil {
		return nil, nil, err
	}
	if len(pull) == 0 {
		return value, nil, nil
	}
	// The full form only adds to value: if it cannot be built, the fight
	// keeps value alone, exactly what 1.9.5 wrote, instead of losing it.
	full, err := addPull(value, pull, limits.ExtraJSONBytes, limits.SliceBytes)
	if err == nil {
		err = valid(full)
	}
	if err != nil {
		return value, nil, nil
	}
	return full, value, nil
}

// addPull is addPullRows; a test replaces it to fail the full form.
var addPull = addPullRows
