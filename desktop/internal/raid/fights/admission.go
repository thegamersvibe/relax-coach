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
