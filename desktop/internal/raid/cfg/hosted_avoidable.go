package cfg

import (
	"fmt"
	"slices"
	"strconv"
)

// HostedAvoidable is the optional officer policy, separate from log evidence.
// Omission preserves the built-in avoidable policy. Entries only reduce it.
type HostedAvoidable struct {
	Enabled        bool
	Abilities      []HostedAvoidableAbility
	ProgressBosses []int64
}

type HostedAvoidableAbility struct {
	EncounterID int64
	SpellID     int64
	Enabled     bool
	Weight      float64 // default 1, normalized by the reader
}

type hostedAvoidableKey struct {
	EncounterID int64 `json:"encounterId"`
	SpellID     int64 `json:"spellId"`
}

var hostedAvoidableShape = &hostedShapeSpec{kind: hsObj, fields: []hostedField{
	{"enabled", hostedBool, false},
	{"abilities", hostedArr(&hostedShapeSpec{kind: hsObj, fields: []hostedField{
		{"encounterId", hostedInt, false}, {"spellId", hostedInt, false},
		{"enabled", hostedBool, false}, {"weight", &hostedShapeSpec{kind: hsNumber}, true},
	}}, ""), false},
	{"progressBosses", hostedArr(hostedInt, ""), false},
}}

func readHostedAvoidable(n *hostedNode) *HostedAvoidable {
	a := &HostedAvoidable{Enabled: n.field("enabled").b, ProgressBosses: n.field("progressBosses").integers()}
	for _, row := range n.field("abilities").items {
		r := HostedAvoidableAbility{EncounterID: row.field("encounterId").integer(), SpellID: row.field("spellId").integer(), Enabled: row.field("enabled").b, Weight: 1}
		if w, ok := row.get("weight"); ok {
			r.Weight, _ = strconv.ParseFloat(w.raw, 64)
		}
		a.Abilities = append(a.Abilities, r)
	}
	return a
}

func hostedAvoidableContent(a *HostedAvoidable, no func(string, string)) {
	if a == nil {
		return
	}
	seen := map[hostedAvoidableKey]bool{}
	for i, r := range a.Abilities {
		at := fmt.Sprintf("$.avoidable.abilities[%d]", i)
		key := hostedAvoidableKey{r.EncounterID, r.SpellID}
		if !slices.Contains(hostedVocab.AvoidableEncounters, r.EncounterID) {
			no("unknown_encounter", at+".encounterId")
		} else if !slices.Contains(hostedVocab.AvoidableAbilities, key) {
			no("unknown_avoidable_spell", at+".spellId")
		} else if seen[key] {
			no("duplicate_avoidable_ability", at+".spellId")
		}
		seen[key] = true
		if r.Weight < 0 || r.Weight > 1 {
			no("avoidable_weight", at+".weight")
		}
	}
	bosses := map[int64]bool{}
	for i, id := range a.ProgressBosses {
		at := fmt.Sprintf("$.avoidable.progressBosses[%d]", i)
		if !slices.Contains(hostedVocab.AvoidableEncounters, id) {
			no("unknown_encounter", at)
		} else if bosses[id] {
			no("duplicate_progress_boss", at)
		}
		bosses[id] = true
	}
}
