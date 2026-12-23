package cfg

import (
	"fmt"
	"maps"
	"slices"
	"strings"
)

// HealerSupport is healer-support.json (scoring 1.10.5 section 4): the data
// healer Utility reads. Dispel spells name the debuff types they remove; an
// aura's type is learned in the pull only from a removal that pins it to one
// type. ClassTypes says which types a healer of a class can remove. Mana
// cooldowns and battle rezzes carry their cooldowns.
type HealerSupport struct {
	Metadata
	DispelSpells  []DispelSpell       `json:"dispel_spells"`
	ClassTypes    map[string][]string `json:"class_types"`
	ManaCooldowns []ManaCooldown      `json:"mana_cooldowns"`
	// ManaEvidenceSpellIDs: energize spells counted as evidence only
	// (mana_spring_others), never as points.
	ManaEvidenceSpellIDs []int64     `json:"mana_evidence_spell_ids"`
	BattleRez            []BattleRez `json:"battle_rez"`
	// ManaRecovery: the recoveries a dry healer can use (scoring 1.10.5
	// section 13.3), each with its cooldown group: the spells that log a
	// use and the bag items that are its stock.
	ManaRecovery []ManaRecovery `json:"mana_recovery"`
}

type DispelSpell struct {
	SpellID int64    `json:"spell_id"`
	Name    string   `json:"name"`
	Types   []string `json:"types"`
}

type ManaCooldown struct {
	ID          string `json:"id"`
	Class       string `json:"class"`
	CastSpellID int64  `json:"cast_spell_id"`
	// EnergizeSpellIDs: the energize lines that return its mana.
	EnergizeSpellIDs []int64 `json:"energize_spell_ids"`
	CooldownMs       int64   `json:"cooldown_ms"`
	// OthersOnly: a cast on the caster himself is not a use.
	OthersOnly bool `json:"others_only"`
}

type ManaRecovery struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	SpellIDs   []int64 `json:"spell_ids"`
	ItemIDs    []int64 `json:"item_ids"`
	CooldownMs int64   `json:"cooldown_ms"`
}

type BattleRez struct {
	SpellID    int64  `json:"spell_id"`
	Class      string `json:"class"`
	CooldownMs int64  `json:"cooldown_ms"`
}

// The debuff types a dispel spell can name.
var dispelTypes = []string{"magic", "curse", "disease", "poison"}

// DispelTypes returns the types a dispel spell removes (nil: not a dispel
// spell of the file).
func (h HealerSupport) DispelTypes(spellID int64) []string {
	for _, s := range h.DispelSpells {
		if s.SpellID == spellID {
			return s.Types
		}
	}
	return nil
}

func (h HealerSupport) clone() HealerSupport {
	out := h
	out.DispelSpells = slices.Clone(h.DispelSpells)
	for i := range out.DispelSpells {
		out.DispelSpells[i].Types = slices.Clone(out.DispelSpells[i].Types)
	}
	out.ClassTypes = maps.Clone(h.ClassTypes)
	for k, v := range out.ClassTypes {
		out.ClassTypes[k] = slices.Clone(v)
	}
	out.ManaCooldowns = slices.Clone(h.ManaCooldowns)
	for i := range out.ManaCooldowns {
		out.ManaCooldowns[i].EnergizeSpellIDs = slices.Clone(out.ManaCooldowns[i].EnergizeSpellIDs)
	}
	out.ManaEvidenceSpellIDs = slices.Clone(h.ManaEvidenceSpellIDs)
	out.BattleRez = slices.Clone(h.BattleRez)
	out.ManaRecovery = slices.Clone(h.ManaRecovery)
	for i := range out.ManaRecovery {
		out.ManaRecovery[i].SpellIDs = slices.Clone(out.ManaRecovery[i].SpellIDs)
		out.ManaRecovery[i].ItemIDs = slices.Clone(out.ManaRecovery[i].ItemIDs)
	}
	return out
}

func validTypes(types []string) bool {
	if len(types) == 0 {
		return false
	}
	seen := map[string]bool{}
	for _, t := range types {
		if !slices.Contains(dispelTypes, t) || seen[t] {
			return false
		}
		seen[t] = true
	}
	return true
}

func validClass(class string) bool { return nonblank(class) && class == strings.ToUpper(class) }

func (h HealerSupport) validate() error {
	spells := map[int64]bool{}
	for i, s := range h.DispelSpells {
		if err := checkFields(fmt.Sprintf("healer-support.json: dispel_spells[%d].", i),
			fieldCheck{"spell_id", s.SpellID <= 0 || spells[s.SpellID]},
			fieldCheck{"name", !nonblank(s.Name)},
			fieldCheck{"types", !validTypes(s.Types)}); err != nil {
			return err
		}
		spells[s.SpellID] = true
	}
	if len(h.ClassTypes) == 0 {
		return fmt.Errorf("healer-support.json: class_types: empty")
	}
	for class, types := range h.ClassTypes {
		if !validClass(class) || !validTypes(types) {
			return fmt.Errorf("healer-support.json: class_types[%q]: invalid class/types", class)
		}
	}
	ids := map[string]bool{}
	for i, m := range h.ManaCooldowns {
		if err := checkFields(fmt.Sprintf("healer-support.json: mana_cooldowns[%d].", i),
			fieldCheck{"id", !nonblank(m.ID) || ids[m.ID]},
			fieldCheck{"class", !validClass(m.Class)},
			fieldCheck{"cast_spell_id", m.CastSpellID <= 0},
			fieldCheck{"energize_spell_ids", slices.ContainsFunc(m.EnergizeSpellIDs, func(id int64) bool { return id <= 0 })},
			fieldCheck{"cooldown_ms", m.CooldownMs <= 0}); err != nil {
			return err
		}
		ids[m.ID] = true
	}
	if slices.ContainsFunc(h.ManaEvidenceSpellIDs, func(id int64) bool { return id <= 0 }) {
		return fmt.Errorf("healer-support.json: mana_evidence_spell_ids: ids must be positive")
	}
	for i, b := range h.BattleRez {
		if err := checkFields(fmt.Sprintf("healer-support.json: battle_rez[%d].", i),
			fieldCheck{"spell_id", b.SpellID <= 0},
			fieldCheck{"class", !validClass(b.Class)},
			fieldCheck{"cooldown_ms", b.CooldownMs <= 0}); err != nil {
			return err
		}
	}
	recovery := map[string]bool{}
	spellGroup := map[int64]string{}
	for i, m := range h.ManaRecovery {
		if err := checkFields(fmt.Sprintf("healer-support.json: mana_recovery[%d].", i),
			fieldCheck{"id", !nonblank(m.ID) || recovery[m.ID]},
			fieldCheck{"name", !nonblank(m.Name)},
			fieldCheck{"spell_ids", len(m.SpellIDs) == 0 || !validAuraIDs(m.SpellIDs)},
			fieldCheck{"item_ids", !validAuraIDs(m.ItemIDs)},
			fieldCheck{"cooldown_ms", m.CooldownMs <= 0}); err != nil {
			return err
		}
		for _, id := range m.SpellIDs {
			if group, ok := spellGroup[id]; ok {
				return fmt.Errorf("healer-support.json: mana_recovery[%d].spell_ids: spell %d belongs to both %q and %q", i, id, group, m.ID)
			}
			spellGroup[id] = m.ID
		}
		recovery[m.ID] = true
	}
	return nil
}

// validUtilityWeights: the healer Utility weights name only dispels, mana
// and battle_rez, each in [0,100], summing to 100.
func validUtilityWeights(w map[string]float64) bool {
	sum := 0.0
	for k, v := range w {
		if k != "dispels" && k != "mana" && k != "battle_rez" || v < 0 || v > 100 {
			return false
		}
		sum += v
	}
	return len(w) > 0 && sum == 100
}

// validUtilityOff: Utility measure names, each once.
func validUtilityOff(off []string) bool {
	return stringsUnique(off) && !slices.ContainsFunc(off, func(m string) bool { return m != "dispels" && m != "mana" && m != "battle_rez" })
}

// validAuraIDs: positive ids, each once.
func validAuraIDs(ids []int64) bool {
	seen := map[int64]bool{}
	for _, id := range ids {
		if id <= 0 || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

// validManaOff: mana signal names, each once.
func validManaOff(off []string) bool {
	return stringsUnique(off) && !slices.ContainsFunc(off, func(m string) bool { return m != "capacity" && m != "dry_recovery" && m != "wasted_mana" })
}
