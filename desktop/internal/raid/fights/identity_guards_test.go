package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func identityGuardParams() Params {
	p := params()
	p.TalentMinPoints = 31
	p.TalentNode = func(id int64) (string, string, string, int64, bool) {
		class, spec := "WARRIOR", "WARRIOR.arms"
		if id >= 20 {
			spec = "WARRIOR.fury"
		}
		if id >= 40 {
			class, spec = "MAGE", "MAGE.frost"
		}
		return class, class, spec, 5, id > 0
	}
	return p
}
func identityGuardBuild(first int64) [][3]int64 {
	out := [][3]int64{}
	for i := int64(0); i < 7; i++ {
		rank := int64(5)
		if i == 6 {
			rank = 1
		}
		out = append(out, [3]int64{first + i, 1, rank})
	}
	return out
}
func TestTalentNonmemberIgnored(t *testing.T) {
	f := model.Fight{Players: []model.Actor{alia}, Combatants: []model.Combatant{{PlayerID: bram.ID, Talents: identityGuardBuild(1)}}}
	d := Detail{Specs: map[string]string{}}
	applyTalents(&f, &d, identityGuardParams())
	if len(f.Classes) != 0 || len(d.Specs) != 0 {
		t.Fatal("nonparticipant talent identity retained")
	}
}
func TestTalentConflictingSnapshotsStayUnknown(t *testing.T) {
	for _, tc := range []struct {
		name  string
		start int64
	}{{"class", 40}, {"spec", 20}} {
		t.Run(tc.name, func(t *testing.T) {
			a := model.Combatant{PlayerID: alia.ID, Talents: identityGuardBuild(1)}
			b := model.Combatant{PlayerID: alia.ID, Talents: identityGuardBuild(tc.start)}
			for _, rows := range [][]model.Combatant{{a, b}, {b, a}, {a, b, a}} {
				f := model.Fight{Players: []model.Actor{alia}, Combatants: rows}
				d := Detail{Specs: map[string]string{}}
				applyTalents(&f, &d, identityGuardParams())
				if f.Classes[alia.ID] != "" || d.Specs[alia.ID] != "" {
					t.Fatal("conflicting snapshots selected an identity")
				}
			}
		})
	}
}
func TestClassCastsRequirePlayerSuccess(t *testing.T) {
	p := params()
	p.ClassSpell = func(int64) string { return "WARRIOR" }
	for _, tc := range []struct {
		name string
		kind model.Kind
		id   string
		want int
	}{
		{"player_success", model.CastSuccess, alia.ID, 1},
		{"damage", model.Damage, alia.ID, 0},
		{"pet", model.CastSuccess, "Pet-0-1", 0},
		{"creature", model.CastSuccess, "Creature-0-1", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newActorIndex()
			s.observeClass(model.Event{Kind: tc.kind, Src: model.Actor{ID: tc.id}, SpellID: 1}, p)
			if len(s.classCasts()) != tc.want {
				t.Fatal("ineligible cast entered class evidence")
			}
		})
	}
}
func TestTalentTotalCap(t *testing.T) {
	p := identityGuardParams()
	for _, tc := range []struct {
		name         string
		secondPoints int64
		class, spec  string
	}{
		{"51_accepted", 20, "WARRIOR", "WARRIOR.arms"},
		{"52_unknown", 21, "", ""},
		{"62_unknown", 31, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ts := identityGuardBuild(1) // 31 points in the first tab.
			remaining := tc.secondPoints
			for node := int64(20); remaining > 0; node++ {
				rank := min(remaining, 5)
				ts = append(ts, [3]int64{node, 1, rank})
				remaining -= rank
			}
			class, spec := talentIdentity(ts, p)
			if class != tc.class || spec != tc.spec {
				t.Fatalf("class/spec=%q/%q want=%q/%q", class, spec, tc.class, tc.spec)
			}
		})
	}
}
