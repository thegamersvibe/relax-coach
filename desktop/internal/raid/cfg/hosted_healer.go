package cfg

import (
	"encoding/json"
	"fmt"
	"slices"
)

// HostedHealer is the officers' optional "healer" section (scoring 1.10.5
// section 5). Omission is the built-in policy. Entries can only switch things
// off or revert Output to low_health; each one is read on its own, and a bad
// one is dropped with a refusal (reason, path) like an avoidable entry, never
// the document.
type HostedHealer struct {
	Output     string          // "" (built-in), "answered" or "low_health"
	TeamCharge *bool           // nil: built-in (on)
	Utility    map[string]bool // enabled, dispels, mana, battleRez; absent: on
	DispelOff  []int64         // harmful aura ids (dispelDebuffs) switched off
	Mana       map[string]bool // enabled, capacity, dryRecovery, wastedMana; absent: on
}

var hostedUtilityKeys = []string{"enabled", "dispels", "mana", "battleRez"}
var hostedManaKeys = []string{"enabled", "capacity", "dryRecovery", "wastedMana"}

// readHostedHealer reads the section. Raw problems the parser left in it
// (a repeated key, a number out of range) drop the entry that holds them.
func readHostedHealer(n *hostedNode) (*HostedHealer, []HostedRefusal) {
	const at = "$.healer"
	if n.kind != 'o' {
		reason := "wrong_type"
		if n.kind == 'z' {
			reason = "null_value"
		}
		return nil, capHealerDropped(append(hostedBad(n), HostedRefusal{reason, at}))
	}
	h := &HostedHealer{Utility: map[string]bool{}, Mana: map[string]bool{}}
	dropped := slices.Clone(n.bad)
	boolAt := func(v *hostedNode, path string) (bool, []HostedRefusal) {
		if bad := hostedBad(v); len(bad) > 0 {
			return false, bad
		}
		return v.b, collectHostedRefusals(func(no func(string, string)) { hostedShape(v, hostedBool, path, no) })
	}
	for k, key := range n.keys {
		v, path := n.vals[k], at+"."+key
		switch key {
		case "output":
			bad := append(hostedBad(v), collectHostedRefusals(func(no func(string, string)) { hostedShape(v, hostedString, path, no) })...)
			if len(bad) == 0 && !oneOf(v.str, OutputAnswered, OutputLowHealth) {
				bad = append(bad, HostedRefusal{"healer_output", path})
			}
			if len(bad) > 0 {
				dropped = append(dropped, bad...)
				continue
			}
			h.Output = v.str
		case "teamCharge":
			b, bad := boolAt(v, path)
			if len(bad) > 0 {
				dropped = append(dropped, bad...)
				continue
			}
			h.TeamCharge = &b
		case "utility", "mana":
			keys, into := hostedUtilityKeys, h.Utility
			if key == "mana" {
				keys, into = hostedManaKeys, h.Mana
			}
			if v.kind != 'o' {
				dropped = append(dropped, append(hostedBad(v), HostedRefusal{"wrong_type", path})...)
				continue
			}
			dropped = append(dropped, v.bad...)
			for j, sub := range v.keys {
				subPath := path + "." + sub
				if !slices.Contains(keys, sub) {
					dropped = append(dropped, HostedRefusal{"unknown_key", clipHostedPath(subPath)})
					continue
				}
				b, bad := boolAt(v.vals[j], subPath)
				if len(bad) > 0 {
					dropped = append(dropped, bad...)
					continue
				}
				into[sub] = b
			}
		case "dispelDebuffs":
			if v.kind != 'a' {
				dropped = append(dropped, append(hostedBad(v), HostedRefusal{"wrong_type", path})...)
				continue
			}
			dropped = append(dropped, v.bad...)
			seen := map[int64]bool{}
			for i, row := range v.items {
				rowPath := fmt.Sprintf("%s[%d]", path, i)
				bad := hostedBad(row)
				bad = append(bad, collectHostedRefusals(func(no func(string, string)) { hostedShape(row, hostedDispelEntryShape, rowPath, no) })...)
				if len(bad) == 0 {
					id := row.field("auraId").integer()
					if id <= 0 {
						bad = append(bad, HostedRefusal{"invalid_spell_id", rowPath + ".auraId"})
					} else if seen[id] {
						bad = append(bad, HostedRefusal{"duplicate_dispel_debuff", rowPath + ".auraId"})
					}
					seen[id] = true
					if len(bad) == 0 && !row.field("enabled").b {
						h.DispelOff = append(h.DispelOff, id)
					}
				}
				dropped = append(dropped, bad...)
			}
		default:
			dropped = append(dropped, HostedRefusal{"unknown_key", clipHostedPath(path)})
		}
	}
	return h, capHealerDropped(dropped)
}

var hostedDispelEntryShape = &hostedShapeSpec{kind: hsObj, fields: []hostedField{
	{"auraId", hostedInt, false}, {"enabled", hostedBool, false},
}}

func capHealerDropped(dropped []HostedRefusal) []HostedRefusal {
	if len(dropped) > HostedRulesMaxRefusals {
		dropped = append(dropped[:HostedRulesMaxRefusals:HostedRulesMaxRefusals], HostedRefusal{"too_many_refusals", "$.healer"})
	}
	return dropped
}

// hostedHealerScoring writes the section into scoring.json's healer block,
// so the recorded config states the officers' policy.
func hostedHealerScoring(raw []byte, h *HostedHealer) ([]byte, error) {
	if h == nil {
		return raw, nil
	}
	var root map[string]json.RawMessage
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var healer map[string]json.RawMessage
	if err := json.Unmarshal(root["healer"], &healer); err != nil {
		return nil, err
	}
	set := func(key string, v any) error {
		b, err := json.Marshal(v)
		healer[key] = b
		return err
	}
	if h.Output != "" {
		if err := set("output_method", h.Output); err != nil {
			return nil, err
		}
	}
	if h.TeamCharge != nil && !*h.TeamCharge {
		if err := set("team_charge_off", true); err != nil {
			return nil, err
		}
	}
	var off []string
	if err := json.Unmarshal(healer["utility_off"], &off); err != nil {
		return nil, err
	}
	for key, measure := range map[string]string{"dispels": "dispels", "mana": "mana", "battleRez": "battle_rez"} {
		on, set := h.Utility[key]
		if (set && !on || h.Utility["enabled"] == false && hasKey(h.Utility, "enabled")) && !slices.Contains(off, measure) {
			off = append(off, measure)
		}
	}
	slices.Sort(off)
	if err := set("utility_off", off); err != nil {
		return nil, err
	}
	var manaOff []string
	if err := json.Unmarshal(healer["mana_off"], &manaOff); err != nil {
		return nil, err
	}
	for key, signal := range map[string]string{"capacity": "capacity", "dryRecovery": "dry_recovery", "wastedMana": "wasted_mana"} {
		on, set := h.Mana[key]
		if (set && !on || h.Mana["enabled"] == false && hasKey(h.Mana, "enabled")) && !slices.Contains(manaOff, signal) {
			manaOff = append(manaOff, signal)
		}
	}
	slices.Sort(manaOff)
	if err := set("mana_off", manaOff); err != nil {
		return nil, err
	}
	var auras []int64
	if err := json.Unmarshal(healer["dispel_off_auras"], &auras); err != nil {
		return nil, err
	}
	for _, id := range h.DispelOff {
		if !slices.Contains(auras, id) {
			auras = append(auras, id)
		}
	}
	if err := set("dispel_off_auras", auras); err != nil {
		return nil, err
	}
	var err error
	if root["healer"], err = json.Marshal(healer); err != nil {
		return nil, err
	}
	return json.Marshal(root)
}

func hasKey(m map[string]bool, k string) bool { _, ok := m[k]; return ok }

// HostedHealerDropped lists the officer healer-section entries the hosted
// document carried that this config does not apply (reason, path).
func (c *Config) HostedHealerDropped() []HostedRefusal {
	return slices.Clone(c.readOnly().healerDropped)
}
