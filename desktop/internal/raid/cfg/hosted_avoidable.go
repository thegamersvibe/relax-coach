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

	// The document index of each kept ability and progress boss, so a later
	// drop (LoadHostedFS) names the entry's path in the document.
	abilityAt, bossAt []int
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

// The section's own shape; its entries are checked one by one.
var hostedAvoidableShape = &hostedShapeSpec{kind: hsObj, fields: []hostedField{
	{"enabled", hostedBool, false},
	{"abilities", hostedArr(&hostedShapeSpec{kind: hsAny}, ""), false},
	{"progressBosses", hostedArr(&hostedShapeSpec{kind: hsAny}, ""), false},
}}

var hostedAvoidableEntryShape = &hostedShapeSpec{kind: hsObj, fields: []hostedField{
	{"encounterId", hostedInt, false}, {"spellId", hostedInt, false},
	{"enabled", hostedBool, false}, {"weight", &hostedShapeSpec{kind: hsNumber}, true},
}}

// hostedBad lists the raw problems the parser left in n and below it.
func hostedBad(n *hostedNode) []HostedRefusal {
	out := slices.Clone(n.bad)
	for _, v := range n.vals {
		out = append(out, hostedBad(v)...)
	}
	for _, v := range n.items {
		out = append(out, hostedBad(v)...)
	}
	return out
}

// readHostedAvoidable reads the section and drops what the site's save would
// refuse, with the same reason and path: a problem in one ability or progress
// boss drops only that entry; a problem in the section's own shape drops the
// section (nil: the built-in policy). The officers' other rules never depend
// on it, so it is never a reason to refuse the document, with two exceptions
// the parser applies everywhere: an unpaired surrogate escape or a value
// nested deeper than maxDepth, even inside one entry, refuses the whole
// document.
//
// An entry with a well-formed boss and ability claims that pair even when its
// weight is out of range, so a later entry for the same pair is dropped as a
// duplicate: the site's save checks in the same order and lists both, and a
// repeated pair is never applied (fail-closed).
//
// entries counts the entries not applied, however many refusals each has: a
// section dropped whole counts every ability and progress boss it carried,
// a repeated array's included (at least 1: its global switch is not applied
// either).
func readHostedAvoidable(n *hostedNode) (_ *HostedAvoidable, _ []HostedRefusal, entries int) {
	const at = "$.avoidable"
	dropped := slices.Clone(n.bad)
	carried := n.dupItems
	for k, key := range n.keys {
		v := n.vals[k]
		if (key == "abilities" || key == "progressBosses") && v.kind == 'a' {
			dropped = append(dropped, v.bad...)
			carried += len(v.items)
			continue
		}
		dropped = append(dropped, hostedBad(v)...)
	}
	dropped = append(dropped, collectHostedRefusals(func(no func(string, string)) { hostedShape(n, hostedAvoidableShape, at, no) })...)
	if len(dropped) > 0 {
		return nil, capDropped(dropped), max(carried, 1)
	}
	a := &HostedAvoidable{Enabled: n.field("enabled").b}
	seen := map[hostedAvoidableKey]bool{}
	for i, row := range n.field("abilities").items {
		path := fmt.Sprintf("%s.abilities[%d]", at, i)
		bad := hostedBad(row)
		bad = append(bad, collectHostedRefusals(func(no func(string, string)) { hostedShape(row, hostedAvoidableEntryShape, path, no) })...)
		var r HostedAvoidableAbility
		if len(bad) == 0 {
			r = HostedAvoidableAbility{EncounterID: row.field("encounterId").integer(), SpellID: row.field("spellId").integer(), Enabled: row.field("enabled").b, Weight: 1}
			if w, ok := row.get("weight"); ok {
				r.Weight, _ = strconv.ParseFloat(w.raw, 64)
			}
			key := hostedAvoidableKey{r.EncounterID, r.SpellID}
			if !slices.Contains(hostedVocab.AvoidableEncounters, r.EncounterID) {
				bad = append(bad, HostedRefusal{"unknown_encounter", path + ".encounterId"})
			} else if !slices.Contains(hostedVocab.AvoidableAbilities, key) {
				bad = append(bad, HostedRefusal{"unknown_avoidable_spell", path + ".spellId"})
			} else if seen[key] {
				bad = append(bad, HostedRefusal{"duplicate_avoidable_ability", path + ".spellId"})
			}
			seen[key] = true
			if r.Weight < 0 || r.Weight > 1 {
				bad = append(bad, HostedRefusal{"avoidable_weight", path + ".weight"})
			}
		}
		if len(bad) > 0 {
			dropped = append(dropped, bad...)
			entries++
			continue
		}
		a.Abilities, a.abilityAt = append(a.Abilities, r), append(a.abilityAt, i)
	}
	bosses := map[int64]bool{}
	for i, item := range n.field("progressBosses").items {
		path := fmt.Sprintf("%s.progressBosses[%d]", at, i)
		bad := hostedBad(item)
		bad = append(bad, collectHostedRefusals(func(no func(string, string)) { hostedShape(item, hostedInt, path, no) })...)
		var id int64
		if len(bad) == 0 {
			id = item.integer()
			if !slices.Contains(hostedVocab.AvoidableEncounters, id) {
				bad = append(bad, HostedRefusal{"unknown_encounter", path})
			} else if bosses[id] {
				bad = append(bad, HostedRefusal{"duplicate_progress_boss", path})
			}
			bosses[id] = true
		}
		if len(bad) > 0 {
			dropped = append(dropped, bad...)
			entries++
			continue
		}
		a.ProgressBosses, a.bossAt = append(a.ProgressBosses, id), append(a.bossAt, i)
	}
	return a, capDropped(dropped), entries
}

// capDropped bounds the record as a refusal list is bounded: at most
// HostedRulesMaxRefusals, then one too_many_refusals at the section.
func capDropped(dropped []HostedRefusal) []HostedRefusal {
	if len(dropped) > HostedRulesMaxRefusals {
		dropped = append(dropped[:HostedRulesMaxRefusals:HostedRulesMaxRefusals], HostedRefusal{"too_many_refusals", "$.avoidable"})
	}
	return dropped
}
