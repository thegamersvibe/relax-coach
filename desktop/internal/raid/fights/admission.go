package fights

import "github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"

// Count evidence within this fight only, never the accumulated run roster.
// GUID identity survives mind control; pet owners and passive outsider sightings
// are not membership evidence. Flags use MINE/PARTY/RAID, not raid-target icons.
func observedGroupSize(f model.Fight) int {
	return len(observedMembers(f))
}

func observedMembers(f model.Fight) map[string]bool {
	members := map[string]bool{}
	for _, e := range f.Events {
		for _, a := range []model.Actor{e.Src, e.Dst, e.Caster} {
			if player(a.ID) && a.Flags&0x7 != 0 {
				members[a.ID] = true
			}
		}
	}
	for _, c := range f.Combatants {
		if player(c.PlayerID) {
			members[c.PlayerID] = true
		}
	}
	return members
}

// runInstance is a fight's run context (model.Fight.RunInstanceID): the run's
// instance when the run is listed, else 0. An unlisted run, including a small
// group's run of a listed raid (cfg's group-size guard), lends no listed-raid
// admission to its fights; each fight's own instance and group decide, as
// before the listing. Trash in an unlisted run asks for instance 0, which no
// list holds, so it reads as before.
func runInstance(r *Run) int64 {
	if r.Listed {
		return r.InstanceID
	}
	return 0
}
