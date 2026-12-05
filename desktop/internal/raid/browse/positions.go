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
func (Positions) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	out := []ExtraObject{}
	for _, f := range fights {
		value, err := positionFight(night, f)
		if err != nil {
			return nil, err
		}
		if value != nil {
			out = append(out, ExtraObject{FightID: f.ID, Seq: 0, Value: value})
		}
	}
	return out, nil
}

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
	ordered := []int{}
	for i, e := range f.Events {
		for _, a := range []model.Actor{e.Src, e.Dst, e.Caster} {
			if a.ID != "" && a.Name != "" {
				actors[a.ID] = a
			}
			if a.OwnerID != "" {
				pets[a.ID] = true
			}
		}
		if e.InfoOwnerID != "" {
			pets[e.InfoUnit] = true
		}
		if e.TimeMs >= f.StartMs && (positionValid(e) || e.IsDeath()) {
			ordered = append(ordered, i)
		}
	}
	// Sort indexes, never the caller's events or a second copy of the night.
	// Stable equal-time order retains the source line's observation/death order.
	sort.SliceStable(ordered, func(i, j int) bool { return f.Events[ordered[i]].TimeMs < f.Events[ordered[j]].TimeMs })
	units, deaths := map[string]*positionUnit{}, []positionDeath{}
	petCount, bossCount := 0, 0
	for _, i := range ordered {
		e := f.Events[i]
		if positionValid(e) {
			if e.X.V < -maxSafe/2 || e.X.V > maxSafe/2 || e.Y.V < -maxSafe/2 || e.Y.V > maxSafe/2 {
				return nil, fmt.Errorf("browse: invalid positions coordinate")
			}
			u := units[e.InfoUnit]
			s := positionSample{e.TimeMs - f.StartMs, e.X.V, e.Y.V}
			if u == nil {
				u = &positionUnit{id: e.InfoUnit, first: s, samples: map[int]positionSample{}}
				switch p, ok := players[u.id]; {
				case ok:
					u.kind, u.player = "player", p
				case bosses[u.id]:
					u.kind = "boss"
				case pets[u.id] || strings.HasPrefix(u.id, "Pet-"):
					u.kind = "pet"
				case strings.HasPrefix(u.id, "Creature-") || strings.HasPrefix(u.id, "Vehicle-"):
					u.kind = "enemy"
				default:
					continue
				}
				if u.kind == "pet" {
					petCount++
				}
				if u.kind == "boss" {
					bossCount++
				}
				if err := validatePositionCounts(petCount, bossCount); err != nil {
					return nil, err
				}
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
	list, enemies := []*positionUnit{}, []*positionUnit{}
	for _, u := range units {
		if u.kind == "enemy" {
			enemies = append(enemies, u)
		} else {
			list = append(list, u)
		}
	}
	// Rank by observed one-second samples, not event spam or repeated gaps.
	sort.Slice(enemies, func(i, j int) bool {
		if len(enemies[i].samples) != len(enemies[j].samples) {
			return len(enemies[i].samples) > len(enemies[j].samples)
		}
		return enemies[i].id < enemies[j].id
	})
	list = append(list, enemies[:min(30, len(enemies))]...)
	if len(list) == 0 {
		return nil, nil
	}
	sort.Slice(list, func(i, j int) bool { return list[i].id < list[j].id })
	origin := list[0].first
	for _, u := range list {
		if u.first.at < origin.at {
			origin = u.first
		}
	}
	// Each xy pair needs at least four JSON bytes. Refuse impossible slices
	// before allocating repeated samples; the registry enforces exact wire caps.
	remaining := limits.ExtraJSONBytes / 4
	for _, u := range list {
		n := steps - min(int(u.first.at/limits.BucketMs), steps-1)
		if n > remaining {
			return nil, ErrLimit
		}
		remaining -= n
	}
	bounds := []int64{0, 0, 0, 0}
	quantize := func(s positionSample) (int64, int64) {
		x, y := positionQuantize(s.x-origin.x), positionQuantize(s.y-origin.y)
		bounds[0], bounds[1] = min(bounds[0], x), min(bounds[1], y)
		bounds[2], bounds[3] = max(bounds[2], x), max(bounds[3], y)
		return x, y
	}
	tracks := []any{}
	for _, u := range list {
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
	}
	deathRows := []any{}
	for _, d := range deaths {
		x, y := quantize(d.last)
		deathRows = append(deathRows, object{"player": d.player, "atMs": d.at, "x": x, "y": y, "ageMs": d.at - d.last.at})
	}
	return object{"kind": "positions", "fightId": f.ID, "stepMs": limits.BucketMs, "steps": steps,
		"origin": []any{result.FixedDecimal{Value: origin.x, Scale: 100}, result.FixedDecimal{Value: origin.y, Scale: 100}},
		"unit":   result.FixedDecimal{Value: 5, Scale: 10}, "bounds": ints(bounds), "tracks": tracks, "deaths": deathRows}, nil
}
