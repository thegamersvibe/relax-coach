package fights

import (
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model"
	"github.com/thegamersvibe/relax-coach/desktop/internal/raid/model/modeltest"
)

// Synthetic reproductions of five stray-melee rows across three trash packs.
// Boss output proves DPS even when trash exposure exceeds the tank threshold.
func TestTrashNightRoleFiveStrayMeleeRows(t *testing.T) {
	for i, share := range [][2]int64{{2, 3}, {1, 3}, {4, 14}, {4, 14}, {3, 4}} {
		for _, bossFirst := range []bool{false, true} {
			t.Run(fmt.Sprintf("row%d/bossFirst=%v", i+1, bossFirst), func(t *testing.T) {
				checkTrashNightRole(t, []string{"dps"}, share[0], share[1], bossFirst, "", "dps")
			})
		}
	}
}

func TestTrashNightRoleFallbacks(t *testing.T) {
	for _, tc := range []struct {
		name   string
		bosses []string
		amount int64
		want   string
	}{
		{"night tank meets share", []string{"tank"}, 20, "tank"},
		// The coordinator's fallback is the NIGHT role, including below threshold.
		{"night tank below share", []string{"tank"}, 19, "tank"},
		{"night tank no melee", []string{"tank"}, 0, "tank"},
		{"night healer takes melee", []string{"healer"}, 40, "healer"},
		{"boss tie keeps measured tank", []string{"tank", "dps"}, 40, "tank"},
		{"boss tie keeps measured dps", []string{"tank", "dps"}, 19, "dps"},
		{"unknown boss keeps measured tank", []string{""}, 40, "tank"},
		{"no boss rows uses measured majority", nil, 40, "tank"},
	} {
		t.Run(tc.name, func(t *testing.T) { checkTrashNightRole(t, tc.bosses, tc.amount, 100, false, "", tc.want) })
	}
}

func TestTrashNightRoleSpecGate(t *testing.T) {
	t.Run("primary tank below share retains night tank", func(t *testing.T) {
		checkTrashNightRole(t, []string{"tank"}, 19, 100, false, "WARRIOR.protection", "tank")
	})
	for _, tc := range []struct {
		spec   string
		amount int64
		want   string
	}{
		{"WARRIOR.protection", 20, "tank"},
		{"WARRIOR.protection", 19, "dps"},
		{"WARRIOR.arms", 40, "dps"},
		{"WARRIOR.fury", 40, "dps"},
		{"PALADIN.retribution", 40, "dps"},
		{"", 40, "dps"},
	} {
		t.Run(tc.spec+fmt.Sprint(tc.amount), func(t *testing.T) { checkTrashNightRole(t, []string{"dps"}, tc.amount, 100, false, tc.spec, tc.want) })
	}
}

func checkTrashNightRole(t *testing.T, bossRoles []string, amount, total int64, bossFirst bool, spec, want string) {
	t.Helper()
	es := []model.Event{{TimeMs: 0}}
	addTrash := func(at int64) {
		es = append(es,
			modeltest.At(at).Src(alia).Dst(giant).Damage(100, -1).Build(),
			modeltest.At(at+1).Src(giant).Dst(alia).Damage(amount, -1).Landed().Build(),
			modeltest.At(at+2).Src(giant).Dst(bram).Damage(total-amount, -1).Landed().Build())
	}
	addBoss := func(at, id int64, role string) {
		start, end := modeltest.Encounter(model.Encounter{ID: id, Name: "Invented Role Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, at, at+1000)
		es = append(es, start, modeltest.At(at+1).Info(model.Combatant{PlayerID: alia.ID}).Build())
		if role != "" {
			e := modeltest.At(at+2).Src(alia).Dst(giant).Damage(100, -1).Build()
			e.InfoUnit, e.HPMax = giant.ID, model.Some(1000)
			es = append(es, e)
		}
		if role == "healer" {
			es = append(es, modeltest.At(at+3).Src(alia).Dst(alia).Heal(10000, 0).Build())
		}
		if role == "tank" {
			es = append(es, modeltest.At(at+3).Src(giant).Dst(alia).Damage(100, -1).Landed().Build())
		}
		es = append(es, end)
	}
	at := int64(20000)
	if !bossFirst {
		addTrash(at)
		at += 100000
	}
	for i, role := range bossRoles {
		addBoss(at, int64(100+i), role)
		at += 100000
	}
	if bossFirst {
		addTrash(at)
	}
	for _, selection := range []string{"all", "trash only"} {
		for _, mode := range []string{"Build", "Read", "Stream"} {
			p := shareRuleParams(params())
			p.DetailsFor = func(f model.Fight) bool { return selection == "all" || !f.Boss }
			p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.fury", "WARRIOR.protection"}
			p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
			if spec != "" {
				p.SpecFor = func(f model.Fight, id string) string {
					if !f.Boss && id == alia.ID {
						return spec
					}
					return ""
				}
			}
			decode := func(_ io.Reader, emit func(model.Event)) error {
				for _, e := range es {
					emit(e)
				}
				return nil
			}
			check := func(f model.Fight) {
				if !f.Boss {
					if got := f.Roles[alia.ID]; got != want {
						t.Errorf("%s/%s trash role=%q want %q", mode, selection, got, want)
					}
				} else if selection == "all" {
					if got := f.Roles[alia.ID]; got != bossRoles[f.EncounterID-100] {
						t.Errorf("boss rule changed: %q", got)
					}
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
			if len(run.Fights) != len(bossRoles)+1 {
				t.Fatalf("fight count=%d", len(run.Fights))
			}
			for _, f := range run.Fights {
				check(f)
			}
		}
	}
}

// bram is set up as a tank on boss pulls he only deals damage on. Those pulls
// publish him as a tank, so his trash has to follow, although trash pulls carry
// no talents. Healers and players with other talents keep their role.
func TestTrashNightRoleOfSetUpTank(t *testing.T) {
	for _, tc := range []struct{ name, spec, boss string }{
		{"tank talents", "WARRIOR.protection", "tank"},
		{"tank talents, healing", "WARRIOR.protection", "healer"},
		{"other talents", "WARRIOR.arms", "dps"},
		{"talents not in the log", "", "dps"},
	} {
		start, end := modeltest.Encounter(model.Encounter{ID: 100, Name: "Invented Role Boss", InstanceID: model.Some(43), Difficulty: 1, GroupSize: 10, FightMs: model.Some(1000), Success: model.Some(1)}, 20000, 21000)
		hit := func(at int64, src model.Actor) model.Event {
			e := modeltest.At(at).Src(src).Dst(giant).Damage(100, -1).Build()
			e.InfoUnit, e.HPMax = giant.ID, model.Some(1000)
			return e
		}
		es := []model.Event{{TimeMs: 0}, start,
			modeltest.At(20001).Info(model.Combatant{PlayerID: alia.ID}).Build(),
			modeltest.At(20001).Info(model.Combatant{PlayerID: bram.ID}).Build(),
			hit(20002, alia), hit(20003, bram),
			modeltest.At(20004).Src(giant).Dst(alia).Damage(100, -1).Landed().Build()}
		if tc.boss == "healer" {
			es = append(es, modeltest.At(20005).Src(bram).Dst(alia).Heal(10000, 0).Build())
		}
		es = append(es, end, hit(120000, alia), hit(120001, bram),
			modeltest.At(120002).Src(giant).Dst(alia).Damage(100, -1).Landed().Build())
		for _, selection := range []string{"all", "trash only"} {
			for _, mode := range []string{"Build", "Read", "Stream"} {
				t.Run(tc.name+"/"+selection+"/"+mode, func(t *testing.T) {
					p := shareRuleParams(params())
					p.DetailsFor = func(f model.Fight) bool { return selection == "all" || !f.Boss }
					p.TankCapableSpecs = []string{"WARRIOR.arms", "WARRIOR.protection"}
					p.PrimaryTankSpecs = []string{"WARRIOR.protection"}
					p.SpecFor = func(f model.Fight, id string) string {
						if f.Boss && id == bram.ID {
							return tc.spec
						}
						return ""
					}
					decode := func(_ io.Reader, emit func(model.Event)) error {
						for _, e := range es {
							emit(e)
						}
						return nil
					}
					pulls := 0
					check := func(f model.Fight) {
						if f.Boss && selection != "all" {
							return
						}
						pulls++
						if got := f.Roles[bram.ID]; got != tc.boss {
							t.Errorf("boss %v: role %q, want %q", f.Boss, got, tc.boss)
						}
						if got := f.Roles[alia.ID]; got != "tank" {
							t.Errorf("boss %v: the boss's tank is %q", f.Boss, got)
						}
					}
					var r Result
					var err error
					switch mode {
					case "Build":
						r, err = Build(es, p)
					case "Read":
						r, err = Read(strings.NewReader(""), decode, p)
					case "Stream":
						_, err = Stream(strings.NewReader("x"), decode, p, func(f StreamedFight) error { check(f.Fight); return nil })
					}
					if err != nil {
						t.Fatal(err)
					}
					for _, run := range r.Runs {
						for _, f := range run.Fights {
							check(f)
						}
					}
					if want := map[string]int{"all": 2, "trash only": 1}[selection]; pulls != want {
						t.Errorf("checked %d pulls, want %d", pulls, want)
					}
				})
			}
		}
	}
}
