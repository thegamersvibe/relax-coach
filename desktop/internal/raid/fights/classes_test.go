package fights

import (
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"testing"
)

func TestClassPrecedence(t *testing.T) {
	for _, tc := range []struct {
		name, talent, prep string
		casts              []string
		want               string
		disagreements      int
	}{
		{"prep overrides casts", "", "PRIEST", []string{"MAGE"}, "PRIEST", 1},
		{"talents override prep", "WARRIOR", "PRIEST", []string{"MAGE"}, "WARRIOR", 1},
		{"prep conflict without casts", "WARRIOR", "MAGE", nil, "WARRIOR", 1},
		{"prep repairs ambiguous casts", "", "PRIEST", []string{"PRIEST", "MAGE"}, "PRIEST", 1},
		{"unreadable prep", "", "", []string{"MAGE"}, "MAGE", 0},
		{"same evidence", "WARRIOR", "WARRIOR", []string{"WARRIOR"}, "WARRIOR", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := params()
			p.TalentMinPoints = 31
			p.TalentNode = func(int64) (string, string, string, int64, bool) {
				return "synthetic", tc.talent, tc.talent + ".arms", 5, tc.talent != ""
			}
			p.PrepClass = func(string) string { return tc.prep }
			f := model.Fight{Players: []model.Actor{alia}, Combatants: []model.Combatant{{PlayerID: alia.ID, Talents: [][3]int64{{1, 1, 1}}}}, Roles: map[string]string{alia.ID: "dps"}}
			if got := ResolveClasses(&f, map[string][]string{alia.ID: tc.casts}, p); got != tc.disagreements {
				t.Fatalf("disagreements=%d want=%d", got, tc.disagreements)
			}
			if f.Classes[alia.ID] != tc.want || f.Roles[alia.ID] != "dps" {
				t.Fatalf("class=%q role=%q", f.Classes[alia.ID], f.Roles[alia.ID])
			}
		})
	}
}
