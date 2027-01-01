package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
)

func player(id string) bool { return strings.HasPrefix(id, "Player-") }

// GUID identity wins over the mutable combat-log type field: mind control
// carries TYPE_PET (bit 12) or TYPE_GUARDIAN (bit 13), not a new character.
func pet(a model.Actor) bool {
	return !player(a.ID) && (strings.HasPrefix(a.ID, "Pet-") || byte(a.Flags>>12)&3 != 0)
}
func creature(id string) bool {
	return strings.HasPrefix(id, "Creature-") || strings.HasPrefix(id, "Vehicle-")
}

// Keep run-wide ownership facts, not run-wide events. Late evidence repairs
// already closed fights; raw events survive only for explicitly selected detail.
type actorIndex struct {
	actors   map[string]model.Actor
	owners   map[string]string
	priority map[string]int
	pets     map[string]bool
	logger   model.Actor
	advanced bool
	classes  map[string]map[string]bool
	talents  map[string]map[string]bool // by every COMBATANT_INFO of the run, as classes by casts
	// Nil outside raid nights. Streaming reuses the index pass's final proof.
	nightMembers map[string]bool
	// The run's Params.PrepClassFor answer, set at run end; nil before.
	prepClass func(name string) string
}

// prepParams gives a fight's class resolution the run's prep class: the final
// one when streaming (the index pass's), none before run end otherwise, where
// finish resolves every fight's classes again with it.
func (s *actorIndex) prepParams(p Params) Params {
	if p.PrepClassFor != nil {
		p.PrepClass = s.prepClass
	}
	return p
}

func newActorIndex() *actorIndex {
	return &actorIndex{actors: map[string]model.Actor{}, owners: map[string]string{}, priority: map[string]int{}, pets: map[string]bool{}}
}
func (s *actorIndex) putOwner(id, owner string, rank int) {
	if !player(id) && id != "" && owner != "" && owner != "0" && id != owner && rank > s.priority[id] {
		// Keep candidate links for late/chained evidence. Only resolved links
		// reaching a player confer ownership; an NPC owner is not pet evidence.
		s.owners[id], s.priority[id] = owner, rank
	}
}
func (s *actorIndex) observe(e model.Event) {
	if e.InfoUnit != "" && (e.HP.Present || e.HPMax.Present || e.Power.Present || e.PowerMax.Present || e.PowerType.Present || e.X.Present || e.Y.Present) {
		s.advanced = true
	}
	for _, a := range []model.Actor{e.Src, e.Dst, e.Caster} {
		if a.ID == "" {
			continue
		}
		if a.Name == "" {
			a.Name = s.actors[a.ID].Name
		}
		s.actors[a.ID] = a
		if pet(a) {
			s.pets[a.ID] = true
		}
		s.putOwner(a.ID, a.OwnerID, 2)
		if player(a.ID) && a.Flags&1 != 0 {
			s.logger = a
		}
	}
	if e.Kind == model.Summon {
		// A summon is an ownership link, not a pet/guardian type flag.
		// NPC chains remain enemies unless later evidence reaches a player.
		s.putOwner(e.Dst.ID, e.Src.ID, 1)
	}
	s.putOwner(e.InfoUnit, e.InfoOwnerID, 3)
}
func (s *actorIndex) resolved() map[string]string {
	resolved := map[string]string{}
	for id := range s.owners {
		seen := map[string]bool{id: true}
		owner := s.owners[id]
		for owner != "" && !player(owner) && !seen[owner] {
			seen[owner] = true
			owner = s.owners[owner]
		}
		if player(owner) {
			resolved[id] = owner
		}
	}
	return resolved
}

type fightFacts struct {
	roles        roleEvidence
	touched      []string
	members      map[string]bool // fight-local evidence, retained after events are released
	selected     bool
	bossEvidence []model.Event   // distinct creature/source pairs and max HP only
	names        []model.Actor   // pull-name candidates in line order (nameCandidates)
	setUp        map[string]bool // players set up as a tank (setUpTanks), for the night vote
}

func collectFightFacts(f model.Fight) fightFacts {
	touched := map[string]bool{}
	for _, e := range f.Events {
		for _, id := range []string{e.Src.ID, e.Dst.ID, e.InfoUnit, e.Caster.ID} {
			if id != "" {
				touched[id] = true
			}
		}
	}
	return fightFacts{touched: keys(touched), roles: collectRoleEvidence(f.Events), members: observedMembers(f), names: nameCandidates(f.Events)}
}
func (s *actorIndex) project(f *model.Fight, touched []string, resolved map[string]string, participants map[string]bool) {
	f.Owners, f.Players, f.Unowned = map[string]string{}, nil, nil
	if s.nightMembers == nil {
		// Outside raid nights (dungeons, trash-only runs, and the first
		// projection before a run's kind is known) every combatant, touched
		// player and resolved pet owner participates, as before night membership.
		participants = map[string]bool{}
		for _, c := range f.Combatants {
			if player(c.PlayerID) {
				participants[c.PlayerID] = true
			}
		}
		for _, id := range touched {
			if player(id) {
				participants[id] = true
			}
			if owner := resolved[id]; owner != "" {
				participants[owner] = true
			}
		}
	} else {
		// First prove membership across boss fights, then intersect it with
		// this fight's snapshots, sightings and resolved pet owners.
		present := map[string]bool{}
		for id := range participants {
			present[id] = true
		}
		for _, id := range touched {
			present[id] = true
			if owner := resolved[id]; owner != "" {
				present[owner] = true
			}
		}
		participants = map[string]bool{}
		for id := range present {
			if s.nightMembers[id] {
				participants[id] = true
			}
		}
	}
	// In a raid night ownership is attribution only: an unqualified owner gets no row.
	for _, id := range touched {
		if owner := resolved[id]; owner != "" {
			f.Owners[id] = owner
		}
		if s.pets[id] && resolved[id] == "" {
			f.Unowned = append(f.Unowned, id)
		}
	}
	sort.Strings(f.Unowned)
	for _, id := range keys(participants) {
		a := s.actors[id]
		a.ID = id
		f.Players = append(f.Players, a)
	}
	if f.Roles == nil {
		f.Roles = map[string]string{}
	}
	if f.OffTanks == nil {
		f.OffTanks = map[string]bool{}
	}
}
func (s *actorIndex) finish(r *Run, facts []fightFacts, p Params) {
	r.Logger, r.Advanced = s.logger, r.Advanced || s.advanced
	resolved, roster := s.resolved(), map[string]bool{}
	r.ClassCasts = s.classCasts()
	priests := s.priests()
	if r.Kind == model.RunRaid {
		s.nightMembers = map[string]bool{}
		for i, f := range r.Fights {
			if f.Boss {
				for id := range facts[i].members {
					s.nightMembers[id] = true
				}
			}
		}
	}
	for i := range r.Fights {
		f, fact, d := &r.Fights[i], facts[i], &r.Details[i]
		f.RunInstanceID = runInstance(r)
		f.RunContext = true
		f.Priests = priests
		old, oldPlayers, oldUnowned := f.Owners, f.Players, f.Unowned
		s.project(f, fact.touched, resolved, fact.members)
		if !f.Boss {
			// Named again from the run's final ownership: a unit a later
			// line shows to be a guardian or a player's summon names no
			// pull, in Build, Read and Stream alike.
			f.Name = pullName(fact.names, f.Owners, f.Unowned)
		}
		// Detail needs fresh melee evidence for any late guardian. The index
		// reads f.Unowned at run end, but can also have picked one as a boss.
		unownedMoved := fact.selected && !slices.Equal(oldUnowned, f.Unowned)
		if !fact.selected && f.Boss {
			unownedMoved = !slices.Equal(oldUnowned, f.Unowned)
		}
		if unownedMoved || !maps.Equal(old, f.Owners) || !slices.EqualFunc(oldPlayers, f.Players, func(a, b model.Actor) bool { return a.ID == b.ID }) {
			f.BossUnits, f.MeleeUnits = nil, nil
			if fact.selected && p.stream.streaming() {
				// Stream projected with the first pass's final owners and members.
				p.stream.fail(errChangedBetweenPasses)
			} else if fact.selected {
				selectBosses(f, p)
				f.Roles = map[string]string{}
				f.OffTanks = map[string]bool{}
				*d = makeDetail(*f, p)
				f.Specs = d.Specs
			} else {
				// Compact selector evidence preserves late owner attribution in index mode.
				f.Events = fact.bossEvidence
				selectBosses(f, p)
				f.Events = nil
			}
		}
		r.TalentRejectedSnapshots += applyTalents(f, d, p)
		f.Specs = d.Specs
		for _, a := range f.Players {
			roster[a.ID] = true
		}
		if f.Partial {
			d.UnscoredReason = "partialFight"
		}
		// A qualifying neighbour may label the run, but cannot admit this fight.
		kind, _ := f.AdmissionKind(p.InstanceKind)
		if kind == model.RunUnknown {
			d.UnscoredReason = "unknownInstance"
		}
	}
	if p.PrepClassFor != nil {
		s.prepClass = p.PrepClassFor(*r) // fights and their details are final here
	}
	r.ClassDisagreements = ResolveRunClasses(r.Fights, r.ClassCasts, s.prepParams(p))
	for i := range r.Fights {
		settleMeasuredRoles(r.Fights[i], r.Details[i], r.Kind, p) // kind and classes are final
	}
	finishNightRoles(r, facts, p)
	for _, id := range keys(roster) {
		if len(r.ClassCasts[id]) > 1 {
			r.ClassAmbiguousPlayers++
		}
		a := s.actors[id]
		a.ID = id
		r.Roster = append(r.Roster, a)
	}
}

// A listed unit can appear only in a shield caster or advanced block.
// Keep one sighting per GUID; a bare InfoUnit must not erase a named actor.
func selectorActors(events []model.Event) map[string]model.Actor {
	units := map[string]model.Actor{}
	for _, e := range events {
		if creature(e.InfoUnit) && units[e.InfoUnit].ID == "" {
			units[e.InfoUnit] = model.Actor{ID: e.InfoUnit}
		}
		for _, a := range [...]model.Actor{e.Src, e.Dst, e.Caster} {
			if !creature(a.ID) {
				continue
			}
			old := units[a.ID]
			if old.ID == "" || selectorStrength(a) > selectorStrength(old) {
				if a.Name == "" {
					a.Name = old.Name
				}
				units[a.ID] = a
			} else if old.Name == "" && a.Name != "" {
				old.Name = a.Name
				units[a.ID] = old
			}
		}
	}
	return units
}

const (
	selectorUnknown = iota
	selectorExcluded
	selectorHostile
	selectorHostileNPC
)

// An ordinary hostile sighting keeps a listed boss identifiable through
// a change of control. Friendly, player-controlled and pet sightings in
// turn outweigh flagless references (including the advanced block).
func selectorStrength(a model.Actor) int {
	switch {
	case pet(a) || a.Flags&0x10 != 0 || a.Flags&0x100 != 0:
		return selectorExcluded
	case a.Flags&0x40 != 0 && a.Flags&0x200 != 0:
		return selectorHostileNPC
	case a.Flags&0x40 != 0:
		return selectorHostile
	default:
		return selectorUnknown
	}
}

func encounterUnit(f *model.Fight, a model.Actor, listed bool) bool {
	strength := selectorStrength(a)
	if strength == selectorExcluded {
		return false
	}
	// An owner link alone does not erase a hostile NPC (possession).
	if f.Owners[a.ID] != "" && strength != selectorHostileNPC {
		return false
	}
	// A known guardian never wins the heuristic. A listed unit seen
	// acting as an ordinary hostile before a type change stays listed.
	return !slices.Contains(f.Unowned, a.ID) || listed && strength >= selectorHostile
}

// Index-only fights need no timeline events. Retain one damage candidate per
// source/creature pair, one actor per creature and one maximum per InfoUnit.
func bossEvidence(f model.Fight) []model.Event {
	if !f.Boss {
		return nil
	}
	pairs := map[[2]string]model.Event{}
	units := selectorActors(f.Events)
	hp := map[string]int64{}
	for _, e := range f.Events {
		if e.Kind == model.Damage && creature(e.Dst.ID) {
			pairs[[2]string{e.Src.ID, e.Dst.ID}] = model.Event{Kind: model.Damage, Src: e.Src, Dst: e.Dst}
		}
		if e.HPMax.Present {
			hp[e.InfoUnit] = max(hp[e.InfoUnit], e.HPMax.V)
		}
	}
	var out []model.Event
	// The units go first: of equal sightings the first keeps its name, and the
	// name decides the boss. The pairs come in map order.
	for _, a := range units {
		out = append(out, model.Event{Src: a})
	}
	for _, e := range pairs {
		out = append(out, e)
	}
	for id, h := range hp {
		out = append(out, model.Event{InfoUnit: id, HPMax: model.Some(h)})
	}
	return out
}
func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func selectBosses(f *model.Fight, p Params) {
	// Reserve melee-only units before the health fallback. A hit on one
	// must not turn it into an Output, aggro or death-rule target.
	selectMeleeUnits(f, p)
	selectBossUnits(f, p)
}

// selectMeleeUnits lists the pull's creatures that match the encounter's
// melee units and are not boss units.
func selectMeleeUnits(f *model.Fight, p Params) {
	if !f.Boss || p.MeleeUnits == nil {
		return
	}
	rules := p.MeleeUnits(f.EncounterID)
	if len(rules) == 0 {
		return
	}
	f.MeleeUnits = listedUnits(f, rules)
}

func listedUnits(f *model.Fight, rules []CreatureSelector) []string {
	var ids []string
	for id, a := range selectorActors(f.Events) {
		if !encounterUnit(f, a, true) {
			continue
		}
		for _, rule := range rules {
			if matches(a, rule) {
				ids = append(ids, id)
				break
			}
		}
	}
	sort.Strings(ids)
	return ids
}

func selectBossUnits(f *model.Fight, p Params) {
	if !f.Boss {
		return
	}
	var rules []CreatureSelector
	if p.BossUnits != nil {
		rules = p.BossUnits(f.EncounterID)
	}
	if len(rules) > 0 {
		// An override can name a boss with no player damage (e.g. a separate phase).
		f.BossUnits = listedUnits(f, rules)
		// Validated rules are disjoint; explicit bosses still take priority
		// for callers supplying their own selectors.
		f.MeleeUnits = slices.DeleteFunc(f.MeleeUnits, func(id string) bool { return slices.Contains(f.BossUnits, id) })
		return
	}
	if p.BossUnitSelection != "highest_max_health_damaged_creature" {
		return
	}
	participants := map[string]bool{}
	for _, a := range f.Players {
		participants[a.ID] = true
	}
	candidates := map[string]bool{}
	hp := map[string]int64{}
	for _, e := range f.Events {
		if e.Kind == model.Damage && creature(e.Dst.ID) && (participants[e.Src.ID] || participants[f.Owners[e.Src.ID]]) {
			candidates[e.Dst.ID] = true
		}
		if e.HPMax.Present && e.HPMax.V > hp[e.InfoUnit] {
			hp[e.InfoUnit] = e.HPMax.V
		}
	}
	// Nobody may have hit the boss. A listed add would then be picked as the
	// boss and its damage count in full (scoring 1.14.0): such a pull has no
	// boss unit.
	var adds []string
	if p.ListedAdds != nil {
		adds = listedUnits(f, p.ListedAdds(f.EncounterID))
	}
	best, bestNamed := "", false
	for id, a := range selectorActors(f.Events) {
		if !candidates[id] || slices.Contains(adds, id) || slices.Contains(f.MeleeUnits, id) || !encounterUnit(f, a, false) {
			continue
		}
		// The unit with the encounter's own name is the boss, even next to one
		// with more health (scoring 1.14.1).
		named := f.Name != "" && a.Name == f.Name
		if hp[id] > 0 && (best == "" || named && !bestNamed || named == bestNamed && (hp[id] > hp[best] || hp[id] == hp[best] && id < best)) {
			best, bestNamed = id, named
		}
	}
	if best != "" {
		f.BossUnits = []string{best}
	}
}
func matches(a model.Actor, r CreatureSelector) bool {
	if r.ID == 0 && r.Name == "" {
		return false
	}
	if r.Name != "" && r.Name != a.Name {
		return false
	}
	if r.ID != 0 {
		parts := strings.Split(a.ID, "-")
		if len(parts) < 7 {
			return false
		}
		id, err := strconv.ParseInt(parts[5], 10, 64)
		if err != nil || id != r.ID {
			return false
		}
	}
	return true
}
