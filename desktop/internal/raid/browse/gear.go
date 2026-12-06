package browse

import (
	"fmt"
	"log"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// GearExtra writes the first recorded equipment snapshot for each roster member.
// Register with Registry.Register(GearExtra{}) at the caller's composition point.
// Mapping reference: COMBATANT-INFO.md in field-map PR #84. Only item ID/level
// have typed meanings. Talents remain opaque decoder triples; slot is a zero-based
// list position, NOT an equipped-slot number. Stats and enchants stay unknown.
type GearExtra struct{}

func (GearExtra) Kind() string { return "gear" }

// Write compares successive mapped projections (including reversions), not raw
// stats, enchant-like extras or auras. Multiple changes in a fight are combined;
// a talent-only change has no slots and talentsChanged=true. The first snapshot
// never changes. Fight.Combatants preserves the engine's source-line order.
func (GearExtra) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	players := []any{}
	truncated := false
	for index, player := range night.Players {
		var first map[string]any
		var previous model.Combatant
		changes := []any{}
		for _, fight := range fights {
			slots := map[int]bool{}
			talentsChanged := false
			for _, c := range fight.Combatants {
				if c.PlayerID != player.ID {
					continue
				}
				var clipped bool
				c, clipped = clipGearSnapshot(c)
				truncated = truncated || clipped
				for _, tuple := range c.Talents {
					for _, value := range tuple {
						if value < -maxSafe || value > maxSafe {
							return nil, fmt.Errorf("browse: invalid gear talent value")
						}
					}
				}
				if first == nil {
					first = gearFirst(index, fight.ID, c)
				} else {
					for slot := 0; slot < max(len(previous.Gear), len(c.Gear)); slot++ {
						if slot >= len(previous.Gear) || slot >= len(c.Gear) || previous.Gear[slot].ItemID != c.Gear[slot].ItemID || previous.Gear[slot].ItemLevel != c.Gear[slot].ItemLevel {
							slots[slot] = true
						}
					}
					talentsChanged = talentsChanged || !slices.Equal(previous.Talents, c.Talents)
				}
				previous = c
			}
			if len(slots) > 0 || talentsChanged {
				ordered := make([]int, 0, len(slots))
				for slot := range slots {
					ordered = append(ordered, slot)
				}
				sort.Ints(ordered)
				// Earliest positions prioritize the first snapshot's slots. Its
				// clipped list is already <= 40, so a second 40-slot check is dead.
				if limit := len(first["gear"].([]any)); len(ordered) > limit {
					ordered = ordered[:limit]
					truncated = true
				}
				if len(ordered) == 0 && !talentsChanged {
					continue // The site rejects empty, talent-unchanged change rows.
				}
				changed := []any{}
				for _, slot := range ordered {
					changed = append(changed, slot)
				}
				changes = append(changes, map[string]any{"fightId": fight.ID, "slots": changed, "talentsChanged": talentsChanged})
			}
		}
		if first != nil {
			first["changes"] = changes
			players = append(players, first)
		}
	}
	if len(players) == 0 {
		return nil, nil
	}
	value := map[string]any{"kind": "gear", "players": players}
	if truncated {
		// Site #20 admits the optional flag and shows a note; set it only for a
		// real clip so unclipped output keeps the original shape.
		value["truncated"] = true
		log.Print("browse: gear extra clipped to site limits")
	}
	return []ExtraObject{{Value: value}}, nil
}

// clipGearSnapshot projects borrowed data without mutating it. Invalid items
// do not consume capacity; retain the earliest valid entries and compact their
// positions to satisfy the site's contiguous-list contract.
func clipGearSnapshot(c model.Combatant) (model.Combatant, bool) {
	caps := wireSchema["gearLimits"].Fields
	talentCount := min(len(c.Talents), int(*caps["talents"].Max))
	clipped := talentCount < len(c.Talents)
	c.Talents = c.Talents[:talentCount]
	gearLimit := int(*caps["gear"].Max)
	gear := make([]model.GearSlot, 0, min(len(c.Gear), gearLimit))
	for _, g := range c.Gear {
		if len(gear) == gearLimit {
			break
		}
		if validateRule(caps["itemId"], g.ItemID, "gear.itemId") != nil || validateRule(caps["itemLevel"], g.ItemLevel, "gear.itemLevel") != nil {
			continue
		}
		gear = append(gear, g)
	}
	clipped = clipped || len(gear) < len(c.Gear)
	c.Gear = gear
	return c, clipped
}

func gearFirst(index int, fightID string, c model.Combatant) map[string]any {
	gear := []any{}
	for slot, g := range c.Gear {
		gear = append(gear, map[string]any{"slot": slot, "itemId": g.ItemID, "itemLevel": g.ItemLevel, "enchant": nil, "tempEnchant": nil})
	}
	var talents any
	if c.Talents != nil {
		tuples := []any{}
		for _, tuple := range c.Talents {
			tuples = append(tuples, []any{tuple[0], tuple[1], tuple[2]})
		}
		talents = tuples
	}
	return map[string]any{"player": index, "fromFight": fightID, "stats": nil, "talents": talents, "gear": gear}
}
