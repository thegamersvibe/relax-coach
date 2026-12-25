package result

import (
	"fmt"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

func validateDeath(d model.Death) error {
	switch d.Confidence {
	case "high", "medium", "low":
	default:
		return fmt.Errorf("result: unknown death confidence")
	}
	switch d.OwnerKind {
	case model.OwnerPlayer:
		if len(d.Owners) != 1 {
			return fmt.Errorf("result: player death owner requires one name")
		}
	case model.OwnerHealers:
		if len(d.Owners) == 0 {
			return fmt.Errorf("result: healers death owner requires names")
		}
	case model.OwnerNobody, model.OwnerUndecided:
		if len(d.Owners) != 0 {
			return fmt.Errorf("result: unowned death carries owners")
		}
	default:
		return fmt.Errorf("result: unknown death owner kind")
	}
	if d.Cause == model.CauseUnresolved {
		if d.OwnerKind != model.OwnerUndecided || d.SuggestedCause == model.CauseUnresolved {
			return fmt.Errorf("result: invalid unresolved death")
		}
	} else if d.SuggestedCause != "" {
		return fmt.Errorf("result: resolved death carries a suggestion")
	}
	if len(d.Evidence) > 20 {
		return fmt.Errorf("result: too many death evidence times")
	}
	return nil
}

func causeKey(cause string) (string, error) {
	switch cause {
	case model.CauseAvoidable:
		return "avoidable", nil
	case model.CauseUnhealed:
		return "unhealed", nil
	case model.CausePulledAggro:
		return "pulledAggro", nil
	case model.CauseLostBoss:
		return "tankLostBoss", nil
	case model.CauseUnavoidable:
		return "unavoidable", nil
	case model.CauseAfterWipe:
		return "afterWipeCall", nil
	case model.CauseUnresolved:
		return "unresolved", nil
	default:
		return "", fmt.Errorf("result: unknown death cause")
	}
}
func deathObject(d model.Death, f model.Fight) (object, error) {
	if err := validateDeath(d); err != nil {
		return nil, err
	}
	cause, err := causeKey(d.Cause)
	if err != nil {
		return nil, err
	}
	times := make([]any, 0, len(d.Evidence))
	for _, at := range d.Evidence {
		times = append(times, at-f.StartMs)
	}
	// Phase one retains R6's timestamp references, writes no composed sentence,
	// and has no summary counts. The required counts object is empty, not null.
	// Scoring 1.10.5: an unhealed death that charged nobody carries its
	// reason (model.Death.Note) as the evidence text; every other death null.
	var text any
	if d.Note != "" {
		text = d.Note
	}
	row := object{"fightId": d.FightID, "atMs": d.TimeMs - f.StartMs, "cause": cause, "confidence": d.Confidence, "ownerKind": d.OwnerKind, "owners": stringsArray(d.Owners), "evidence": object{"text": text, "counts": object{}, "atMs": times}}
	if d.Cause == model.CauseUnresolved {
		row["suggestedCause"] = nil
		if d.SuggestedCause != "" {
			key, err := causeKey(d.SuggestedCause)
			if err != nil {
				return nil, err
			}
			row["suggestedCause"] = key
		}
	}
	return row, nil
}
func deathBrief(d model.Death, f model.Fight) (object, error) {
	cause, err := causeKey(d.Cause)
	if err != nil {
		return nil, err
	}
	return object{"player": d.Player.Name, "atMs": d.TimeMs - f.StartMs, "cause": cause}, nil
}
func attachDeaths(root object, in Input, fights []model.Fight) error {
	byFight := map[string]model.Fight{}
	for _, f := range fights {
		byFight[f.ID] = f
	}
	// Wipe indices are local to each fight's ORIGINAL returned death slice. Never
	// sort that slice before resolving them, including equal-time deaths.
	grouped := map[string][]model.Death{}
	for _, d := range in.Deaths {
		grouped[d.FightID] = append(grouped[d.FightID], d)
	}
	sorted := append([]model.Death{}, in.Deaths...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].TimeMs < sorted[j].TimeMs })
	players := root["players"].(object)
	for _, d := range sorted {
		matched := false
		for _, p := range in.Roster {
			if p.ID == d.Player.ID && p.Name == d.Player.Name {
				matched = true
				break
			}
		}
		if !matched {
			return fmt.Errorf("result: death player identity differs from roster")
		}
		f, ok := byFight[d.FightID]
		if !ok {
			return fmt.Errorf("result: death references missing fight")
		}
		// Validate the original record even when its player will be projected out.
		row, err := deathObject(d, f)
		if err != nil {
			return err
		}
		p, ok := players[d.Player.Name].(object)
		if !ok {
			// A fight participant seen only on trash has no night row.
			// The original roster identity and fight reference were checked above.
			if in.Kind == model.RunRaid {
				continue
			}
			return fmt.Errorf("result: death references missing player")
		}
		if in.Kind == model.RunRaid {
			for _, owner := range d.Owners {
				present := false
				for _, member := range f.Players {
					if member.Name == owner {
						_, present = players[owner]
						break
					}
				}
				if !present {
					// Valid attribution can outlive the participant projection.
					// Do not blame an excluded actor or invent a replacement owner.
					d.Cause, d.Confidence, d.OwnerKind = model.CauseUnresolved, "low", model.OwnerUndecided
					d.Owners, d.SuggestedCause = nil, ""
					row, err = deathObject(d, f)
					if err != nil {
						return err
					}
					break
				}
			}
		}
		p["deaths"] = append(p["deaths"].([]any), row)
	}
	if in.Kind != model.RunRaid {
		return nil
	}
	summaries := map[string]model.Wipe{}
	for _, w := range in.Wipes {
		if w.FirstDeath < -1 {
			return fmt.Errorf("result: invalid first death index")
		}
		if _, ok := summaries[w.FightID]; ok {
			return fmt.Errorf("result: duplicate wipe summary")
		}
		f, ok := byFight[w.FightID]
		if !ok {
			// Dropped fights still validate against their original outcome.
			for _, original := range in.Fights {
				if original.ID == w.FightID && original.Boss && len(original.Players) == 0 && w.FirstDeath == -1 && len(w.Following) == 0 {
					f, ok = original, true
					break
				}
			}
		}
		if !ok || !f.Boss || !f.Success.Present || f.Success.V != 0 {
			return fmt.Errorf("result: summary references non-wipe")
		}
		// Retain even an omitted summary here to detect duplicate input.
		// Only the published fights below emit wipe rows.
		summaries[w.FightID] = w
	}
	wipes := []any{}
	for _, f := range fights {
		if !f.Boss || !f.Success.Present || f.Success.V != 0 {
			continue
		}
		row := object{"fightId": f.ID, "firstDeath": nil, "following": []any{}}
		if w, ok := summaries[f.ID]; ok && w.FirstDeath >= 0 {
			ds := grouped[f.ID]
			if w.FirstDeath >= len(ds) {
				return fmt.Errorf("result: invalid first death index")
			}
			first, err := deathBrief(ds[w.FirstDeath], f)
			if err != nil {
				return err
			}
			row["firstDeath"] = first
			following := []any{}
			for _, i := range w.Following {
				if i < 0 || i >= len(ds) || i == w.FirstDeath {
					return fmt.Errorf("result: invalid following death index")
				}
				d, err := deathBrief(ds[i], f)
				if err != nil {
					return err
				}
				following = append(following, d)
			}
			row["following"] = following
		}
		wipes = append(wipes, row)
	}
	root["wipes"] = wipes
	return nil
}
