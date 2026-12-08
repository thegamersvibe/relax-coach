package cfg

import (
	"fmt"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Enchants is enchants.json: the worn slots that must carry a permanent enchant.
type Enchants struct {
	Metadata
	EnchantableSlots []string       `json:"enchantable_slots"`
	KnownEnchants    []KnownEnchant `json:"known_enchants"`
}

// KnownEnchant names an enchant id for display. It never decides the check.
type KnownEnchant struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// combatantGearEntries is the length of the gear list the positions below were
// checked on. A list of any other length is not read.
const combatantGearEntries = 19

// enchantSlotOrder is every slot a rules file may list, in the order reports
// use, with its position in the COMBATANT_INFO gear list. The off hand is
// absent on purpose: the log does not say whether that item can be enchanted.
var enchantSlotOrder = []struct {
	name     string
	position int
}{
	{"head", 0}, {"neck", 1}, {"shoulder", 2}, {"back", 14}, {"chest", 4}, {"wrist", 8},
	{"hands", 9}, {"legs", 6}, {"feet", 7}, {"main_hand", 15},
}

func (c *Config) validateEnchants() error {
	seen := map[string]bool{}
	for i, name := range c.Enchants.EnchantableSlots {
		known := false
		for _, slot := range enchantSlotOrder {
			known = known || slot.name == name
		}
		if !known || seen[name] {
			return fmt.Errorf("enchants.json: enchantable_slots[%d]: unknown/duplicate slot %q", i, name)
		}
		seen[name] = true
	}
	ids := map[int64]bool{}
	for i, e := range c.Enchants.KnownEnchants {
		if err := checkFields(fmt.Sprintf("enchants.json: known_enchants[%d].", i),
			fieldCheck{"id", e.ID <= 0 || ids[e.ID]}, fieldCheck{"name", !nonblank(e.Name) || len(e.Name) > 80}); err != nil {
			return err
		}
		ids[e.ID] = true
	}
	return nil
}

// EnchantRules is the detached, read-only form of enchants.json. The zero
// value checks nothing.
type EnchantRules struct {
	positions []int
	names     []string
	known     map[int64]string
}

// EnchantRules returns the configured check.
func (c *Config) EnchantRules() EnchantRules {
	c = c.readOnly()
	var r EnchantRules
	for _, slot := range enchantSlotOrder {
		for _, name := range c.Enchants.EnchantableSlots {
			if name == slot.name {
				r.positions, r.names = append(r.positions, slot.position), append(r.names, slot.name)
			}
		}
	}
	if len(c.Enchants.KnownEnchants) > 0 {
		r.known = make(map[int64]string, len(c.Enchants.KnownEnchants))
		for _, e := range c.Enchants.KnownEnchants {
			r.known[e.ID] = e.Name
		}
	}
	return r
}

// EnchantCheck is one player's snapshot against the rules.
type EnchantCheck struct {
	// Measured is false when no slot is configured, the gear list is not the
	// known 19-entry layout, or a worn required item's enchant field is
	// unreadable. A readable snapshot is measured even when the required
	// slots are empty.
	Measured bool
	Required []string // required slots, in report order
	Missing  []string // those empty or without a permanent enchant
	missing  []int    // gear positions of worn required items without one
}

// MissingPosition reports whether the gear-list position is a worn required
// slot without a permanent enchant. An empty slot has no item to mark.
func (e EnchantCheck) MissingPosition(position int) bool {
	for _, p := range e.missing {
		if p == position {
			return true
		}
	}
	return false
}

// Check reads one COMBATANT_INFO snapshot. An empty required slot is missing,
// like an unenchanted item there, and a temporary enchant (oil, stone, poison)
// never stands in for a permanent one.
func (r EnchantRules) Check(c model.Combatant) EnchantCheck {
	var out EnchantCheck
	if len(r.positions) == 0 || len(c.Gear) != combatantGearEntries {
		return out
	}
	for i, position := range r.positions {
		g := c.Gear[position]
		if g.ItemID == 0 {
			out.Required, out.Missing = append(out.Required, r.names[i]), append(out.Missing, r.names[i])
			continue
		}
		permanent, _, ok := g.Enchants()
		if !ok {
			return EnchantCheck{}
		}
		out.Required = append(out.Required, r.names[i])
		if permanent == 0 {
			out.Missing, out.missing = append(out.Missing, r.names[i]), append(out.missing, position)
		}
	}
	out.Measured = len(out.Required) > 0
	if !out.Measured {
		return EnchantCheck{}
	}
	return out
}

// Name returns the display name of a listed enchant id, or "".
func (r EnchantRules) Name(id int64) string { return r.known[id] }
