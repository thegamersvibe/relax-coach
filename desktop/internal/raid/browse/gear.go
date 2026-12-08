package browse

import (
	"fmt"
	"log"
	"slices"
	"sort"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/cfg"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// GearExtra writes the first recorded equipment snapshot for each roster member.
// Register with Registry.Register(GearExtra{}) at the caller's composition point.
// Mapping reference: COMBATANT-INFO.md in field-map PR #84. Only item ID/level
// have typed meanings. Talents remain opaque decoder triples; slot is a zero-based
// list position, NOT an equipped-slot number. Stats stay unknown.
//
// Enchants are additive row keys, because the first site reader requires
// "enchant" and "tempEnchant" to be null: enchantId and tempEnchantId are the
// logged ids (enchantId 0 = the item has none; absent = not readable),
// enchantName is the rules file's display name, and equipSlot is the item's
// position in the recorded 19-entry list, which is its equipment slot.
// missingEnchant marks a worn slot the rules require an enchant on.
type GearExtra struct {
	// Enchants supplies the rules when a night is written. Nil marks nothing.
	Enchants func() cfg.EnchantRules
}

func (GearExtra) Kind() string { return "gear" }

// Write compares successive mapped projections (including reversions), not raw
// stats, enchant-like extras or auras. Multiple changes in a fight are combined;
// a talent-only change has no slots and talentsChanged=true. The first snapshot
// never changes. Fight.Combatants preserves the engine's source-line order.
func (g GearExtra) Write(night Night, fights []model.Fight) ([]ExtraObject, error) {
	out, err := writeStreamed(g, night, fights)
	if len(out) == 0 {
		return nil, err
	}
	return out, err
}

// Begin streams the night one fight at a time. Per player it keeps only the
// first snapshot's projection, the previous snapshot's item IDs/levels and
// talents (detached copies) and the change rows; Finish emits the one
// night-level object.
func (g GearExtra) Begin(night Night) FightStream {
	s := &gearStream{night: night, players: make([]gearPlayer, len(night.Players))}
	if g.Enchants != nil {
		s.enchants = g.Enchants()
	}
	for i := range s.players {
		s.players[i].changes = []any{}
	}
	return s
}

type gearPlayer struct {
	first    map[string]any
	previous model.Combatant
	changes  []any
}
type gearStream struct {
	night     Night
	players   []gearPlayer
	enchants  cfg.EnchantRules
	truncated bool
}

func (s *gearStream) Fight(fight model.Fight) ([]ExtraObject, error) {
	for index, player := range s.night.Players {
		st := &s.players[index]
		slots := map[int]bool{}
		talentsChanged := false
		for _, c := range fight.Combatants {
			if c.PlayerID != player.ID {
				continue
			}
			var clipped bool
			logged := c
			var positions []int
			c, positions, clipped = clipGearSnapshot(c)
			s.truncated = s.truncated || clipped
			for _, tuple := range c.Talents {
				for _, value := range tuple {
					if value < -maxSafe || value > maxSafe {
						return nil, fmt.Errorf("browse: invalid gear talent value")
					}
				}
			}
			if st.first == nil {
				st.first = gearFirst(index, fight.ID, c)
				gearEnchants(st.first["gear"].([]any), logged, positions, s.enchants)
			} else {
				previous := st.previous
				for slot := 0; slot < max(len(previous.Gear), len(c.Gear)); slot++ {
					if slot >= len(previous.Gear) || slot >= len(c.Gear) || previous.Gear[slot].ItemID != c.Gear[slot].ItemID || previous.Gear[slot].ItemLevel != c.Gear[slot].ItemLevel {
						slots[slot] = true
					}
				}
				talentsChanged = talentsChanged || !slices.Equal(previous.Talents, c.Talents)
			}
			st.previous = gearKeep(c)
		}
		if len(slots) > 0 || talentsChanged {
			ordered := make([]int, 0, len(slots))
			for slot := range slots {
				ordered = append(ordered, slot)
			}
			sort.Ints(ordered)
			// Earliest positions prioritize the first snapshot's slots. Its
			// clipped list is already <= 40, so a second 40-slot check is dead.
			if limit := len(st.first["gear"].([]any)); len(ordered) > limit {
				ordered = ordered[:limit]
				s.truncated = true
			}
			if len(ordered) == 0 && !talentsChanged {
				continue // The site rejects empty, talent-unchanged change rows.
			}
			changed := []any{}
			for _, slot := range ordered {
				changed = append(changed, slot)
			}
			st.changes = append(st.changes, map[string]any{"fightId": fight.ID, "slots": changed, "talentsChanged": talentsChanged})
		}
	}
	return nil, nil
}

func (s *gearStream) Finish() ([]ExtraObject, error) {
	players := []any{}
	for _, st := range s.players {
		if st.first != nil {
			st.first["changes"] = st.changes
			players = append(players, st.first)
		}
	}
	if len(players) == 0 {
		return nil, nil
	}
	value := map[string]any{"kind": "gear", "players": players}
	if s.truncated {
		// Site #20 admits the optional flag and shows a note; set it only for a
		// real clip so unclipped output keeps the original shape.
		value["truncated"] = true
		log.Print("browse: gear extra clipped to site limits")
	}
	return []ExtraObject{{Value: value}}, nil
}

// gearKeep detaches what the next comparison reads (item IDs/levels and
// talents) so the stream never retains a slice of a borrowed fight.
func gearKeep(c model.Combatant) model.Combatant {
	keep := model.Combatant{Talents: slices.Clone(c.Talents), Gear: make([]model.GearSlot, len(c.Gear))}
	for i, g := range c.Gear {
		keep.Gear[i] = model.GearSlot{ItemID: g.ItemID, ItemLevel: g.ItemLevel}
	}
	return keep
}

// clipGearSnapshot projects borrowed data without mutating it. Invalid items
// do not consume capacity; retain the earliest valid entries and compact their
// positions to satisfy the site's contiguous-list contract.
func clipGearSnapshot(c model.Combatant) (model.Combatant, []int, bool) {
	caps := wireSchema["gearLimits"].Fields
	talentCount := min(len(c.Talents), int(*caps["talents"].Max))
	clipped := talentCount < len(c.Talents)
	c.Talents = c.Talents[:talentCount]
	gearLimit := int(*caps["gear"].Max)
	gear := make([]model.GearSlot, 0, min(len(c.Gear), gearLimit))
	positions := make([]int, 0, cap(gear))
	for position, g := range c.Gear {
		if len(gear) == gearLimit {
			break
		}
		if validateRule(caps["itemId"], g.ItemID, "gear.itemId") != nil || validateRule(caps["itemLevel"], g.ItemLevel, "gear.itemLevel") != nil {
			continue
		}
		gear = append(gear, g)
		positions = append(positions, position)
	}
	clipped = clipped || len(gear) < len(c.Gear)
	c.Gear = gear
	return c, positions, clipped
}

// gearEnchants adds the enchant keys to the first snapshot's rows. logged is
// the snapshot as recorded and positions[i] is where row i sat in it, so a
// dropped item never shifts a mark onto its neighbour.
func gearEnchants(rows []any, logged model.Combatant, positions []int, rules cfg.EnchantRules) {
	layout := len(logged.Gear) == gearListEntries
	// An enchant id shares the item id's wire bound: both are client record ids.
	bound := wireSchema["gearLimits"].Fields["itemId"]
	check := rules.Check(logged)
	for i, row := range rows {
		row, position := row.(map[string]any), positions[i]
		if layout {
			row["equipSlot"] = position
		}
		permanent, temporary, ok := logged.Gear[position].Enchants()
		if !ok || (permanent != 0 && validateRule(bound, permanent, "gear.enchantId") != nil) || (temporary != 0 && validateRule(bound, temporary, "gear.tempEnchantId") != nil) {
			continue
		}
		row["enchantId"] = permanent
		if temporary != 0 {
			row["tempEnchantId"] = temporary
		}
		if name := rules.Name(permanent); name != "" {
			row["enchantName"] = name
		}
		if check.MissingPosition(position) {
			row["missingEnchant"] = true
		}
	}
}

// gearListEntries is the recorded list length whose positions are equipment
// slots (see cfg/enchants.go).
const gearListEntries = 19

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
