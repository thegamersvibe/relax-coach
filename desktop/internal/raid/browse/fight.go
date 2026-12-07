package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/score"
	"sort"
	"strings"
)

func fight(in Input, doc document, p publishedFight, f model.Fight, roster []model.Actor, index map[string]int) (object, object, error) {
	duration := max(int64(0), f.EndMs-f.StartMs)
	if p.DurationMs != nil {
		duration = *p.DurationMs
	}
	// Retained events own the span; encounter duration and scoring stay unchanged.
	// Use the latest timestamp even if the local clock moved backwards later.
	var span int64
	for _, e := range f.Events {
		if err := schemaNumber("event.offsetMs", e.TimeMs-f.StartMs, -maxSafe, maxSafe); err != nil {
			return nil, nil, err
		}
		span = max(span, e.TimeMs-f.StartMs)
	}
	if p.DurationMs != nil && span-*p.DurationMs > limits.MaxTailMs {
		return nil, nil, fmt.Errorf("browse: fight span exceeds tail limit")
	}
	raidMs, playerMs := resolution(duration, limits.BucketMs, 300), resolution(duration, limits.PlayerBucketMs, 120)
	buckets, playerBuckets := bucketCount(duration, raidMs), bucketCount(duration, playerMs)
	raid := [3][]int64{make([]int64, buckets), make([]int64, buckets), make([]int64, buckets)}
	rows := map[string]*playerTotals{}
	outsiders := map[string]bool{}
	for _, a := range in.Result.Roster {
		outsiders[a.ID] = true
	}
	for _, a := range in.Result.NightRoster() {
		delete(outsiders, a.ID)
	}
	for _, a := range f.Players {
		i, ok := index[a.ID]
		if !ok {
			// Only a known run player outside the night roster (never in a boss
			// fight) has no night index. A night member or an unknown player
			// missing here is corrupt input.
			if !outsiders[a.ID] {
				return nil, nil, fmt.Errorf("browse: fight player absent from roster")
			}
			continue
		}
		rows[a.ID] = newPlayer(i, playerBuckets)
	}
	unowned := map[string]bool{}
	for _, id := range f.Unowned {
		unowned[id] = true
	}
	credit := func(a model.Actor) *playerTotals {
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
				rows[""] = newPlayer(nil, playerBuckets)
			}
			return rows[""]
		}
		return nil
	}
	enemy := func(a model.Actor) bool {
		return !unowned[a.ID] && f.Owners[a.ID] == "" && (strings.HasPrefix(a.ID, "Creature-") || strings.HasPrefix(a.ID, "Vehicle-"))
	}
	enemies := map[string]*enemyTotals{}
	getEnemy := func(a model.Actor) *enemyTotals {
		name := a.Name
		if name == "" {
			name = "Unknown"
		}
		v := enemies[name]
		if v == nil {
			v = &enemyTotals{name: name}
			enemies[name] = v
		}
		return v
	}
	for _, e := range f.Events {
		k := 0
		if e.Kind == model.Heal {
			k = 1
		} else if e.Kind != model.Damage || e.Stream == model.SwingSource {
			continue
		}
		amount := effective(e)
		at := e.TimeMs - f.StartMs
		if at < 0 || buckets == 0 || playerBuckets == 0 {
			return nil, nil, fmt.Errorf("browse: measured event outside usable fight clock")
		}
		if row := credit(e.Src); row != nil {
			add(row, k, e, amount, at, raidMs, playerMs, raid)
		}
		if k == 0 {
			if row := credit(e.Dst); row != nil {
				add(row, 2, e, amount, at, raidMs, playerMs, raid)
			}
			if enemy(e.Dst) {
				getEnemy(e.Dst).taken += amount
			}
			if enemy(e.Src) {
				getEnemy(e.Src).done += amount
			}
		}
	}
	active, err := in.Activity.measure(f, in.Config, score.ActiveTimes)
	if err != nil {
		return nil, nil, fmt.Errorf("browse: %w", err)
	}
	for id, value := range active {
		// A run player outside the night roster has no row in this fight.
		if row := rows[id]; row != nil && value.Present {
			row.active = value.V
		}
	}
	deaths, err := deathRows(in, doc, f, roster, index, rows, span)
	if err != nil {
		return nil, nil, err
	}
	players := []any{}
	for _, a := range roster {
		if row := rows[a.ID]; row != nil {
			players = append(players, playerObject(row))
		}
	}
	playerCount := len(players)
	if row := rows[""]; row != nil {
		players = append(players, playerObject(row))
	}
	raidObj := object{}
	summary := object{"id": p.ID, "type": p.Type, "name": p.Name, "encounterId": ptr(p.EncounterID), "startMs": p.Start.TimeMs - doc.Start.TimeMs, "durationMs": ptr(p.DurationMs), "spanMs": span, "outcome": ptr(p.Outcome), "partial": p.Partial, "players": playerCount, "deaths": len(deaths), "hasSlice": true}
	for k, name := range metricNames {
		raidObj[name] = ints(raid[k])
		var total int64
		for _, n := range raid[k] {
			total += n
		}
		summary[name] = total
	}
	return object{"formatVersion": 2, "spanMs": span, "kind": "browseFight", "nightId": doc.NightID, "revision": doc.ContentHash, "fightId": p.ID, "bucketMs": raidMs, "buckets": buckets, "playerBucketMs": playerMs, "raid": raidObj, "players": players, "enemies": enemyRows(enemies), "deaths": deaths}, summary, nil
}
func bucketCount(duration, step int64) int {
	if duration <= 0 {
		return 0
	}
	return int((duration-1)/step + 1)
}
func resolution(duration, step int64, limit int) int64 {
	for bucketCount(duration, step) > limit {
		step *= 2
	}
	return step
}
func effective(e model.Event) int64 {
	over := e.Overkill
	if e.Kind == model.Heal {
		over = e.Overheal
	}
	n := max(int64(0), e.Amount.V)
	if over.Present {
		n = max(int64(0), n-max(int64(0), over.V))
	}
	return n
}

type enemyTotals struct {
	name        string
	taken, done int64
}

func enemyRows(m map[string]*enemyTotals) []any {
	ordered := []*enemyTotals{}
	for _, v := range m {
		ordered = append(ordered, v)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].taken != ordered[j].taken {
			return ordered[i].taken > ordered[j].taken
		}
		return ordered[i].name < ordered[j].name
	})
	out := []any{}
	for i, v := range ordered {
		if i == 30 {
			break
		}
		out = append(out, object{"name": v.name, "damageTaken": v.taken, "damageDone": v.done})
	}
	return out
}
