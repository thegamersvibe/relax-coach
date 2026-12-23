package browse

import (
	"fmt"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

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
		parts := []any{}
		for _, p := range s.ExcludedParts() {
			// As the night file (COMPILED D21): mana is never listed; its
			// state stays visible as parts.mana: null.
			if p != "mana" {
				parts = append(parts, p)
			}
		}
		if len(parts) > 0 {
			max := int64(5)
			rule := wireRule{Kind: "array", Max: &max, Items: &wireRule{Kind: "string", Enum: []string{"output", "activity", "mechanics", "utility", "preparation"}}}
			if err := validateRule(rule, parts, "browse.players.excludedParts"); err != nil {
				return err
			}
			player["excludedParts"] = parts
		}
		if s.UnrankedReason != "" {
			// The same closed, name-free list as the night writer, and only on
			// an unranked row: a ranked row has no reason.
			if !model.KnownUnrankedReason(s.UnrankedReason) {
				return fmt.Errorf("browse: unknown unranked reason")
			}
			if s.Rank.Present {
				return fmt.Errorf("browse: unranked reason on a ranked row")
			}
			if err := validateRule(wireRule{Ref: "text"}, s.UnrankedReason, "browse.players.unrankedReason"); err != nil {
				return err
			}
			player["unrankedReason"] = s.UnrankedReason
		}
	}
	return nil
}
