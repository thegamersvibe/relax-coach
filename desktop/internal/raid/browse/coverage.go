package browse

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// Validate the opt-in extension separately from the shipped strict base schema,
// like IncludeSpecs. No site mirror changes are needed until its reader ships.
func appendCoverageDetail(value object, scores []model.NightScore, roster []model.Actor) error {
	byID := map[string]model.NightScore{}
	for _, s := range scores {
		byID[s.PlayerID] = s
	}
	for i, a := range roster {
		s := byID[a.ID]
		player := value["players"].([]any)[i].(object)
		if excluded := s.ExcludedParts(); len(excluded) > 0 {
			parts := []any{}
			for _, p := range excluded {
				parts = append(parts, p)
			}
			max := int64(5)
			rule := wireRule{Kind: "array", Max: &max, Items: &wireRule{Kind: "string", Enum: []string{"output", "activity", "mechanics", "utility", "preparation"}}}
			if err := validateRule(rule, parts, "browse.players.excludedParts"); err != nil {
				return err
			}
			player["excludedParts"] = parts
		}
		if s.UnrankedReason != "" {
			if err := validateRule(wireRule{Ref: "text"}, s.UnrankedReason, "browse.players.unrankedReason"); err != nil {
				return err
			}
			player["unrankedReason"] = s.UnrankedReason
		}
	}
	return nil
}
