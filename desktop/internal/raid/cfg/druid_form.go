package cfg

import (
	"fmt"
	"slices"
)

// DruidForms (specs.json "druid_forms") names the spell ids that place a
// druid in bear or cat form (1.9.12 bear lookup). The feral talent tree has a
// single spec id, so a bear tank and a cat are both DRUID.feral: the pull's
// form time picks the outside cell. Auras are the form buffs themselves
// (9635 "Dire Bear Form (Passive)" is not one); abilities are casts only one
// form can make, observed against the aura state on real nights.
type DruidForms struct {
	Bear DruidFormIDs `json:"bear"`
	Cat  DruidFormIDs `json:"cat"`
}

type DruidFormIDs struct {
	Auras     []int64 `json:"auras"`
	Abilities []int64 `json:"abilities"`
}

// DruidFormPolicy (scoring.json "druid_form") is the decision on a pull's form
// time: (bear + cat) / pull below MinFormShare is unclear; bear / (bear + cat)
// at or above DominantShare is bear, at or below 1 - DominantShare is cat;
// anything else is unclear. Read as exact decimals by the score package.
type DruidFormPolicy struct {
	MinFormShare  float64 `json:"min_form_share"`
	DominantShare float64 `json:"dominant_share"`
}

func (p *DruidFormPolicy) validate() error {
	if p == nil {
		return nil
	}
	if !(p.MinFormShare > 0 && p.MinFormShare <= 1) {
		return fmt.Errorf("druid_form.min_form_share: must be above 0 and at most 1")
	}
	if !(p.DominantShare > 0.5 && p.DominantShare <= 1) {
		return fmt.Errorf("druid_form.dominant_share: must be above 0.5 and at most 1")
	}
	return nil
}

func (f *DruidForms) validate() error {
	if f == nil {
		return nil
	}
	owner := map[int64]string{}
	for _, form := range []struct {
		name string
		ids  DruidFormIDs
	}{{"bear", f.Bear}, {"cat", f.Cat}} {
		for _, list := range []struct {
			name string
			ids  []int64
		}{{"auras", form.ids.Auras}, {"abilities", form.ids.Abilities}} {
			path := "specs.json: druid_forms." + form.name + "." + list.name
			if len(list.ids) == 0 {
				return fmt.Errorf("%s: empty", path)
			}
			for i, id := range list.ids {
				if id <= 0 {
					return fmt.Errorf("%s[%d]: invalid id", path, i)
				}
				if o, seen := owner[id]; seen {
					return fmt.Errorf("%s[%d]: id %d already listed under %s", path, i, id, o)
				}
				owner[id] = form.name + "." + list.name
			}
		}
	}
	return nil
}

func (f *DruidForms) clone() *DruidForms {
	if f == nil {
		return nil
	}
	out := *f
	out.Bear.Auras, out.Bear.Abilities = slices.Clone(f.Bear.Auras), slices.Clone(f.Bear.Abilities)
	out.Cat.Auras, out.Cat.Abilities = slices.Clone(f.Cat.Auras), slices.Clone(f.Cat.Abilities)
	return &out
}
