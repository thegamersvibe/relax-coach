package fights

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

func (s *actorIndex) observeClass(e model.Event, p Params) {
	if e.Kind == model.CombatantInfo && e.Info != nil {
		if class, _ := talentIdentity(e.Info.Talents, p); class != "" {
			if s.talents == nil {
				s.talents = map[string]map[string]bool{}
			}
			if s.talents[e.Info.PlayerID] == nil {
				s.talents[e.Info.PlayerID] = map[string]bool{}
			}
			s.talents[e.Info.PlayerID][class] = true
		}
		return
	}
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

// priests are the run's priests: by talents, else by casts, and nobody whose
// evidence names two classes. Never nil.
func (s *actorIndex) priests() map[string]bool {
	out := map[string]bool{}
	for id, classes := range s.classes {
		if len(s.talents[id]) == 0 && len(classes) == 1 && classes["PRIEST"] {
			out[id] = true
		}
	}
	for id, classes := range s.talents {
		if len(classes) == 1 && classes["PRIEST"] {
			out[id] = true
		}
	}
	return out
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
// classes differ between fights (regardless of boss/pull status).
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
