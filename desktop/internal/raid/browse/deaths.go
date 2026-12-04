package browse

import (
	"fmt"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/death"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"sort"
)

func deathRows(in Input, doc document, f model.Fight, roster []model.Actor, index map[string]int, rows map[string]*playerTotals, duration int64) ([]any, error) {
	type key struct {
		id string
		at int64
	}
	recaps := map[key][][]model.Event{}
	for _, r := range death.Recaps(f, in.DeathWindowMs) {
		k := key{r.PlayerID, r.TimeMs - f.StartMs}
		recaps[k] = append(recaps[k], r.Events)
	}
	nameIndex := map[string]int{}
	for i, p := range roster {
		nameIndex[p.Name] = i
	}
	out := []any{}
	for _, p := range roster {
		for _, d := range doc.Players[p.Name].Deaths {
			if d.FightID != f.ID {
				continue
			}
			row := rows[p.ID]
			if row == nil || d.AtMs < 0 || d.AtMs > duration {
				return nil, fmt.Errorf("browse: death outside fight slice")
			}
			row.deaths++
			owners := []any{}
			for _, name := range d.Owners {
				i, ok := nameIndex[name]
				if !ok {
					return nil, fmt.Errorf("browse: death owner absent from roster")
				}
				owners = append(owners, i)
			}
			recap := []any{}
			k := key{p.ID, d.AtMs}
			if queue := recaps[k]; len(queue) > 0 {
				for _, e := range queue[0] {
					if e.Kind != model.Damage && e.Kind != model.Heal {
						continue
					}
					if e.TimeMs > f.StartMs+d.AtMs {
						continue
					} // backward-clock rows cannot be a pre-death recap
					kind := "damage"
					if e.Kind == model.Heal {
						kind = "heal"
					}
					source := e.Src.Name
					if source == "" {
						source = "Unknown"
					}
					var hp, hpMax, over any
					if in.AdvancedLogging && e.InfoUnit == p.ID && e.HP.Present && e.HPMax.Present && e.HP.V >= 0 && e.HP.V <= e.HPMax.V {
						hp = e.HP.V
						hpMax = e.HPMax.V
					}
					if e.Kind == model.Damage && e.Overkill.Present {
						over = max(int64(0), e.Overkill.V)
					}
					recap = append(recap, object{"dMs": e.TimeMs - f.StartMs - d.AtMs, "kind": kind, "source": source, "spellId": e.SpellID, "spell": spellName(e), "amount": max(int64(0), e.Amount.V), "overkill": over, "crit": e.Crit, "hp": hp, "hpMax": hpMax})
				}
				recaps[k] = queue[1:]
			}
			drow := object{"player": index[p.ID], "atMs": d.AtMs, "cause": d.Cause, "confidence": d.Confidence, "ownerKind": d.OwnerKind, "owners": owners, "recap": recap}
			if d.Cause == "unresolved" {
				drow["suggestedCause"] = ptr(d.SuggestedCause)
			}
			out = append(out, drow)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].(object)["atMs"].(int64) < out[j].(object)["atMs"].(int64) })
	return out, nil
}
