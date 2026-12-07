package browse

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

func (w Auras) coverage(f model.Fight, n Night, players []any, spells map[auraKey]int) ([]any, []any) {
	casts := map[string]map[int64]bool{}
	for _, e := range f.Events {
		// A retained tail does not turn an after-combat potion into in-fight use.
		if e.Kind == model.CastSuccess && e.TimeMs >= f.StartMs && e.TimeMs <= f.EndMs {
			if casts[e.Src.ID] == nil {
				casts[e.Src.ID] = map[int64]bool{}
			}
			casts[e.Src.ID][e.SpellID] = true
		}
	}
	// Coverage needs positive overlap of the full (pre-clip) intervals with the
	// combat window; a buff seen only in the retained tail is not fight evidence.
	combatEnd := f.EndMs - f.StartMs
	seen := map[int]map[int]bool{}
	for _, value := range players {
		p := value.(object)
		index := p["player"].(int)
		seen[index] = map[int]bool{}
		for _, row := range p["auras"].([]any) {
			a := row.(object)
			pairs, _ := a["intervals"].([]any)
			for i := 0; i+1 < len(pairs); i += 2 {
				if pairs[i].(int64) < combatEnd && pairs[i+1].(int64) > 0 {
					seen[index][a["spell"].(int)] = true
				}
			}
		}
	}
	grid := []any{}
	for _, value := range players {
		index := value.(object)["player"].(int)
		for _, category := range auraPolicy.Categories {
			state := "unknown"
			var spell any
			for _, r := range w.consumables {
				if !r.Ticked || r.Category != category {
					continue
				}
				s := spells[auraKey{r.SpellID, "BUFF"}]
				if spell == nil {
					spell = s
					if !f.Partial && category != "weapon_treatment" && category != "reagent" && category != "other" {
						state = "none"
					}
				}
				switch category {
				case "potion", "weapon_treatment":
					if casts[n.Players[index].ID][r.SpellID] {
						spell = s
						state = "used"
					}
				case "reagent": // bags/reagents cannot be inferred from a combat log
				default:
					if seen[index][s] {
						spell = s
						state = "active"
					}
				}
				if state == "active" || state == "used" {
					break
				}
			}
			grid = append(grid, object{"player": index, "category": category, "spell": spell, "state": state})
		}
	}
	coverage := []any{}
	for _, r := range w.raidBuffs {
		if !r.Ticked {
			continue
		}
		s := spells[auraKey{r.SpellID, "BUFF"}]
		missing := []any{}
		for _, value := range players {
			index := value.(object)["player"].(int)
			if !seen[index][s] {
				missing = append(missing, index)
			}
		}
		coverage = append(coverage, object{"spell": s, "have": len(players) - len(missing), "of": len(players), "missing": missing})
	}
	return grid, coverage
}
