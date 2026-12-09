package browse

import "sort"

// pullRow is a snapshot-only row: a buff of the pull id set, outside the
// ticked list rows, that a member's COMBATANT_INFO snapshot lists and for
// which no aura event or ticked snapshot wrote that member's row. 1.9.5
// wrote no such row; it is an addition only.
type pullRow struct {
	player int // night player index
	key    auraKey
	name   string // the spell's name when the row needs a new spells entry
	row    object // the finished row; its spell index is set when it is placed
}

// addPullRows returns v (1.9.5's object for the fight, already clipped as
// 1.9.5 clips it) plus the snapshot-only rows that fit the room every cap
// leaves: a snapshot-only row never displaces a row, spell, interval, player
// or cell of v. Rows are taken in a fixed order (auraBetter, then night player
// order, then spell id and kind); a row that would go over a count cap
// (playerAuras, totalAuras, spells, auraIntervals, totalIntervals) or whose
// member v no longer lists is left out, and while the part exceeds the byte
// caps the lower-ranked half of the remaining rows is left out. Any row left
// out marks the result truncated. v is not modified.
func addPullRows(v object, rows []pullRow, rawCap, gzipCap int) (object, error) {
	if len(rows) == 0 {
		return v, nil
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := auraWeight(rows[i].row), auraWeight(rows[j].row)
		if a != b {
			return auraBetter(a, b)
		}
		if rows[i].player != rows[j].player {
			return rows[i].player < rows[j].player
		}
		if rows[i].key.id != rows[j].key.id {
			return rows[i].key.id < rows[j].key.id
		}
		return rows[i].key.kind < rows[j].key.kind
	})
	groups := map[int]int{} // night player index -> v's rows for that member
	for _, g := range v["players"].([]any) {
		group := g.(object)
		groups[group["player"].(int)] = len(group["auras"].([]any))
	}
	total, intervals := 0, 0
	for _, g := range auraGroups(v) {
		for _, a := range g.(object)["auras"].([]any) {
			total++
			pairs, _ := a.(object)["intervals"].([]any)
			intervals += len(pairs) / 2
		}
	}
	spells := map[auraKey]bool{}
	for _, s := range v["spells"].([]any) {
		e := s.([]any)
		spells[auraKey{e[0].(int64), e[2].(string)}] = true
	}
	known := len(spells)
	kept, clipped := []pullRow{}, false
	for _, r := range rows {
		count, member := groups[r.player]
		pairs, _ := r.row["intervals"].([]any)
		n := len(pairs) / 2
		if !member || count >= auraCap("playerAuras") || total >= auraCap("totalAuras") || n > auraCap("auraIntervals") || intervals+n > auraCap("totalIntervals") || (!spells[r.key] && known >= auraCap("spells")) {
			clipped = true
			continue
		}
		if !spells[r.key] {
			spells[r.key] = true
			known++
		}
		groups[r.player]++
		total++
		intervals += n
		kept = append(kept, r)
	}
	for {
		out := withPullRows(v, kept)
		if clipped {
			out["truncated"] = true
		}
		part, _, err := makePart(document{}, "", out)
		if err != nil {
			return nil, err
		}
		if len(part.JSON) <= rawCap && len(part.Gzip) <= gzipCap {
			return out, nil
		}
		if len(kept) == 0 {
			// Only the truncated mark itself is over: v already fits.
			return v, nil
		}
		kept, clipped = kept[:len(kept)/2], true
	}
}

// withPullRows is a copy of v with rows placed: their new spells entries
// join the spells list in (id, kind) order, every spell index is remapped
// (an order-preserving map, so v's row, enemy and cell order stays), and each
// member's rows stay in spell order. v and its rows are not modified.
func withPullRows(v object, rows []pullRow) object {
	type entry struct {
		key   auraKey
		value []any
		old   int // index in v's spells; -1 for a new entry
	}
	entries := []entry{}
	have := map[auraKey]bool{}
	for i, s := range v["spells"].([]any) {
		e := s.([]any)
		key := auraKey{e[0].(int64), e[2].(string)}
		entries = append(entries, entry{key, e, i})
		have[key] = true
	}
	for _, r := range rows {
		if !have[r.key] {
			have[r.key] = true
			entries = append(entries, entry{r.key, []any{r.key.id, r.name, r.key.kind}, -1})
		}
	}
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].key.id != entries[j].key.id {
			return entries[i].key.id < entries[j].key.id
		}
		return entries[i].key.kind < entries[j].key.kind
	})
	remap, index, spells := map[int]int{}, map[auraKey]int{}, []any{}
	for i, e := range entries {
		if e.old >= 0 {
			remap[e.old] = i
		}
		index[e.key] = i
		spells = append(spells, e.value)
	}
	moved := func(row object) object {
		c := make(object, len(row))
		for k, x := range row {
			c[k] = x
		}
		if s, ok := row["spell"].(int); ok {
			c["spell"] = remap[s]
		}
		return c
	}
	byPlayer := map[int][]pullRow{}
	for _, r := range rows {
		byPlayer[r.player] = append(byPlayer[r.player], r)
	}
	copyGroups := func(groups []any, add bool) []any {
		out := []any{}
		for _, g := range groups {
			group := moved(g.(object))
			list := []any{}
			for _, a := range group["auras"].([]any) {
				list = append(list, moved(a.(object)))
			}
			if add {
				for _, r := range byPlayer[group["player"].(int)] {
					row := moved(r.row)
					row["spell"] = index[r.key]
					list = append(list, row)
				}
				sort.SliceStable(list, func(i, j int) bool { return list[i].(object)["spell"].(int) < list[j].(object)["spell"].(int) })
			}
			group["auras"] = list
			out = append(out, group)
		}
		return out
	}
	out := make(object, len(v))
	for k, x := range v {
		out[k] = x
	}
	out["spells"] = spells
	out["players"] = copyGroups(v["players"].([]any), true)
	out["enemies"] = copyGroups(v["enemies"].([]any), false)
	for _, name := range []string{"consumables", "raidBuffs"} {
		list := []any{}
		for _, c := range v[name].([]any) {
			list = append(list, moved(c.(object)))
		}
		out[name] = list
	}
	return out
}
