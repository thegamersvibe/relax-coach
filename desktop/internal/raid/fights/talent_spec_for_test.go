package fights

import (
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
)

// TalentSpecFor must return exactly the spec applyTalents publishes, without
// touching the caller's fight, and must stay unknown without a talent table.
func TestTalentSpecForMatchesPublishedSpec(t *testing.T) {
	if TalentSpecFor(params()) != nil {
		t.Fatal("lookup without a talent table must stay nil (unknown)")
	}
	p := identityGuardParams()
	specFor := TalentSpecFor(p)
	arms := model.Combatant{PlayerID: alia.ID, Talents: identityGuardBuild(1)}
	fury := model.Combatant{PlayerID: alia.ID, Talents: identityGuardBuild(20)}
	for _, tc := range []struct {
		name string
		rows []model.Combatant
		want string
	}{
		{"one snapshot", []model.Combatant{arms}, "WARRIOR.arms"},
		{"repeated agreeing snapshot", []model.Combatant{arms, arms}, "WARRIOR.arms"},
		{"conflicting snapshots", []model.Combatant{arms, fury}, ""},
		{"nonmember snapshot", []model.Combatant{{PlayerID: bram.ID, Talents: identityGuardBuild(1)}}, ""},
		{"no snapshot", nil, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			classes := map[string]string{"sentinel": "kept"}
			f := model.Fight{Players: []model.Actor{alia}, Combatants: tc.rows, Classes: classes}
			got := specFor(f, alia.ID)
			published := f
			d := Detail{Specs: map[string]string{}}
			applyTalents(&published, &d, p)
			if got != tc.want || got != d.Specs[alia.ID] {
				t.Fatalf("spec=%q published=%q want %q", got, d.Specs[alia.ID], tc.want)
			}
			if len(classes) != 1 || classes["sentinel"] != "kept" {
				t.Fatal("lookup edited the caller's class map")
			}
		})
	}
}
