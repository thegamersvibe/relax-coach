package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"math"
)

// talentIdentity fails closed for incomplete/mixed client tables. A known class
// tree remains class evidence when a build is too shallow or tied for a spec.
func talentIdentity(talents [][3]int64, p Params) (class, spec string) {
	if p.TalentNode == nil || p.TalentMinPoints <= 0 || len(talents) == 0 {
		return "", ""
	}
	points, seen := map[string]int64{}, map[int64]bool{}
	tree := ""
	for _, t := range talents {
		tr, cl, sp, ok := p.TalentNode(t[0])
		if !ok || tr == "" || cl == "" || sp == "" || seen[t[0]] || t[2] < 0 || tree != "" && tr != tree || t[2] > math.MaxInt64-points[sp] {
			return "", ""
		}
		seen[t[0]] = true
		tree, class = tr, cl
		points[sp] += t[2]
	}
	var top int64
	tied := false
	for sp, n := range points {
		if n > top {
			spec, top, tied = sp, n, false
		} else if n == top {
			tied = true
		}
	}
	if tied || top < p.TalentMinPoints {
		spec = ""
	}
	return class, spec
}

func applyTalents(f *model.Fight, d *Detail, p Params) {
	if p.TalentNode == nil {
		return
	}
	f.Classes = map[string]string{}
	members := map[string]bool{}
	for _, a := range f.Players {
		members[a.ID] = true
	}
	seen := map[string]bool{}
	for _, c := range f.Combatants {
		if !members[c.PlayerID] {
			continue
		}
		class, spec := talentIdentity(c.Talents, p)
		// Conflicting snapshots within one fight are ambiguous, never last-wins.
		if seen[c.PlayerID] && (class != f.Classes[c.PlayerID] || spec != d.Specs[c.PlayerID]) {
			class, spec = "", ""
		}
		seen[c.PlayerID] = true
		f.Classes[c.PlayerID] = class
		d.Specs[c.PlayerID] = spec
	}
}
