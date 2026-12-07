package fights

import (
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Trash follows the night role in raid runs only. One shape per run kind:
// alia tanks the boss and only deals damage on trash; bram deals damage on the
// boss and takes all of the trash melee. A dungeon (including one whose boss
// alone would admit as a raid) keeps each trash fight's measured role; a raid
// replaces it with the boss-majority night role. The kind is the run's
// segmentation label (Run.Kind), never a fight's own admission.
func TestTrashNightRoleRaidRunsOnly(t *testing.T) {
	for _, tc := range []struct {
		name                         string
		zone, bossInstance, group    int64
		kind                         model.RunKind
		wantAliaTrash, wantBramTrash string
	}{
		{"dungeon", 42, 42, 5, model.RunDungeon, "dps", "tank"},
		{"mixed instance dungeon", 42, 99, 10, model.RunDungeon, "dps", "tank"},
		{"listed raid", 43, 43, 10, model.RunRaid, "tank", "dps"},
		{"unlisted raid by group size", 77, 77, 10, model.RunRaid, "tank", "dps"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			es := []model.Event{modeltest.At(1).Zone(tc.zone, "Synthetic Kind Hall", 1).Build()}
			start, end := modeltest.Encounter(model.Encounter{ID: 300, Name: "Invented Kind Boss", InstanceID: model.Some(tc.bossInstance), Difficulty: 1, GroupSize: tc.group, FightMs: model.Some(1000), Success: model.Some(1)}, 1000, 2000)
			hit := func(at int64, src model.Actor) model.Event {
				e := modeltest.At(at).Src(src).Dst(giant).Damage(100, -1).Build()
				e.InfoUnit, e.HPMax = giant.ID, model.Some(1000)
				return e
			}
			es = append(es, start,
				modeltest.At(1001).Info(model.Combatant{PlayerID: alia.ID}).Build(),
				modeltest.At(1002).Info(model.Combatant{PlayerID: bram.ID}).Build(),
				hit(1003, alia), hit(1004, bram),
				modeltest.At(1005).Src(giant).Dst(alia).Damage(100, -1).Landed().Build(),
				end,
				hit(100000, alia), hit(100001, bram),
				modeltest.At(100002).Src(giant).Dst(bram).Damage(100, -1).Landed().Build())
			for _, selection := range []string{"all", "trash only"} {
				for _, mode := range []string{"Build", "Read", "Stream"} {
					p := params()
					// Both players are in a tank class (prep data): on raids an
					// unknown spec needs one before the melee share makes a tank.
					p.TankCapableClasses, p.PrepClass = []string{"WARRIOR"}, func(string) string { return "WARRIOR" }
					p.DetailsFor = func(f model.Fight) bool { return selection == "all" || !f.Boss }
					decode := func(_ io.Reader, emit func(model.Event)) error {
						for _, e := range es {
							emit(e)
						}
						return nil
					}
					check := func(f model.Fight) {
						if f.Boss {
							if selection == "all" && (f.Roles[alia.ID] != "tank" || f.Roles[bram.ID] != "dps") {
								t.Errorf("%s/%s boss roles changed: %v", mode, selection, f.Roles)
							}
							return
						}
						if f.Roles[alia.ID] != tc.wantAliaTrash || f.Roles[bram.ID] != tc.wantBramTrash {
							t.Errorf("%s/%s trash roles alia=%q bram=%q, want %q %q", mode, selection, f.Roles[alia.ID], f.Roles[bram.ID], tc.wantAliaTrash, tc.wantBramTrash)
						}
					}
					var r Result
					var err error
					switch mode {
					case "Build":
						r, err = Build(es, p)
					case "Read":
						r, err = Read(strings.NewReader("synthetic"), decode, p)
					case "Stream":
						r, err = Stream(strings.NewReader("synthetic"), decode, p, func(sf StreamedFight) error { check(sf.Fight); return nil })
					}
					if err != nil {
						t.Fatal(err)
					}
					run := only(t, r)
					if run.Kind != tc.kind || len(run.Fights) != 2 {
						t.Fatalf("%s/%s kind=%v fights=%d, want %v and 2", mode, selection, run.Kind, len(run.Fights), tc.kind)
					}
					// The night vote itself is raid-only: no night roles on other runs.
					if (run.nightRoles != nil) != (tc.kind == model.RunRaid) {
						t.Fatalf("%s/%s night roles=%v on a %v run", mode, selection, run.nightRoles, run.Kind)
					}
					for _, f := range run.Fights {
						check(f)
					}
				}
			}
		})
	}
}

// The trash projection checks the run kind on its own: even a non-raid run that
// carried night roles keeps the measured trash role.
func TestApplyTrashNightRoleChecksRunKind(t *testing.T) {
	for _, tc := range []struct {
		kind model.RunKind
		want string
	}{{model.RunDungeon, "dps"}, {model.RunUnknown, "dps"}, {model.RunRaid, "tank"}} {
		f := model.Fight{Players: []model.Actor{alia}, Roles: map[string]string{alia.ID: "dps"}}
		applyTrashNightRole(f, &Run{Kind: tc.kind, nightRoles: map[string]string{alia.ID: "tank"}}, params())
		if got := f.Roles[alia.ID]; got != tc.want {
			t.Errorf("%v run: trash role=%q, want %q", tc.kind, got, tc.want)
		}
	}
}
