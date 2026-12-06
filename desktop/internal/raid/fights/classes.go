package fights

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

func (s *actorIndex) observeClass(e model.Event, p Params) {
	if p.ClassSpell == nil || e.Kind != model.CastSuccess || !player(e.Src.ID) {
		return
	}
	class := p.ClassSpell(e.SpellID)
	if class == "" {
		return
	}
	if s.classes == nil {
		s.classes = map[string]map[string]bool{}
	}
	if s.classes[e.Src.ID] == nil {
		s.classes[e.Src.ID] = map[string]bool{}
	}
	s.classes[e.Src.ID][class] = true
}
func (s *actorIndex) classCasts() map[string][]string {
	out := map[string][]string{}
	for id, classes := range s.classes {
		out[id] = keys(classes)
	}
	return out
}

// ResolveRunClasses retains fight-local provenance for the night writer and
// counts local disagreements plus one contradiction per player whose talent
// classes differ between fights (including lower-priority pull evidence).
func ResolveRunClasses(fs []model.Fight, casts map[string][]string, p Params) int {
	disagreements := 0
	first, conflicts := map[string]string{}, map[string]bool{}
	for i := range fs {
		disagreements += ResolveClasses(&fs[i], casts, p)
		for id, class := range fs[i].TalentClasses {
			if class == "" {
				continue
			}
			if previous := first[id]; previous != "" && previous != class {
				conflicts[id] = true
			}
			first[id] = class
		}
	}
	return disagreements + len(conflicts)
}

// ResolveClasses sets only class, never spec or role. Casts are the complete
// run's distinct class evidence. Returns disagreeing player-fight count, not
// event count, so repeated casts do not inflate the diagnostic.
func ResolveClasses(f *model.Fight, casts map[string][]string, p Params) int {
	talents := *f
	talents.Classes = nil
	applyTalents(&talents, &Detail{Specs: map[string]string{}}, p)
	out := map[string]string{}
	disagreements := 0
	for _, a := range f.Players {
		class := talents.Classes[a.ID]
		prep := ""
		if p.PrepClass != nil {
			prep = p.PrepClass(a.Name)
		}
		cs := casts[a.ID]
		if class == "" {
			class = prep
		}
		if class == "" && len(cs) == 1 {
			class = cs[0]
		}
		conflict := prep != "" && class != "" && prep != class
		for _, c := range cs {
			conflict = conflict || class != "" && c != class
		}
		if conflict {
			disagreements++
		}
		if class != "" {
			out[a.ID] = class
		}
	}
	f.TalentClasses = talents.Classes
	f.Classes = out
	return disagreements
}
