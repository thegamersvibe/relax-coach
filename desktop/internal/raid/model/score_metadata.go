package model

import "slices"

// ExcludedParts lists only parts explicitly marked not built by the scorer.
// An absent part/score is not evidence of missing configuration.
func (f FightScore) ExcludedParts() []string {
	out := []string{}
	for _, p := range f.Parts {
		if p.NotBuilt {
			out = append(out, p.Name)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (n NightScore) ExcludedParts() []string {
	out := []string{}
	for _, f := range n.Fights {
		out = append(out, f.ExcludedParts()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
