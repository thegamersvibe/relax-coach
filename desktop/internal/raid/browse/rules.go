package browse

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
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
// damage taken (taken). A damage target that credits a row is friendly.
func credits(e model.Event, credit func(model.Actor) *playerTotals) (done, taken *playerTotals) {
	done = credit(e.Src)
	if e.Kind != model.Damage {
		return done, nil
	}
	taken = credit(e.Dst)
	if taken == nil {
		return done, nil
	}
	if done != nil && !friendlyFireTaken {
		taken = nil
	}
	return nil, taken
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
	credit := creditFunc(f, rows, unowned, func() *playerTotals {
		row := newPlayer(nil, 0)
		ids[row] = ""
		return row
	})
	cuts := deathLines(f)
	end := measuredEnd(f)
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
		if i > end {
			break
		}
		for s < len(segments)-1 && i > cuts[s] {
			s++
		}
		if e.Kind != model.Damage && e.Kind != model.Heal || e.Stream == model.SwingSource {
			continue
		}
		amount := effective(e)
		done, taken := credits(e, credit)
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
// owner, or the shared unknown-owner pet row (made on first use).
func creditFunc(f model.Fight, rows map[string]*playerTotals, unowned map[string]bool, unknown func() *playerTotals) func(model.Actor) *playerTotals {
	return func(a model.Actor) *playerTotals {
		if a.ID == "" {
			// Source-less rows (environmental) belong to nobody; the
			// unknown-owner pet row is keyed by "" and must not absorb them.
			return nil
		}
		if row := rows[a.ID]; row != nil {
			return row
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
