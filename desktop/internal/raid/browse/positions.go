package browse

import (
	"fmt"
	"sort"
	"strings"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/result"
)

// Positions is a stateless, read-only Extra writer. Enable it at the caller's
// composition point with registry.Register(Positions{}).
type Positions struct{}

func (Positions) Kind() string { return "positions" }
func (p Positions) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	return writeStreamed(p, night, fights)
}

// Begin streams one object per fight; positions carry no cross-fight state.
func (Positions) Begin(night Night) FightStream { return positionStream{night} }

type positionStream struct{ night Night }

func (s positionStream) Fight(f model.Fight) ([]ExtraObject, error) {
	value, err := positionFight(s.night, f)
	if err != nil || value == nil {
		return nil, err
	}
	return []ExtraObject{{FightID: f.ID, Seq: 0, Value: value}}, nil
}
func (positionStream) Finish() ([]ExtraObject, error) { return nil, nil }

type positionSample struct{ at, x, y int64 }
type positionUnit struct {
	id, kind, name string
	player         any
	first, last    positionSample
	samples        map[int]positionSample
}
type positionDeath struct {
	player int
	at     int64
	last   positionSample
}

// Coordinates in model.Event are hundredths of yards. Round signed half-yard
// offsets to nearest, with ties away from zero (maximum error 0.25 yd per axis).
func positionQuantize(delta int64) int64 {
	if delta < 0 {
		return -((-delta + 25) / 50)
	}
	return (delta + 25) / 50
}
func positionValid(e model.Event) bool {
	return e.InfoUnit != "" && e.X.Present && e.Y.Present && (e.X.V != 0 || e.Y.V != 0)
}
func positionFight(night Night, f model.Fight) (object, error) {
	if f.StartMs < -maxSafe || f.EndMs > maxSafe || f.EndMs < f.StartMs || f.EndMs-f.StartMs > maxSafe {
		return nil, fmt.Errorf("browse: invalid positions clock")
	}
	if f.DurationMs.Present && (f.DurationMs.V < 0 || f.DurationMs.V > maxSafe) {
		return nil, fmt.Errorf("browse: invalid positions duration")
	}
	// Match the base slice's retained span, including tail events and backward
	// file clocks. EndMs and server duration are not event-time cutoffs.
	var span int64
	for _, e := range f.Events {
		if e.TimeMs < -maxSafe || e.TimeMs > maxSafe || e.TimeMs-f.StartMs > maxSafe {
			return nil, fmt.Errorf("browse: invalid positions event clock")
		}
		span = max(span, e.TimeMs-f.StartMs)
	}
	if f.DurationMs.Present && span-f.DurationMs.V > limits.MaxTailMs {
		return nil, fmt.Errorf("browse: positions span exceeds tail limit")
	}
	steps := max(1, bucketCount(span, limits.BucketMs))
	truncated := steps > positionLimit("steps")
	steps = min(steps, positionLimit("steps"))
	players, members := map[string]int{}, map[string]bool{}
	for _, p := range f.Players {
		members[p.ID] = true
	}
	for i, p := range night.Players {
		if members[p.ID] {
			players[p.ID] = i
		}
	}
	bosses, pets, actors := map[string]bool{}, map[string]bool{}, map[string]model.Actor{}
	for _, id := range f.BossUnits {
		bosses[id] = true
	}
	for _, id := range f.Unowned {
		pets[id] = true
	}
	for id := range f.Owners {
		pets[id] = true
	}
	// Pet kind follows the engine's resolved ownership only: Owners holds
	// player-rooted links, Unowned pet-type evidence. A raw OwnerID/InfoOwnerID
	// naming an NPC is no pet evidence; that unit stays an enemy.
	kindOf := func(id string) (string, any, bool) {
		switch p, ok := players[id]; {
		case ok:
			return "player", p, true
		case bosses[id]:
			return "boss", nil, true
		case pets[id] || strings.HasPrefix(id, "Pet-"):
			return "pet", nil, true
		case strings.HasPrefix(id, "Creature-") || strings.HasPrefix(id, "Vehicle-"):
			return "enemy", nil, true
		}
		return "", nil, false
	}
	ordered := []int{}
	for i, e := range f.Events {
		for _, a := range []model.Actor{e.Src, e.Dst, e.Caster} {
			if a.ID != "" && a.Name != "" {
				actors[a.ID] = a
			}
		}
		if e.TimeMs >= f.StartMs && (positionValid(e) || e.IsDeath()) {
			ordered = append(ordered, i)
		}
	}
	// Sort indexes, never the caller's events or a second copy of the night.
	// Stable equal-time order retains the source line's observation/death order.
	sort.SliceStable(ordered, func(i, j int) bool { return f.Events[ordered[i]].TimeMs < f.Events[ordered[j]].TimeMs })
	units, deaths := map[string]*positionUnit{}, []positionDeath{}
	clipped := false // an eligible coordinate lay at or past the clipped endpoint
	for _, i := range ordered {
		e := f.Events[i]
		// Never move a future observation into the retained prefix. Deaths are
		// not skipped here: one at the endpoint keeps the last retained
		// observation, and positionValue drops any later one.
		if positionValid(e) && truncated && e.TimeMs-f.StartMs >= int64(steps)*limits.BucketMs {
			if _, _, ok := kindOf(e.InfoUnit); ok {
				clipped = true
			}
		} else if positionValid(e) {
			if e.X.V < -maxSafe/2 || e.X.V > maxSafe/2 || e.Y.V < -maxSafe/2 || e.Y.V > maxSafe/2 {
				return nil, fmt.Errorf("browse: invalid positions coordinate")
			}
			u := units[e.InfoUnit]
			s := positionSample{e.TimeMs - f.StartMs, e.X.V, e.Y.V}
			if u == nil {
				kind, player, ok := kindOf(e.InfoUnit)
				if !ok {
					continue
				}
				u = &positionUnit{id: e.InfoUnit, kind: kind, player: player, first: s, samples: map[int]positionSample{}}
				u.name = actors[u.id].Name
				if u.name == "" {
					u.name = "Unknown"
				}
				if !validText(u.name) {
					return nil, fmt.Errorf("browse: invalid positions name")
				}
				units[u.id] = u
			}
			u.last = s
			u.samples[min(int(s.at/limits.BucketMs), steps-1)] = s
		}
		if e.IsDeath() {
			if p, ok := players[e.Dst.ID]; ok {
				if u := units[e.Dst.ID]; u != nil {
					deaths = append(deaths, positionDeath{p, e.TimeMs - f.StartMs, u.last})
				}
			}
		}
	}
	ranked := make([]*positionUnit, 0, len(units))
	for _, u := range units {
		ranked = append(ranked, u)
	}
	// Prefer observed one-second samples, then earliest observation, then ID.
	// Event spam and repeated gaps do not improve a track's rank.
	sort.Slice(ranked, func(i, j int) bool {
		if len(ranked[i].samples) != len(ranked[j].samples) {
			return len(ranked[i].samples) > len(ranked[j].samples)
		}
		if ranked[i].first.at != ranked[j].first.at {
			return ranked[i].first.at < ranked[j].first.at
		}
		return ranked[i].id < ranked[j].id
	})
	list := []*positionUnit{}
	counts := map[string]int{}
	remaining := positionLimit("points")
	for _, u := range ranked {
		key := map[string]string{"pet": "pets", "boss": "bosses", "enemy": "enemies"}[u.kind]
		if key != "" && counts[u.kind] >= positionLimit(key) {
			truncated = true
			continue
		}
		n := steps - min(int(u.first.at/limits.BucketMs), steps-1)
		if n > remaining {
			truncated = true
			continue
		}
		remaining -= n
		counts[u.kind]++
		list = append(list, u)
	}
	if len(list) == 0 {
		// Refuse only when eligible positions existed but none fit. A fight
		// with nothing to place is skipped, even if its span hit the step cap.
		if len(units) > 0 || clipped {
			return nil, ErrLimit
		}
		return nil, nil
	}
	// Exact raw/gzip checks follow the cheap point budget. Keep the highest
	// ranked tracks first; if one still cannot fit, retain its earliest prefix.
	// Halving bounds retries, including pathological coordinates/gap arrays.
	for {
		value, err := positionValue(f.ID, list, steps, deaths, truncated)
		if err != nil {
			return nil, err
		}
		part, _, err := makePart(document{}, "", value)
		if err != nil {
			return nil, err
		}
		if len(part.JSON) <= limits.ExtraJSONBytes && len(part.Gzip) <= limits.SliceBytes {
			return value, nil
		}
		truncated = true
		if len(list) > 1 {
			list = list[:max(1, len(list)/2)]
		} else {
			from := min(int(list[0].first.at/limits.BucketMs), steps-1)
			if steps-from <= 1 {
				return nil, ErrLimit
			}
			steps = from + (steps-from)/2
		}
	}
}

func positionValue(fightID string, ranked []*positionUnit, steps int, deaths []positionDeath, truncated bool) (object, error) {
	list := append([]*positionUnit(nil), ranked...)
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	origin := list[0].first
	for _, u := range list {
		if u.first.at < origin.at {
			origin = u.first
		}
	}
	bounds := []int64{0, 0, 0, 0}
	quantize := func(s positionSample) (int64, int64) {
		x, y := positionQuantize(s.x-origin.x), positionQuantize(s.y-origin.y)
		bounds[0], bounds[1] = min(bounds[0], x), min(bounds[1], y)
		bounds[2], bounds[3] = max(bounds[2], x), max(bounds[3], y)
		return x, y
	}
	tracks := []any{}
	players, counts, points := map[int]bool{}, map[string]int{}, 0
	for _, u := range list {
		counts[u.kind]++
		if p, ok := u.player.(int); ok {
			players[p] = true
		}
		from := min(int(u.first.at/limits.BucketMs), steps-1)
		xy, gaps, facing := []any{}, []any{}, []any{}
		last := u.first
		for step := from; step < steps; step++ {
			if s, ok := u.samples[step]; ok {
				last = s
			} else {
				gaps = append(gaps, step)
			}
			x, y := quantize(last)
			xy = append(xy, x, y)
			if u.kind == "boss" {
				facing = append(facing, nil)
			}
		}
		var name any
		if u.kind != "player" {
			name = u.name
		}
		track := object{"player": u.player, "name": name, "kind": u.kind, "from": from, "xy": xy, "gaps": gaps}
		// This model does not retain facing. Null is unknown, not north. Only
		// bosses have this array; no direction is inferred from movement.
		if u.kind == "boss" {
			track["facing"] = facing
		}
		tracks = append(tracks, track)
		points += len(xy) / 2
	}
	deathRows := []any{}
	for _, d := range deaths {
		if !players[d.player] || d.at > int64(steps)*limits.BucketMs || len(deathRows) >= positionLimit("deaths") {
			truncated = true
			continue
		}
		x, y := quantize(d.last)
		deathRows = append(deathRows, object{"player": d.player, "atMs": d.at, "x": x, "y": y, "ageMs": d.at - d.last.at})
	}
	if err := validatePositionCounts(counts["pet"], counts["boss"], counts["enemy"], len(deathRows), steps, points); err != nil {
		return nil, err
	}
	value := object{"kind": "positions", "fightId": fightID, "stepMs": limits.BucketMs, "steps": steps,
		"origin": []any{result.FixedDecimal{Value: origin.x, Scale: 100}, result.FixedDecimal{Value: origin.y, Scale: 100}},
		"unit":   result.FixedDecimal{Value: 5, Scale: 10}, "bounds": ints(bounds), "tracks": tracks, "deaths": deathRows}
	if truncated {
		value["truncated"] = true
	}
	return value, nil
}

func positionLimit(name string) int {
	return int(*wireSchema["positionsLimits"].Fields[name].Max)
}
