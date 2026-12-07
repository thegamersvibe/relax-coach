package browse

import "sort"

// Clip only owned projection data. Prioritize uptime, observations, then the
// earliest stored interval; stable wire order breaks remaining ties.
type auraImportance struct {
	uptime  int64
	samples int
	first   int64
}

func auraWeight(row object) auraImportance {
	r := auraImportance{row["uptimeMs"].(int64), row["applications"].(int), maxSafe}
	if pairs, ok := row["intervals"].([]any); ok && len(pairs) > 0 {
		r.first = pairs[0].(int64)
	}
	return r
}
func auraBetter(a, b auraImportance) bool {
	if a.uptime != b.uptime {
		return a.uptime > b.uptime
	}
	if a.samples != b.samples {
		return a.samples > b.samples
	}
	return a.first < b.first
}
func addAuraWeight(a, b auraImportance) auraImportance {
	// Rank totals saturate; they are never published as measured values.
	a.uptime += min(maxSafe-a.uptime, b.uptime)
	a.samples += b.samples
	a.first = min(a.first, b.first)
	return a
}
func auraGroupWeight(row object) auraImportance {
	rank := auraImportance{first: maxSafe}
	for _, a := range row["auras"].([]any) {
		rank = addAuraWeight(rank, auraWeight(a.(object)))
	}
	return rank
}
func auraCap(name string) int { return int(*wireSchema["aurasLimits"].Fields[name].Max) }

// Nil means unchanged. Selected indices retain their original wire ordering.
func auraSelection(n, cap int, weight func(int) auraImportance) []bool {
	return auraReservedSelection(n, cap, nil, weight)
}

// On equal weight a reserved index ranks first; nil reserves nothing.
func auraReservedSelection(n, cap int, reserved []bool, weight func(int) auraImportance) []bool {
	if n <= cap {
		return nil
	}
	order := make([]int, n)
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := weight(order[i]), weight(order[j])
		if a != b || reserved == nil {
			return auraBetter(a, b)
		}
		return reserved[order[i]] && !reserved[order[j]]
	})
	keep := make([]bool, n)
	for _, i := range order[:cap] {
		keep[i] = true
	}
	return keep
}
func auraFilter(rows []any, keep []bool) []any {
	if keep == nil {
		return rows
	}
	out := []any{}
	for i, r := range rows {
		if keep[i] {
			out = append(out, r)
		}
	}
	return out
}
func clipAuraGroups(rows []any, cap int) ([]any, bool) {
	keep := auraSelection(len(rows), cap, func(i int) auraImportance { return auraGroupWeight(rows[i].(object)) })
	return auraFilter(rows, keep), keep != nil
}
func clipAuraRows(groups []any, cap int) bool {
	rows := []any{}
	for _, g := range groups {
		rows = append(rows, g.(object)["auras"].([]any)...)
	}
	keep := auraSelection(len(rows), cap, func(i int) auraImportance { return auraWeight(rows[i].(object)) })
	if keep == nil {
		return false
	}
	offset := 0
	for _, g := range groups {
		group := g.(object)
		old := group["auras"].([]any)
		group["auras"] = auraFilter(old, keep[offset:offset+len(old)])
		offset += len(old)
	}
	return true
}
func auraGroups(v object) []any {
	return append(append([]any{}, v["players"].([]any)...), v["enemies"].([]any)...)
}
func clipAuraSpells(v object, cap int) bool {
	spells := v["spells"].([]any)
	weights := make([]auraImportance, len(spells))
	for i := range weights {
		weights[i].first = maxSafe
	}
	for _, g := range auraGroups(v) {
		for _, a := range g.(object)["auras"].([]any) {
			row := a.(object)
			s := row["spell"].(int)
			weights[s] = addAuraWeight(weights[s], auraWeight(row))
		}
	}
	// Reserve a configured consumable cell's (id, BUFF) entry: it ranks with
	// the best entry sharing its ID and ahead of it on ties, so whenever any
	// entry with that ID survives, the BUFF survives too and the cell keeps its
	// label. If none survives, the cell is marked with droppedSpellId below; a
	// cell is never left in the "not configured" shape (null spell, no marker).
	reserved := make([]bool, len(spells))
	for _, c := range v["consumables"].([]any) {
		if s, ok := c.(object)["spell"].(int); ok {
			reserved[s] = true
		}
	}
	best := map[any]auraImportance{}
	for i, s := range spells {
		id := s.([]any)[0]
		if b, ok := best[id]; !ok || auraBetter(weights[i], b) {
			best[id] = weights[i]
		}
	}
	rank := make([]auraImportance, len(spells))
	for i, s := range spells {
		rank[i] = weights[i]
		if reserved[i] {
			rank[i] = best[s.([]any)[0]]
		}
	}
	keep := auraReservedSelection(len(spells), cap, reserved, func(i int) auraImportance { return rank[i] })
	if keep == nil {
		return false
	}
	remap := map[int]int{}
	next := []any{}
	retainedIDs := map[any]bool{}
	for old, s := range spells {
		if keep[old] {
			remap[old] = len(next)
			next = append(next, s)
			retainedIDs[s.([]any)[0]] = true
		}
	}
	v["spells"] = next
	for _, g := range auraGroups(v) {
		group := g.(object)
		rows := []any{}
		for _, a := range group["auras"].([]any) {
			row := a.(object)
			if s, ok := remap[row["spell"].(int)]; ok {
				row["spell"] = s
				rows = append(rows, row)
			}
		}
		group["auras"] = rows
	}
	for _, c := range v["consumables"].([]any) {
		cell := c.(object)
		if old, ok := cell["spell"].(int); ok {
			if s, ok := remap[old]; ok {
				cell["spell"] = s
			} else {
				// droppedSpellId names only a truly dropped ID, never one
				// that survives as another aura type (e.g. a DEBUFF). The
				// reservation above makes that case unreachable for a cell.
				if id := spells[old].([]any)[0]; !retainedIDs[id] {
					cell["droppedSpellId"] = id
				}
				cell["spell"], cell["state"] = nil, "unknown"
			}
		}
	}
	coverage := []any{}
	for _, r := range v["raidBuffs"].([]any) {
		row := r.(object)
		if s, ok := remap[row["spell"].(int)]; ok {
			row["spell"] = s
			coverage = append(coverage, row)
		}
	}
	v["raidBuffs"] = coverage
	return true
}
func bindAuraCoverage(v object) {
	players := map[int]bool{}
	for _, p := range v["players"].([]any) {
		players[p.(object)["player"].(int)] = true
	}
	cells := []any{}
	for _, c := range v["consumables"].([]any) {
		if players[c.(object)["player"].(int)] {
			cells = append(cells, c)
		}
	}
	v["consumables"] = cells
	for _, r := range v["raidBuffs"].([]any) {
		row := r.(object)
		missing := []any{}
		for _, p := range row["missing"].([]any) {
			if players[p.(int)] {
				missing = append(missing, p)
			}
		}
		row["missing"], row["of"], row["have"] = missing, len(players), len(players)-len(missing)
	}
}

// Keep the longest spans, then earliest spans, and restore chronological order.
// Measured uptime/applications are retained; truncated marks incomplete detail.
func clipAuraIntervals(groups []any, cap int) bool {
	type interval struct {
		row      object
		from, to int64
	}
	all := []interval{}
	for _, g := range groups {
		for _, a := range g.(object)["auras"].([]any) {
			row := a.(object)
			pairs, _ := row["intervals"].([]any)
			for i := 0; i < len(pairs); i += 2 {
				all = append(all, interval{row, pairs[i].(int64), pairs[i+1].(int64)})
			}
		}
	}
	keep := auraSelection(len(all), cap, func(i int) auraImportance { return auraImportance{uptime: all[i].to - all[i].from, first: all[i].from} })
	if keep == nil {
		return false
	}
	// Clear each array once; nil legacy detail remains nil.
	for _, g := range groups {
		for _, a := range g.(object)["auras"].([]any) {
			row := a.(object)
			if row["intervals"] != nil {
				row["intervals"] = []any{}
			}
		}
	}
	for i, p := range all {
		if keep[i] {
			p.row["intervals"] = append(p.row["intervals"].([]any), p.from, p.to)
		}
	}
	return true
}
func clipAuras(v object) {
	clipped := false
	players, changed := clipAuraGroups(v["players"].([]any), min(auraCap("players"), auraCap("missing"), auraCap("consumables")/len(auraPolicy.Categories)))
	v["players"] = players
	clipped = clipped || changed
	enemies, changed := clipAuraGroups(v["enemies"].([]any), auraCap("enemies"))
	v["enemies"] = enemies
	clipped = clipped || changed
	for _, p := range players {
		if clipAuraRows([]any{p}, auraCap("playerAuras")) {
			clipped = true
		}
	}
	for _, e := range enemies {
		if clipAuraRows([]any{e}, auraCap("enemyAuras")) {
			clipped = true
		}
	}
	if clipAuraRows(auraGroups(v), auraCap("totalAuras")) {
		clipped = true
	}
	if clipAuraSpells(v, auraCap("spells")) {
		clipped = true
	}
	bindAuraCoverage(v)
	coverage := v["raidBuffs"].([]any)
	keep := auraSelection(len(coverage), auraCap("raidBuffs"), func(i int) auraImportance { return auraImportance{samples: coverage[i].(object)["have"].(int)} })
	v["raidBuffs"] = auraFilter(coverage, keep)
	clipped = clipped || keep != nil
	groups := auraGroups(v)
	for _, g := range groups {
		for _, a := range g.(object)["auras"].([]any) {
			if clipAuraIntervals([]any{object{"auras": []any{a}}}, auraCap("auraIntervals")) {
				clipped = true
			}
		}
	}
	if clipAuraIntervals(groups, auraCap("totalIntervals")) {
		clipped = true
	}
	if clipped {
		v["truncated"] = true
	}
}

// Byte ceilings are additional caps. Reduce the least useful rows, then unused
// spell/coverage metadata, then empty players. Only an unrepresentable minimum
// payload errors; the shared extras dispatcher isolates that failure.
func fitAuraBytes(v object, rawCap, gzipCap int) error {
	for {
		part, _, err := makePart(document{}, "", v)
		if err != nil {
			return err
		}
		if len(part.JSON) <= rawCap && len(part.Gzip) <= gzipCap {
			return nil
		}
		v["truncated"] = true
		groups := auraGroups(v)
		count := 0
		for _, g := range groups {
			count += len(g.(object)["auras"].([]any))
		}
		if count > 0 {
			clipAuraRows(groups, count/2)
			continue
		}
		if n := len(v["spells"].([]any)); n > 0 {
			clipAuraSpells(v, n/2)
			continue
		}
		if n := len(v["players"].([]any)); n > 0 {
			v["players"], _ = clipAuraGroups(v["players"].([]any), n/2)
			bindAuraCoverage(v)
			continue
		}
		if n := len(v["enemies"].([]any)); n > 0 {
			v["enemies"], _ = clipAuraGroups(v["enemies"].([]any), n/2)
			continue
		}
		return ErrLimit
	}
}
