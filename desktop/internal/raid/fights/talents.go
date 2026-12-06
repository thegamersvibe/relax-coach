package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// Forever level 60: one point per level from 10 through 60 (51 total).
// Source: https://warcraft.wiki.gg/wiki/Talent_(Classic)
const maxTalentPointsAt60 int64 = 51

// talentIdentity fails closed for incomplete/mixed client tables. A known class
// tree remains class evidence when a build is too shallow or tied for a spec.
func talentIdentity(talents [][3]int64, p Params) (class, spec string) {
	if p.TalentNode == nil || p.TalentMinPoints <= 0 || len(talents) == 0 {
		return "", ""
	}
	points, seen := map[string]int64{}, map[int64]bool{}
	tree := ""
	var total int64
	for _, t := range talents {
		tr, cl, sp, maxRanks, ok := p.TalentNode(t[0])
		if !ok || tr == "" || cl == "" || sp == "" || seen[t[0]] || t[2] < 1 || t[2] > maxRanks || tree != "" && tr != tree || t[2] > maxTalentPointsAt60-total {
			return "", ""
		}
		seen[t[0]] = true
		tree, class = tr, cl
		points[sp] += t[2]
		total += t[2]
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

func applyTalents(f *model.Fight, d *Detail, p Params) int {
	rejected := 0
	if p.TalentNode == nil {
		return 0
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
		if len(c.Talents) != 0 && class == "" {
			rejected++
		}
		// Conflicting snapshots within one fight are ambiguous, never last-wins.
		if seen[c.PlayerID] && (class != f.Classes[c.PlayerID] || spec != d.Specs[c.PlayerID]) {
			class, spec = "", ""
		}
		seen[c.PlayerID] = true
		f.Classes[c.PlayerID] = class
		d.Specs[c.PlayerID] = spec
	}
	return rejected
}

// TalentSpecFor is the production Params.SpecFor: the participant's spec from
// this fight's own talent snapshots, resolved exactly as Fight.Specs publishes
// it. It reads only retained combatant snapshots, so measured roles (computed
// before Specs is published), index-only fights and both Stream passes see the
// same spec. Without a talent table every spec is unknown.
func TalentSpecFor(p Params) func(model.Fight, string) string {
	if p.TalentNode == nil {
		return nil
	}
	return func(f model.Fight, playerID string) string {
		d := Detail{Specs: map[string]string{}}
		applyTalents(&f, &d, p) // f is a copy; applyTalents replaces, never edits, its Classes map
		return d.Specs[playerID]
	}
}
