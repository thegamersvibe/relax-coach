package browse

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
)

// Counting rules for the pack's damage, healing and damage-taken totals (one
// place; see README "Counting rules").
//
// friendlyFireTaken is the ONE decision point for damage a friendly unit
// deals to a friendly unit (a self-hit, a hit on an own pet or on another
// player). Damage Done never counts it. true: it counts once in the victim's
// Damage Taken. false: it counts in neither table, so Damage Taken is from
// non-friendly sources only. Ruled: true unless the reference report matches
// false and not true; it matches false (a player whose only damage taken is a
// self-hit has no damage-taken row there).
const friendlyFireTaken = false

//go:embed segments.json
var segmentData []byte

// encounterSegments splits a multi-boss encounter into views by time at each
// boss's death line, in order (NPC ids, segments.json). The fight list keeps
// one fight; the last listed boss's death line ends the kill.
var encounterSegments = func() map[int64][]int64 {
	var v struct {
		Encounters []struct {
			ID     int64
			Bosses []struct{ ID int64 }
		}
	}
	if err := json.Unmarshal(segmentData, &v); err != nil {
		panic(err)
	}
	out := map[int64][]int64{}
	for _, e := range v.Encounters {
		if len(e.Bosses) < 2 || out[e.ID] != nil {
			panic("browse: segments.json needs two or more bosses per encounter, once each")
		}
		for _, b := range e.Bosses {
			out[e.ID] = append(out[e.ID], b.ID)
		}
	}
	return out
}()

// credits applies the counting rules to one measured event: the row credited
// with it as damage done or healing (done), and the row credited with it as
// damage taken (taken). Damage to a friendly target is never Damage Done; it
// is the victim's Damage Taken when the source is not friendly (or always, if
// friendlyFireTaken). Friendliness is the unit's side (friendlySide), never
// "credits a row".
func credits(e model.Event, credit func(model.Actor) *playerTotals, friendly func(model.Actor) bool) (done, taken *playerTotals) {
	done = credit(e.Src)
	if e.Kind != model.Damage || !friendly(e.Dst) {
		return done, nil
	}
	if friendlyFireTaken || !friendly(e.Src) {
		taken = credit(e.Dst)
	}
	return nil, taken
}

// friendlySide is the ONE decision point for a unit's side in a fight, decided
// once per unit (never per event: a mind-controlled creature flips its flags
// mid-fight). The totals, the enemy rows and the credit (creditFunc asks it
// first) all read it. It also hands back the fight owner it resolved for a
// non-Pet- unit (owner, "" when none), which creditFunc pays, so side and
// credit share one owner. A unit is friendly when it is
//   - a fight player (the night roster in a raid night), or
//   - a Pet- GUID: always a player's pet, so its owner is the run-wide one
//     (f.Owners, used for its credit) even with no ownership evidence or a
//     neutral or hostile sighting in this fight, or
//   - a Creature-/Vehicle- (any non-Pet-) pet or guardian, never one of the
//     fight's boss units, whose owner resolves
//     to a fight player from THIS fight's own ownership evidence (advanced-log
//     owner 3 > the actor's owner 2 > a summon 1; chains followed, cycles
//     stop), never the run-wide owner map: a creature mind-controlled in an
//     earlier fight is not friendly in a later one, or
//   - REACTION_FRIENDLY (0x10) on every event that targets or is sourced by
//     it in the fight, a shield it casts included (e.g. an escort). As in #87 (auras), one hostile or
//     zero-flag event keeps the unit an enemy for the whole fight.
//
// Everything else, including a hostile pet or guardian that the type bits
// alone list as unowned, is an enemy: it is never credited to a player row
// or the unknown-owner pet row (damage or healing) and only has its enemy
// row. A source-less row (environmental damage) is not friendly.
func friendlySide(f model.Fight) (friendly func(model.Actor) bool, owner func(string) string) {
	players := map[string]bool{}
	for _, a := range f.Players {
		players[a.ID] = true
	}
	links, rank := map[string]string{}, map[string]int{}
	link := func(id, owner string, r int) {
		if id != "" && owner != "" && owner != "0" && id != owner && !strings.HasPrefix(id, "Player-") && r > rank[id] {
			links[id], rank[id] = owner, r
		}
	}
	seen, unfriendly := map[string]bool{}, map[string]bool{}
	for _, e := range f.Events {
		if e.Kind == model.CombatantInfo {
			continue
		}
		// A shield's caster (Caster, absorb lines only) is a source like any
		// other: same flags evidence, same owner evidence.
		for _, a := range []model.Actor{e.Src, e.Dst, e.Caster} {
			if a.ID == "" {
				continue
			}
			seen[a.ID] = true
			if a.Flags&0x10 == 0 {
				unfriendly[a.ID] = true
			}
			link(a.ID, a.OwnerID, 2)
		}
		if e.Kind == model.Summon {
			link(e.Dst.ID, e.Src.ID, 1)
		}
		link(e.InfoUnit, e.InfoOwnerID, 3)
	}
	// A boss unit never turns friendly through owner evidence (e.g. a
	// possession phase on one line would zero the whole kill); its flags
	// still decide it like any unit's. Pet- GUIDs keep the Pet- rule.
	boss := map[string]bool{}
	for _, id := range f.BossUnits {
		boss[id] = true
	}
	// An owner chain stops at a boss unit, so nothing is friendly through a
	// boss's owner either (add -> possessed boss -> player).
	resolve := func(id string) string {
		visited := map[string]bool{}
		for owner := links[id]; owner != "" && !visited[owner] && !boss[owner]; owner = links[owner] {
			if players[owner] {
				return owner
			}
			visited[owner] = true
		}
		return ""
	}
	side, owners := map[string]bool{}, map[string]string{}
	for id := range seen {
		pet := strings.HasPrefix(id, "Pet-")
		if !pet && !boss[id] {
			owners[id] = resolve(id)
		}
		side[id] = pet || owners[id] != "" || !unfriendly[id]
	}
	return func(a model.Actor) bool { return players[a.ID] || side[a.ID] }, func(id string) string { return owners[id] }
}

// deathLines returns the event indexes of the death lines that cut a kill:
// one per segment boss for a configured multi-boss encounter, else the last
// first-death of the fight's boss units. The last index ends the measured
// window (events logged after it, the tail after ENCOUNTER_END included, are
// kept for deaths and events but never counted). Nil when the fight is not a
// kill or a death line is missing; the whole retained fight is then measured.
func deathLines(f model.Fight) []int {
	if !f.Success.Present || f.Success.V != 1 || len(f.Events) == 0 {
		return nil
	}
	if order := encounterSegments[f.EncounterID]; len(order) > 0 {
		cuts := []int{}
		from := 0
		for _, id := range order {
			at := -1
			for i := from; i < len(f.Events); i++ {
				if f.Events[i].IsDeath() && npcID(f.Events[i].Dst.ID) == id {
					at = i
					break
				}
			}
			if at < 0 {
				return nil
			}
			cuts = append(cuts, at)
			from = at + 1
		}
		return cuts
	}
	last := -1
	for _, unit := range f.BossUnits {
		for i, e := range f.Events {
			if e.IsDeath() && e.Dst.ID == unit {
				last = max(last, i)
				break
			}
		}
	}
	if last < 0 {
		return nil
	}
	return []int{last}
}

// measuredEnd is the index of the last event the totals count.
func measuredEnd(f model.Fight) int {
	if cuts := deathLines(f); len(cuts) > 0 {
		return cuts[len(cuts)-1]
	}
	return len(f.Events) - 1
}

// FightTimeMs is a fight's time under the counting rules: from the fight start
// to the boss death line on a kill, else the logged duration (nil when the
// fight has none). Per-second values divide by it.
func FightTimeMs(f model.Fight) *int64 {
	if cuts := deathLines(f); len(cuts) > 0 {
		v := max(int64(0), f.Events[cuts[len(cuts)-1]].TimeMs-f.StartMs)
		return &v
	}
	if f.DurationMs.Present {
		v := f.DurationMs.V
		return &v
	}
	return nil
}

// wireFightTimeMs is the summary's optional fightTimeMs: the fight time from
// the start to the boss death line, present exactly when the totals stop at a
// death line (a kill with one). Wipes, trash and kills without a retained death
// line omit it; their fight time is durationMs.
func wireFightTimeMs(f model.Fight) *int64 {
	if len(deathLines(f)) == 0 {
		return nil
	}
	return FightTimeMs(f)
}

// appendFightTimes adds the gated optional fightTimeMs to the summaries after
// the base browse object passed the site schema (which has no such field).
func appendFightTimes(summaries []any, times map[int]int64) error {
	for i, t := range times {
		if err := validateRule(wireRule{Ref: "integer"}, t, "browse.fights.fightTimeMs"); err != nil {
			return err
		}
		summaries[i].(object)["fightTimeMs"] = t
	}
	return nil
}

func npcID(id string) int64 {
	p := strings.Split(id, "-")
	if len(p) < 6 || p[0] != "Creature" && p[0] != "Vehicle" {
		return 0
	}
	n, err := strconv.ParseInt(p[5], 10, 64)
	if err != nil {
		return 0
	}
	return n
}

// Segment is one view of a fight under the pack's counting rules: the whole
// fight, or one boss of a configured multi-boss encounter, split at the
// previous boss's death line. Totals are keyed by player id ("" is the
// unknown-owner pet row). First is the first credited damage-done event.
type Segment struct {
	NPC                    int64 // 0 for a whole fight
	FromMs, ToMs           int64 // offsets from the fight start
	Damage, Healing, Taken map[string]int64
	First                  struct {
		PlayerID string
		Amount   int64
		Present  bool
	}
}

// Segments returns the fight's views with the totals the pack counts, every
// fight player credited. It is the comparison hook for reference reports.
func Segments(f model.Fight) []Segment {
	rows := map[string]*playerTotals{}
	ids := map[*playerTotals]string{}
	for _, a := range f.Players {
		rows[a.ID] = newPlayer(nil, 0)
		ids[rows[a.ID]] = a.ID
	}
	unowned := map[string]bool{}
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	friendly, owner := friendlySide(f)
	credit := creditFunc(f, rows, unowned, friendly, owner, func() *playerTotals {
		row := newPlayer(nil, 0)
		ids[row] = ""
		return row
	})
	cuts := deathLines(f)
	end, healEnd := measuredEnd(f), score.HealingCreditEndMs(f)
	segments := []Segment{}
	newSegment := func(npc, from, to int64) {
		segments = append(segments, Segment{NPC: npc, FromMs: from, ToMs: to, Damage: map[string]int64{}, Healing: map[string]int64{}, Taken: map[string]int64{}})
	}
	order := encounterSegments[f.EncounterID]
	if len(cuts) > 1 && len(order) == len(cuts) {
		var from int64
		for i, c := range cuts {
			to := f.Events[c].TimeMs - f.StartMs
			newSegment(order[i], from, to)
			from = to
		}
	} else {
		var to int64
		if t := FightTimeMs(f); t != nil {
			to = *t
		}
		newSegment(0, 0, to)
	}
	s := 0
	for i, e := range f.Events {
		for s < len(segments)-1 && i > cuts[s] {
			s++
		}
		// Damage stops at the death line, healing when combat ends (the last
		// view takes the healing after its death line).
		if e.Kind == model.Heal && e.TimeMs > healEnd || e.Kind == model.Damage && i > end {
			continue
		}
		if e.Kind != model.Damage && e.Kind != model.Heal || e.Stream == model.SwingSource {
			continue
		}
		amount := effective(e)
		done, taken := credits(e, credit, friendly)
		seg := &segments[s]
		if done != nil {
			if e.Kind == model.Heal {
				seg.Healing[ids[done]] += amount
			} else {
				seg.Damage[ids[done]] += amount
				if !seg.First.Present {
					seg.First.PlayerID, seg.First.Amount, seg.First.Present = ids[done], amount, true
				}
			}
		}
		if taken != nil {
			seg.Taken[ids[taken]] += amount
		}
	}
	return segments
}

// creditFunc resolves an actor to its player row: the player, an owned pet's
// owner, or the shared unknown-owner pet row (made on first use) for an
// unowned pet or guardian (type bits, f.Unowned) or a Pet- GUID without an
// owner. The owner of a non-Pet- unit is the one friendlySide resolved from
// this fight's evidence (owner), else the run-wide f.Owners (a unit friendly
// by its flags alone); a Pet- GUID's is the run-wide one. It asks friendlySide
// first: a unit that is an enemy in this fight is credited to nobody, for
// damage and healing alike.
func creditFunc(f model.Fight, rows map[string]*playerTotals, unowned map[string]bool, friendly func(model.Actor) bool, fightOwner func(string) string, unknown func() *playerTotals) func(model.Actor) *playerTotals {
	return func(a model.Actor) *playerTotals {
		if a.ID == "" {
			// Source-less rows (environmental) belong to nobody; the
			// unknown-owner pet row is keyed by "" and must not absorb them.
			return nil
		}
		if !friendly(a) {
			return nil
		}
		if row := rows[a.ID]; row != nil {
			return row
		}
		if owner := fightOwner(a.ID); owner != "" {
			return rows[owner]
		}
		if owner := f.Owners[a.ID]; owner != "" {
			return rows[owner]
		}
		if unowned[a.ID] || strings.HasPrefix(a.ID, "Pet-") {
			if rows[""] == nil {
				rows[""] = unknown()
			}
			return rows[""]
		}
		return nil
	}
}
